package docs_test

import (
	"go/ast"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// routineNames returns the names of the routines of the dispatcher in the order
// of its list. It reads the sources, since importing the dispatcher would make
// every change of a document build the web app it embeds.
func routineNames(t *testing.T) []string {
	t.Helper()
	methods := map[string]*ast.FuncDecl{}
	for _, file := range parseFolder(t, "../internal/dispatcher") {
		for _, decl := range file.Decls {
			if f, ok := decl.(*ast.FuncDecl); ok && f.Recv != nil {
				methods[f.Name.Name] = f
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
	list := methods["routines"]
	if list == nil || len(list.Body.List) != 1 {
		t.Fatal("the dispatcher has no method routines that only returns the list")
	}
	result, ok := list.Body.List[0].(*ast.ReturnStmt)
	if !ok {
		t.Fatal("routines does not return the list")
	}
	var names []string
	for _, entry := range result.Results[0].(*ast.CompositeLit).Elts {
		name := nameOf(entry)
		if call, ok := entry.(*ast.CallExpr); ok {
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok && methods[selector.Sel.Name] != nil {
				ast.Inspect(methods[selector.Sel.Name].Body, func(n ast.Node) bool {
					if found := nameOf(n); found != "" {
						name = found
					}
					return true
				})
			}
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
