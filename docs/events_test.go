package docs_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var (
	// eventForm is the form of an event type: two or more dotted words.
	eventForm = regexp.MustCompile(`^[a-z_]+(\.[a-z_]+)+$`)
	// notEvents only look like event types: names of files and hosts, keys of
	// the configuration and columns of the database.
	notEvents = regexp.MustCompile(`\.(yaml|yml|json|html|md|txt|crt|key|pem|pid|log|invalid|service|go|com)$|^(github\.app_\w+|[uw]\.\w+)$`)
	// readers take event types to look events up: naming one there writes
	// nothing.
	readers = []string{
		"OpenRequests", "OpenWrites", "OpenProposalRepos", "OpenProposals", "OpenProposalsTx", "RepoEventsSince",
		"LatestPerSubject", "CauseTasks", "TaskRuns", "TaskRunsTx", "IssueEvents", "LastNamedTx", "LastReleaseMerge",
		"Subscribed", "Contains", "ContainsFunc", "named",
	}
)

// writtenEvents returns the event types a set of Go files writes. A type is
// written where it, or a constant that holds it, is used as a value: in a
// field of an event, an argument, an assignment or a result. A comparison, a
// case, an element of a list, a key of a map, an argument of a reader and the
// declaration of the constant write nothing. The events of a session have the
// first argument of emit as their type.
func writtenEvents(files []*ast.File) []string {
	constants := map[string]string{}
	name := func(file *ast.File, e ast.Expr) (string, bool) {
		switch e := e.(type) {
		case *ast.Ident:
			return file.Name.Name + "." + e.Name, true
		case *ast.SelectorExpr:
			if x, ok := e.X.(*ast.Ident); ok {
				return x.Name + "." + e.Sel.Name, true
			}
		}
		return "", false
	}
	text := func(e ast.Expr) (string, bool) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(lit.Value)
		return s, err == nil
	}
	// Constants may name others, of any package: until nothing is new.
	for more := true; more; {
		more = false
		for _, file := range files {
			for _, decl := range file.Decls {
				group, ok := decl.(*ast.GenDecl)
				if !ok || group.Tok != token.CONST {
					continue
				}
				for _, spec := range group.Specs {
					spec := spec.(*ast.ValueSpec)
					for i, id := range spec.Names {
						key := file.Name.Name + "." + id.Name
						if _, known := constants[key]; known || i >= len(spec.Values) {
							continue
						}
						value, ok := text(spec.Values[i])
						if !ok {
							if other, named := name(file, spec.Values[i]); named {
								value, ok = constants[other]
							}
						}
						if ok {
							constants[key], more = value, true
						}
					}
				}
			}
		}
	}

	written := map[string]bool{}
	for _, file := range files {
		use := func(e ast.Expr) {
			value, ok := text(e)
			if !ok {
				if key, named := name(file, e); named {
					value, ok = constants[key]
				}
			}
			if ok && eventForm.MatchString(value) && !notEvents.MatchString(value) {
				written[value] = true
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.GenDecl:
				return n.Tok != token.CONST
			case *ast.KeyValueExpr:
				// A literal is a type only in a field named Type.
				if _, literal := n.Value.(*ast.BasicLit); !literal {
					use(n.Value)
				} else if key, ok := n.Key.(*ast.Ident); ok && key.Name == "Type" {
					use(n.Value)
				}
			case *ast.CallExpr:
				called := ""
				switch f := n.Fun.(type) {
				case *ast.Ident:
					called = f.Name
				case *ast.SelectorExpr:
					called = f.Sel.Name
				}
				if called == "emit" && len(n.Args) > 0 {
					// The type of a session event need not be dotted.
					if value, ok := text(n.Args[0]); ok {
						written[value] = true
					}
				}
				if slices.Contains(readers, called) {
					return true
				}
				for _, arg := range n.Args {
					use(arg)
				}
			case *ast.AssignStmt:
				for _, e := range n.Rhs {
					use(e)
				}
			case *ast.ReturnStmt:
				for _, e := range n.Results {
					use(e)
				}
			}
			return true
		})
	}
	return slices.Sorted(maps.Keys(written))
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

// goSources parses the Go files of the patterns, without the tests.
func goSources(t *testing.T, patterns ...string) []*ast.File {
	t.Helper()
	var files []*ast.File
	for _, pattern := range patterns {
		paths, err := filepath.Glob(pattern)
		if err != nil || len(paths) == 0 {
			t.Fatalf("%s matches no file: %v", pattern, err)
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, file)
		}
	}
	return files
}

// TestReferenceListsTheEvents compares docs/events.md with the event types the
// sources write, in both directions.
func TestReferenceListsTheEvents(t *testing.T) {
	t.Parallel()
	documented, incomplete := referencedEvents(read(t, "events.md"))
	for _, typ := range incomplete {
		t.Errorf("docs/events.md: %s needs a source, key, payload, writer and reader", typ)
	}
	written := writtenEvents(goSources(t, "../internal/*/*.go", "../internal/*/*/*.go", "../cmd/*/*.go"))
	for _, typ := range written {
		if !slices.Contains(documented, typ) {
			t.Errorf("docs/events.md does not list %s", typ)
		}
	}
	for _, typ := range documented {
		if !slices.Contains(written, typ) {
			t.Errorf("docs/events.md lists %s, which nothing writes", typ)
		}
	}
	if sorted := slices.Sorted(slices.Values(documented)); len(sorted) != len(slices.Compact(sorted)) {
		t.Error("docs/events.md lists a type twice")
	}
}

// TestWrittenEvents: only a use as a value writes a type.
func TestWrittenEvents(t *testing.T) {
	t.Parallel()
	source := `package p
const (
	compared = "a.compared"
	listed   = "a.listed"
	looked   = "a.looked"
	field    = "a.field"
	passed   = "a.passed"
	alias    = field
)
var list = []string{listed}
func f(typ string) string {
	switch typ {
	case compared:
	}
	_ = typ == compared
	s.RepoEventsSince(looked)
	_ = Event{Type: alias}
	_ = Event{Type: "a.literal"}
	write(passed)
	events.emit("progress")
	return "a.name"
}`
	file, err := parser.ParseFile(token.NewFileSet(), "p.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.field", "a.literal", "a.name", "a.passed", "progress"}
	if got := writtenEvents([]*ast.File{file}); !slices.Equal(got, want) {
		t.Errorf("written %v, want %v", got, want)
	}
}
