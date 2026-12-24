package flow_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// docLine returns the line of docs/flow.md that holds mark.
func docLine(t *testing.T, mark string) string {
	t.Helper()
	data, err := os.ReadFile("../../docs/flow.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, mark) {
			return line
		}
	}
	t.Fatalf("docs/flow.md has no line with %q", mark)
	return ""
}

// TestFlowDocListsTheRegistry compares the flows docs/flow.md says
// flow.Builtin holds with the registry.
func TestFlowDocListsTheRegistry(t *testing.T) {
	const mark = "`flow.Builtin()` holds "
	_, list, _ := strings.Cut(docLine(t, mark), mark)
	list, _, _ = strings.Cut(list, ". A new item")

	var got []string
	entry := regexp.MustCompile("`([a-z-]+)`(?:\\]\\([^)]*\\))? v(\\d+)(?: (to|and) v(\\d+))?")
	for _, m := range entry.FindAllStringSubmatch(list, -1) {
		first, _ := strconv.Atoi(m[2])
		versions := []int{first}
		if last, err := strconv.Atoi(m[4]); err == nil {
			if m[3] == "to" {
				for v := first + 1; v < last; v++ {
					versions = append(versions, v)
				}
			}
			versions = append(versions, last)
		}
		for _, v := range versions {
			got = append(got, m[1]+" v"+strconv.Itoa(v))
		}
	}
	var want []string
	for _, f := range flow.Builtin().All() {
		want = append(want, f.Name()+" v"+strconv.Itoa(f.Version()))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("docs/flow.md lists %v, the registry holds %v", got, want)
	}
}

// TestFlowDocListsTheActions compares the actions of docs/flow.md with the
// Action constants of this package.
func TestFlowDocListsTheActions(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, id := range spec.Names {
				if !strings.HasPrefix(id.Name, "Action") || i >= len(spec.Values) {
					continue
				}
				if lit, ok := spec.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					kind, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					want = append(want, kind)
				}
			}
			return true
		})
	}

	var got []string
	for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(docLine(t, "- Actions: "), -1) {
		got = append(got, m[1])
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("docs/flow.md lists %v, the constants are %v", got, want)
	}
}
