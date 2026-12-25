package docs_test

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// module is the import path of the repository.
const module = "github.com/GravionLabs/partition/"

// sources is a set of type-checked packages. Packages outside the repository
// are empty: what comes from them has no type, which the check tolerates.
type sources struct {
	files *token.FileSet
	info  *types.Info
	// packages by import path, syntax by the path of the package.
	packages map[string]*types.Package
	syntax   map[string][]*ast.File
	parse    func(files *token.FileSet, path string) ([]*ast.File, error)
}

func newSources(parse func(*token.FileSet, string) ([]*ast.File, error)) *sources {
	return &sources{
		files: token.NewFileSet(),
		info: &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		},
		packages: map[string]*types.Package{}, syntax: map[string][]*ast.File{}, parse: parse,
	}
}

// Import implements types.Importer.
func (s *sources) Import(path string) (*types.Package, error) {
	if pkg := s.packages[path]; pkg != nil {
		return pkg, nil
	}
	if !strings.HasPrefix(path, module) {
		pkg := types.NewPackage(path, filepath.Base(path))
		pkg.MarkComplete()
		s.packages[path] = pkg
		return pkg, nil
	}
	files, err := s.parse(s.files, path)
	if err != nil {
		return nil, err
	}
	config := types.Config{Importer: s, Error: func(error) {}}
	pkg, _ := config.Check(path, s.files, files, s.info)
	s.packages[path], s.syntax[path] = pkg, files
	return pkg, nil
}

// result is one result of a function.
type result struct {
	function types.Object
	index    int
}

// writtenEvents returns the event types the packages write, without those
// skip names. It starts at what is stored, the field Type of a NewEvent and
// the first argument of emit of the worker's event log, and goes back over the
// variables, parameters, fields and results that feed it. Any other use, such
// as a comparison, a query or a lookup, writes nothing. The second list names
// expressions that feed a write in a form this does not follow.
func writtenEvents(s *sources, skip ...string) (written, unknown []string) {
	// feeds holds what is assigned to a variable, a parameter or a field, or
	// returned as a result.
	feeds := map[any][]ast.Expr{}
	// results holds the variables that take one of several results.
	results := map[any][]result{}
	object := func(e ast.Expr) types.Object {
		switch e := ast.Unparen(e).(type) {
		case *ast.Ident:
			if o := s.info.Defs[e]; o != nil {
				return o
			}
			return s.info.Uses[e]
		case *ast.SelectorExpr:
			return s.info.Uses[e.Sel]
		}
		return nil
	}
	feed := func(to any, from ast.Expr) { feeds[to] = append(feeds[to], from) }
	assign := func(to, from []ast.Expr) {
		for i, e := range to {
			o := object(e)
			if o == nil {
				continue
			}
			if len(from) == len(to) {
				feed(o, from[i])
			} else if len(from) == 1 {
				if call, ok := ast.Unparen(from[0]).(*ast.CallExpr); ok {
					if f := object(call.Fun); f != nil {
						results[o] = append(results[o], result{f, i})
					}
				}
			}
		}
	}
	var open []any
	// returns collects the results of a function; those of a function inside
	// it are its own.
	returns := func(function types.Object, body *ast.BlockStmt) {
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				for i, e := range n.Results {
					feed(result{function, i}, e)
				}
			}
			return true
		})
	}
	for path, files := range s.syntax {
		if slices.Contains(skip, strings.TrimPrefix(path, module)) {
			continue
		}
		for _, file := range files {
			ast.Inspect(file, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.TypeSpec:
					if fields, ok := n.Type.(*ast.StructType); ok && n.Name.Name == "NewEvent" {
						for _, field := range fields.Fields.List {
							for _, name := range field.Names {
								if name.Name == "Type" {
									open = append(open, s.info.Defs[name])
								}
							}
						}
					}
				case *ast.FuncDecl:
					function := s.info.Defs[n.Name]
					if n.Body != nil {
						returns(function, n.Body)
					}
					if signature, ok := function.Type().(*types.Signature); ok && n.Name.Name == "emit" && signature.Recv() != nil &&
						strings.HasSuffix(signature.Recv().Type().String(), ".eventLog") {
						open = append(open, signature.Params().At(0))
					}
				case *ast.AssignStmt:
					assign(n.Lhs, n.Rhs)
					for i, e := range n.Rhs {
						// A function in a variable is called by its name.
						if f, ok := e.(*ast.FuncLit); ok && len(n.Rhs) == len(n.Lhs) {
							if o := object(n.Lhs[i]); o != nil {
								returns(o, f.Body)
							}
						}
					}
				case *ast.ValueSpec:
					names := make([]ast.Expr, len(n.Names))
					for i, name := range n.Names {
						names[i] = name
					}
					assign(names, n.Values)
				case *ast.CompositeLit:
					structure, _ := types.Unalias(s.info.TypeOf(n)).(interface{ Underlying() types.Type })
					for i, e := range n.Elts {
						if pair, ok := e.(*ast.KeyValueExpr); ok {
							if key, ok := pair.Key.(*ast.Ident); ok {
								if field, ok := s.info.Uses[key].(*types.Var); ok && field.IsField() {
									feed(field, pair.Value)
								}
							}
						} else if structure != nil {
							if fields, ok := structure.Underlying().(*types.Struct); ok && i < fields.NumFields() {
								feed(fields.Field(i), e)
							}
						}
					}
				case *ast.CallExpr:
					signature, ok := s.info.TypeOf(n.Fun).(*types.Signature)
					if !ok {
						break
					}
					// A function in a variable: its parameters are those of the
					// literal, which the type of the variable shares.
					for i, arg := range n.Args {
						if last := signature.Params().Len() - 1; last >= 0 {
							feed(signature.Params().At(min(i, last)), arg)
						}
					}
				}
				return true
			})
		}
	}

	found, seen := map[string]bool{}, map[any]bool{}
	for len(open) > 0 {
		at := open[len(open)-1]
		open = open[:len(open)-1]
		if seen[at] {
			continue
		}
		seen[at] = true
		for _, r := range results[at] {
			open = append(open, r)
		}
		for _, e := range feeds[at] {
			e = ast.Unparen(e)
			if value := s.info.Types[e].Value; value != nil {
				// An empty type is refused by the store.
				if value.Kind() == constant.String && constant.StringVal(value) != "" {
					found[constant.StringVal(value)] = true
				}
				continue
			}
			if call, ok := e.(*ast.CallExpr); ok {
				if f := object(call.Fun); f != nil {
					open = append(open, result{f, 0})
					continue
				}
			}
			if o, ok := object(e).(*types.Var); ok {
				open = append(open, o)
				continue
			}
			unknown = append(unknown, s.files.Position(e.Pos()).String())
		}
	}
	return slices.Sorted(maps.Keys(found)), unknown
}

