package filesize_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// funcLimit is the most lines a function has in a Go file that is no test.
const funcLimit = 100

// funcLines adds the lines of every function and method of a file to lines,
// counted from func to the closing brace. A function literal is part of the
// function around it.
func funcLines(file string, src []byte, lines map[string]int) error {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	// The lines of the file itself, whatever a //line directive says.
	line := func(pos token.Pos) int { return fset.PositionFor(pos, false).Line }
	seen := map[string]int{}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		name := fn.Name.Name
		if fn.Recv != nil {
			name = "(" + types.ExprString(fn.Recv.List[0].Type) + ")." + name
		}
		// A file may have several functions named init: the later ones
		// are numbered, so that none hides behind another.
		if seen[name]++; seen[name] > 1 {
			name = fmt.Sprintf("%s#%d", name, seen[name])
		}
		lines[file+" "+name] = line(fn.Body.Rbrace) - line(fn.Type.Func) + 1
	}
	return nil
}

// funcFaults compares the lines of the functions with the limit and the entries,
// by their place.
func funcFaults(funcs, listed map[string]int) []string {
	const how = "give a step a function of its own with a name, do not cut by lines"
	var out []string
	used := map[string]bool{}
	for _, fn := range slices.Sorted(maps.Keys(funcs)) {
		lines, entry := funcs[fn], place(funcList, fn)
		was, ok := listed[entry]
		used[entry] = true
		switch {
		case !ok && lines > funcLimit:
			out = append(out, fmt.Sprintf("%s has %d lines, more than %d: %s", fn, lines, funcLimit, how))
		case ok && lines > was:
			out = append(out, fmt.Sprintf("%s grew from %d to %d lines: %s; the number in %s is not raised", fn, was, lines, how, entry))
		case ok && lines <= funcLimit:
			out = append(out, fmt.Sprintf("%s has %d lines, at most %d: delete its entry %s", fn, lines, funcLimit, entry))
		case ok && lines < was:
			out = append(out, fmt.Sprintf("%s shrank from %d to %d lines: lower the number in %s", fn, was, lines, entry))
		}
	}
	return append(out, gone(listed, used)...)
}

func TestGoFunctionsHaveAtMostTheLimitOfLines(t *testing.T) {
	t.Parallel()
	funcs := map[string]int{}
	for name, data := range goFiles.sources(t, "../..") {
		if err := funcLines(name, data, funcs); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := entries("../..", funcList)
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range funcFaults(funcs, listed) {
		t.Errorf("%s (scripts/filesize/function_test.go)", fault)
	}
}

func TestFuncLines(t *testing.T) {
	t.Parallel()
	// body is n lines of statements.
	body := func(n int) string { return strings.Repeat("\t_ = 0\n", n) }
	tests := []struct {
		name, src string
		want      map[string]int
	}{
		{
			"from func to the closing brace, without the comment above",
			"// f does.\nfunc f() {\n" + body(3) + "}\n",
			map[string]int{"a.go f": 5},
		},
		{"one line", "func f() {}\n", map[string]int{"a.go f": 1}},
		{
			"a signature over several lines",
			"func f(\n\ta int,\n) {\n}\n",
			map[string]int{"a.go f": 4},
		},
		{
			"a method with its receiver",
			"type T[K any] struct{}\n\nfunc (t T[K]) f() {}\n\nfunc (t *T[K]) g() {}\n",
			map[string]int{"a.go (T[K]).f": 1, "a.go (*T[K]).g": 1},
		},
		{
			"a function literal is part of the function around it",
			"func f() {\n\tg := func() {\n" + body(3) + "\t}\n\tg()\n}\n",
			map[string]int{"a.go f": 8},
		},
		{"no body", "func f()\n", map[string]int{}},
		{
			"two of the same name",
			"func init() {}\n\nfunc init() {\n}\n",
			map[string]int{"a.go init": 1, "a.go init#2": 2},
		},
		{
			"a line directive",
			"func f() {\n//line b.go:500\n}\n",
			map[string]int{"a.go f": 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := map[string]int{}
			if err := funcLines("a.go", []byte("package a\n\n"+tt.src), got); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("funcLines = %v, want %v", got, tt.want)
			}
		})
	}
	if err := funcLines("a.go", []byte("package a\n\nfunc {"), map[string]int{}); err == nil {
		t.Error("a file that does not parse has no error")
	}
}

func TestFuncFaults(t *testing.T) {
	t.Parallel()
	const f = "a.go (*T).f"
	const how = "give a step a function of its own with a name, do not cut by lines"
	tests := []struct {
		name          string
		funcs, listed map[string]int
		want          []string
	}{
		{"at the limit of 100", map[string]int{f: 100}, nil, nil},
		{"a new function of 101", map[string]int{f: 101}, nil, []string{"has 101 lines, more than 100", how}},
		{"listed as it is", map[string]int{f: 200}, map[string]int{f: 200}, nil},
		{"a listed function that grew", map[string]int{f: 201}, map[string]int{f: 200}, []string{"grew from 200 to 201", how, "the number in " + place(funcList, f) + " is not raised"}},
		{"a listed function that shrank", map[string]int{f: 150}, map[string]int{f: 200}, []string{"lower the number in " + place(funcList, f)}},
		{"a listed function at the limit", map[string]int{f: 100}, map[string]int{f: 200}, []string{"delete its entry " + place(funcList, f)}},
		{"a listed function that is gone", nil, map[string]int{f: 200}, []string{place(funcList, f) + " is the entry of nothing", "delete it"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			listed := map[string]int{}
			for name, lines := range tt.listed {
				listed[place(funcList, name)] = lines
			}
			got := funcFaults(tt.funcs, listed)
			wanted := 0
			if tt.want != nil {
				wanted = 1
			}
			if len(got) != wanted {
				t.Fatalf("funcFaults = %q, want %d faults", got, wanted)
			}
			for _, want := range tt.want {
				if !strings.Contains(got[0], want) {
					t.Errorf("funcFaults = %q, want %q", got[0], want)
				}
			}
		})
	}
}
