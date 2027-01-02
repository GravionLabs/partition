package dispatcher

import (
	"go/ast"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// routinesOfTheLoop are the routines that are still built from a *Reactor. The
// list only shrinks: a new routine is a struct that names what it needs
// (docs/routines.md).
var routinesOfTheLoop = []string{"accept", "breakdowns", "plans", "red-base", "refine", "release-sync", "replay"}

// loopSource is the source of the package, to find what is built from the loop.
type loopSource struct {
	files []*ast.File
	// structs are the declared structs by name.
	structs map[string]*ast.StructType
}

func parseLoop(t *testing.T, sources map[string]string) loopSource {
	t.Helper()
	p := loopSource{structs: map[string]*ast.StructType{}}
	for name, source := range sources {
		file, err := parser.ParseFile(token.NewFileSet(), name, source, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		p.files = append(p.files, file)
		ast.Inspect(file, func(n ast.Node) bool {
			if spec, ok := n.(*ast.TypeSpec); ok {
				if st, ok := spec.Type.(*ast.StructType); ok {
					p.structs[spec.Name.Name] = st
				}
			}
			return true
		})
	}
	return p
}

// holdsLoop says whether a value of the type is or holds a Reactor, also through
// the structs in it. seen are the structs that are looked at already.
func (p loopSource) holdsLoop(typ ast.Expr, seen map[string]bool) bool {
	holds := false
	ast.Inspect(typ, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr: // a type of another package
			return false
		case *ast.Ident:
			if n.Name == "Reactor" {
				holds = true
			}
			if st := p.structs[n.Name]; st != nil && !seen[n.Name] {
				seen[n.Name] = true
				for _, field := range st.Fields.List {
					holds = holds || p.holdsLoop(field.Type, seen)
				}
			}
		}
		return !holds
	})
	return holds
}

// nameOfRoutine is the name that the literal of a routine in the node gives it.
func nameOfRoutine(node ast.Node) string {
	name := ""
	ast.Inspect(node, func(n ast.Node) bool {
		if pair, ok := n.(*ast.KeyValueExpr); ok && name == "" && gotypes.ExprString(pair.Key) == "name" {
			if text, ok := pair.Value.(*ast.BasicLit); ok {
				name, _ = strconv.Unquote(text.Value)
			}
		}
		return name == ""
	})
	return name
}

// builtFromLoop are the routines that are built from a Reactor: by a function
// that returns a routine and has one as its receiver or a parameter, or in the
// list with more of it than one of its fields.
func (p loopSource) builtFromLoop() []string {
	var found []string
	for _, file := range p.files {
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if f.Name.Name == "routines" && f.Recv == nil {
				found = append(found, p.loopInList(f)...)
				continue
			}
			if f.Type.Results == nil || len(f.Type.Results.List) != 1 || gotypes.ExprString(f.Type.Results.List[0].Type) != "routine" {
				continue
			}
			from := slices.Clone(f.Type.Params.List)
			if f.Recv != nil {
				from = append(from, f.Recv.List...)
			}
			if slices.ContainsFunc(from, func(field *ast.Field) bool { return p.holdsLoop(field.Type, map[string]bool{}) }) {
				found = append(found, nameOfRoutine(f.Body))
			}
		}
	}
	slices.Sort(found)
	return found
}

// loopInList are the uses of the Reactor in the function of the list that hand
// on more than a field of it. A call such as r.planRoutine() is none, as the
// function it calls tells.
func (p loopSource) loopInList(f *ast.FuncDecl) []string {
	loop := ""
	for _, param := range f.Type.Params.List {
		if gotypes.ExprString(param.Type) == "*Reactor" {
			loop = param.Names[0].Name
		}
	}
	allowed := map[*ast.Ident]bool{}
	var found []string
	ast.Inspect(f.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && strings.HasSuffix(sel.Sel.Name, "Routine") {
				if x, ok := sel.X.(*ast.Ident); ok {
					allowed[x] = true
				}
			}
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && x.Name == loop {
				isField := slices.ContainsFunc(p.structs["Reactor"].Fields.List, func(field *ast.Field) bool {
					return slices.ContainsFunc(field.Names, func(name *ast.Ident) bool { return name.Name == n.Sel.Name })
				})
				if !isField && !allowed[x] {
					found = append(found, gotypes.ExprString(n))
				}
				allowed[x] = true
			}
		case *ast.Ident:
			if n.Name == loop && !allowed[n] {
				found = append(found, n.Name)
			}
		}
		return true
	})
	return found
}

func TestTheRoutinesNameWhatTheyNeed(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		sources[name] = string(data)
	}
	found := parseLoop(t, sources).builtFromLoop()
	for _, name := range found {
		if !slices.Contains(routinesOfTheLoop, name) {
			t.Errorf("%s is built from the Reactor: make the routine a struct that names what it needs (docs/routines.md)", name)
		}
	}
	for _, name := range routinesOfTheLoop {
		if !slices.Contains(found, name) {
			t.Errorf("%s is no longer built from the Reactor: take it out of routinesOfTheLoop", name)
		}
	}

	const list = "		r.redBaseRoutine(),\n"
	if strings.Count(sources["routines.go"], list) != 1 {
		t.Fatalf("%q is not once in routines.go", list)
	}
	for name, tt := range map[string]struct{ entry, source, want string }{
		"a method of the loop":           {"r.newRoutine()", `func (r *Reactor) newRoutine() routine { return routine{name: "new"} }`, "new"},
		"a struct with the loop in it":   {"new{r}.routine()", "type new struct{ *Reactor }\n\nfunc (n new) routine() routine { return routine{name: \"new\"} }", "new"},
		"a struct that holds such a one": {"new{}.routine()", "type new struct{ in []inner }\n\ntype inner struct{ loop *Reactor }\n\nfunc (n *new) routine() routine { return routine{name: \"new\"} }", "new"},
		"a function that gets the loop":  {"newRoutine(r)", `func newRoutine(r *Reactor) routine { return routine{name: "new"} }`, "new"},
		"a method as the run":            {"{name: \"new\", run: r.pass}", "", "r.pass"},
		"fields of the loop":             {"new{r.store}.routine()", "type new struct{ s *store.Store }\n\nfunc (n new) routine() routine { return routine{name: \"new\"} }", ""},
	} {
		t.Run(name, func(t *testing.T) {
			with := map[string]string{"new.go": "package dispatcher\n\n" + tt.source}
			for file, source := range sources {
				with[file] = source
			}
			with["routines.go"] = strings.Replace(sources["routines.go"], list, list+"\t\t"+tt.entry+",\n", 1)
			got := slices.DeleteFunc(parseLoop(t, with).builtFromLoop(), func(name string) bool { return slices.Contains(found, name) })
			if tt.want == "" && len(got) > 0 || tt.want != "" && !slices.Contains(got, tt.want) {
				t.Errorf("found %q, want %q", got, tt.want)
			}
		})
	}
}