// referencedEvents returns the types of the tables of docs/events.md, and the
// rows that leave a cell empty.
func referencedEvents(text string) (types, incomplete []string) {
	row := regexp.MustCompile("^\\| `([a-z_.]+)` \\|(.*)\\|$")
	for line := range strings.Lines(text) {
		m := row.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		types = append(types, m[1])
		// Source, key, payload, written by, read by.
		cells := strings.Split(m[2], "|")
		if len(cells) != 5 || slices.ContainsFunc(cells, func(c string) bool { return strings.TrimSpace(c) == "" }) {
			incomplete = append(incomplete, m[1])
		}
	}
	return types, incomplete
}

// repositorySources checks every package of the binary, without the tests.
func repositorySources(t *testing.T) *sources {
	t.Helper()
	s := newSources(func(files *token.FileSet, path string) ([]*ast.File, error) {
		names, err := filepath.Glob(filepath.Join("..", strings.TrimPrefix(path, module), "*.go"))
		if err != nil {
			return nil, err
		}
		var parsed []*ast.File
		for _, name := range names {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(files, name, nil, 0)
			if err != nil {
				return nil, err
			}
			parsed = append(parsed, file)
		}
		return parsed, nil
	})
	for _, pattern := range []string{"../internal/*/*.go", "../internal/*/*/*.go", "../cmd/*/*.go"} {
		names, err := filepath.Glob(pattern)
		if err != nil || len(names) == 0 {
			t.Fatalf("%s matches no file: %v", pattern, err)
		}
		for _, name := range names {
			dir := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(name)), "../")
			if _, err := s.Import(module + dir); err != nil {
				t.Fatal(err)
			}
		}
	}
	return s
}

