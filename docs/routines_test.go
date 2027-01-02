package docs_test

import (
	"go/ast"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// typeName returns the name of a type of the package, also of a pointer to it or
// a literal of it, or "".
func typeName(expr ast.Expr) string {
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name
	case *ast.StarExpr:
		return typeName(expr.X)
	case *ast.CompositeLit:
		return typeName(expr.Type)
	}
	return ""
}

// routineNames returns the names of the routines of the dispatcher in the order
// of its list. It reads the sources, since importing the dispatcher would make
// every change of a document build the web app it embeds.
func routineNames(t *testing.T) []string {
	t.Helper()
	// functions are those of the package by name, methods with their type, such
	// as "baseMoves.routine".
	functions := map[string]*ast.FuncDecl{}
	for _, file := range parseFolder(t, "../internal/dispatcher") {
		for _, decl := range file.Decls {
			if f, ok := decl.(*ast.FuncDecl); ok {
				name := f.Name.Name
				if f.Recv != nil {
					name = typeName(f.Recv.List[0].Type) + "." + name
				}
				functions[name] = f
			}
		}
	}
	// nameOf returns the name of a routine literal, or "".
	nameOf := func(n ast.Node) string {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return ""
		}
		for _, element := range lit.Elts {
			pair, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			if key, ok := pair.Key.(*ast.Ident); ok && key.Name == "name" {
				if value, ok := pair.Value.(*ast.BasicLit); ok {
					name, err := strconv.Unquote(value.Value)
					if err == nil {
						return name
					}
				}
			}
		}
		return ""
	}
	list := functions["routines"]
	if list == nil {
		t.Fatal("the dispatcher has no function routines")
	}
	result, ok := list.Body.List[len(list.Body.List)-1].(*ast.ReturnStmt)
	if !ok {
		t.Fatal("routines does not end with the return of the list")
	}
	entries, ok := result.Results[0].(*ast.CompositeLit)
	if !ok {
		t.Fatal("routines does not return the list as a literal")
	}
	// builder returns the function that an entry of the list calls, or nil: a
	// method of the loop, or of the struct that is put together in the entry or
	// by a function.
	builder := func(entry ast.Expr) *ast.FuncDecl {
		call, ok := entry.(*ast.CallExpr)
		if !ok {
			return nil
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return nil
		}
		of := "Reactor"
		switch on := ast.Unparen(selector.X).(type) {
		case *ast.UnaryExpr:
			of = typeName(on.X)
		case *ast.CompositeLit:
			of = typeName(on)
		case *ast.CallExpr:
			made := functions[typeName(on.Fun)]
			if made == nil || made.Type.Results == nil {
				return nil
			}
			of = typeName(made.Type.Results.List[0].Type)
		}
		return functions[of+"."+selector.Sel.Name]
	}
	var names []string
	for _, entry := range entries.Elts {
		name := nameOf(entry)
		if f := builder(entry); f != nil {
			ast.Inspect(f.Body, func(n ast.Node) bool {
				if found := nameOf(n); found != "" {
					name = found
				}
				return true
			})
		}
		if name == "" {
			t.Fatalf("entry %d of routines has no name that can be read", len(names)+1)
		}
		names = append(names, name)
	}
	return names
}

func TestTheRoutinesPageListsTheRoutines(t *testing.T) {
	t.Parallel()
	_, table, found := strings.Cut(read(t, "routines.md"), "\n## The list\n")
	if !found {
		t.Fatal("docs/routines.md has no section \"The list\"")
	}
	table, _, _ = strings.Cut(table, "\n## ")
	var listed []string
	for _, row := range regexp.MustCompile("(?m)^\\| `([a-z-]+)` \\|").FindAllStringSubmatch(table, -1) {
		listed = append(listed, row[1])
	}
	if want := routineNames(t); !slices.Equal(listed, want) {
		t.Errorf("docs/routines.md lists\n%v\nroutines.go has\n%v", listed, want)
	}
}