// TestReferenceListsTheEvents compares docs/events.md with the event types the
// sources write, in both directions.
func TestReferenceListsTheEvents(t *testing.T) {
	t.Parallel()
	documented, incomplete := referencedEvents(read(t, "events.md"))
	for _, typ := range incomplete {
		t.Errorf("docs/events.md: %s needs a source, key, payload, writer and reader", typ)
	}
	code := repositorySources(t)
	written, unknown := writtenEvents(code)
	for _, at := range unknown {
		t.Errorf("%s feeds the type of an event in a form writtenEvents does not follow", at)
	}
	for _, typ := range written {
		if !slices.Contains(documented, typ) {
			t.Errorf("docs/events.md does not list %s", typ)
		}
	}
	// The fakes and the demo also write types of the operation: they do not
	// stand for its writers. The types of the demo are its own.
	operation, _ := writtenEvents(code, "internal/fake", "internal/demo")
	for _, typ := range documented {
		if !slices.Contains(operation, typ) && !(strings.HasPrefix(typ, "demo.") && slices.Contains(written, typ)) {
			t.Errorf("docs/events.md lists %s, which nothing writes", typ)
		}
	}
	if sorted := slices.Sorted(slices.Values(documented)); len(sorted) != len(slices.Compact(sorted)) {
		t.Error("docs/events.md lists a type twice")
	}
}

// TestWrittenEvents: only what reaches the type of a stored event is written.
func TestWrittenEvents(t *testing.T) {
	t.Parallel()
	const source = `package p
const (
	compared = "a.compared"
	listed   = "a.listed"
	looked   = "a.looked"
	queried  = "a.queried"
	wanted   = "a.wanted"
	appended = "a.appended"
	read     = "a.read"
	field    = "a.field"
	passed   = "a.passed"
	through  = "a.through"
	started  = "a.started"
	assigned = "a.assigned"
	returned = "a.returned"
	second   = "a.second"
	closure  = "a.closure"
	alias    = field
)
type NewEvent struct{ Key, Type string }
type Event struct{ Type string }
type NewTask struct{ Requested string }
type Query struct{ Requested, SyncStopped string }
type eventLog struct{}
func (e *eventLog) emit(typ, tone string) {}
type store struct{}
func (s store) AppendEvent(ev NewEvent) {}
func (s store) IssueEventsSince(types ...string) []Event { return nil }
func (s store) start(task NewTask) { s.AppendEvent(NewEvent{Key: wanted, Type: task.Requested}) }
func planKeys(typ string) {}
func write(key, typ string) { record(key, typ) }
func record(key, typ string) { store{}.AppendEvent(NewEvent{key, typ}) }
func outcome() (string, error) { return returned, nil }
func one() string { return second }
func Subscribes() []string { return append([]string{listed}, appended) }
func f(s store, tx interface{ Query(sql string, args ...any) }, events *eventLog, typ string) string {
	switch typ {
	case compared:
	}
	_ = typ == compared
	tx.Query("SELECT", queried)
	s.IssueEventsSince(looked)
	planKeys(looked)
	_ = Query{Requested: read, SyncStopped: read}
	_ = Event{Type: read}
	s.AppendEvent(NewEvent{Type: alias})
	s.AppendEvent(NewEvent{Type: "a.literal"})
	write(looked, passed)
	s.start(NewTask{Requested: started})
	kind := assigned
	if typ == "" {
		kind = through
	}
	write("key", kind)
	got, _ := outcome()
	write("key", got)
	write("key", one())
	inner := func(typ string) { write("key", typ) }
	inner(closure)
	events.emit("progress", "info")
	return read
}`
	s := newSources(func(files *token.FileSet, path string) ([]*ast.File, error) {
		file, err := parser.ParseFile(files, "p.go", source, 0)
		return []*ast.File{file}, err
	})
	if _, err := s.Import(module + "p"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"a.assigned", "a.closure", "a.field", "a.literal", "a.passed", "a.returned", "a.second", "a.started", "a.through", "progress",
	}
	got, unknown := writtenEvents(s)
	if !slices.Equal(got, want) || len(unknown) > 0 {
		t.Errorf("written %v, want %v; not followed: %v", got, want, unknown)
	}
	if got, _ := writtenEvents(s, "p"); len(got) > 0 {
		t.Errorf("a skipped package writes %v", got)
	}
}
