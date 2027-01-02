package filesize_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
)

// The most methods a type has, and the most fields a type with methods has, in
// Go files that are no tests. A type without a method holds only data, such as
// one of a protocol, and has no limit of fields.
const (
	methodLimit = 40
	fieldLimit  = 25
	// methodList and fieldList are the folders of the entries.
	methodList = "methods"
	fieldList  = "fields"
)

// typeSize is what is counted of one type of a package.
type typeSize struct {
	// methods are their names, so that one declared once per platform in
	// files with build tags counts once.
	methods map[string]bool
	// fields are those of the largest declaration of the struct.
	fields int
}

// typeSizes adds the methods and fields of the types of a file to sizes, by
// "<folder> <type>", so that all files of a package count together.
func typeSizes(file string, src []byte, sizes map[string]*typeSize) error {
	parsed, err := parser.ParseFile(token.NewFileSet(), file, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	of := func(name string) *typeSize {
		key := path.Dir(file) + " " + name
		if sizes[key] == nil {
			sizes[key] = &typeSize{methods: map[string]bool{}}
		}
		return sizes[key]
	}
	for _, decl := range parsed.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil {
				of(receiverType(d.Recv.List[0].Type)).methods[d.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				named, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if st, ok := named.Type.(*ast.StructType); ok {
					size := of(named.Name.Name)
					size.fields = max(size.fields, fieldsOf(st))
				}
			}
		}
	}
	return nil
}

// receiverType names the type of a receiver, without pointer and type
// parameters.
func receiverType(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return receiverType(e.X)
	case *ast.ParenExpr:
		return receiverType(e.X)
	case *ast.IndexExpr:
		return receiverType(e.X)
	case *ast.IndexListExpr:
		return receiverType(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}

// fieldsOf counts the fields of a struct: each name, and an embedded type as one.
func fieldsOf(st *ast.StructType) int {
	n := 0
	for _, field := range st.Fields.List {
		n += max(len(field.Names), 1)
	}
	return n
}

// countFaults compares one count of the types, methods or fields, with its
// limit and the entries of its list, by their place.
func countFaults(what, list string, limit int, counts, listed map[string]int) []string {
	const how = "put the new work into a type of its own that names what it needs, as a routine does (docs/routines.md)"
	var out []string
	used := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		n, entry := counts[name], place(list, name)
		was, ok := listed[entry]
		used[entry] = true
		typ := strings.Replace(name, " ", ".", 1)
		switch {
		case !ok && n > limit:
			out = append(out, fmt.Sprintf("%s has %d %s, more than %d: %s", typ, n, what, limit, how))
		case ok && n > was:
			out = append(out, fmt.Sprintf("%s grew from %d to %d %s: %s; the number in %s is not raised", typ, was, n, what, how, entry))
		case ok && n <= limit:
			out = append(out, fmt.Sprintf("%s has %d %s, at most %d: delete its entry %s", typ, n, what, limit, entry))
		case ok && n < was:
			out = append(out, fmt.Sprintf("%s shrank from %d to %d %s: lower the number in %s", typ, was, n, what, entry))
		}
	}
	for _, entry := range slices.Sorted(maps.Keys(listed)) {
		if !used[entry] {
			out = append(out, fmt.Sprintf("%s is the entry of nothing, its type is gone: delete it", entry))
		}
	}
	return out
}

// counts returns the methods of each type, and the fields of each type that has
// a method.
func counts(sizes map[string]*typeSize) (methods, fields map[string]int) {
	methods, fields = map[string]int{}, map[string]int{}
	for name, size := range sizes {
		if len(size.methods) == 0 {
			continue
		}
		methods[name] = len(size.methods)
		fields[name] = size.fields
	}
	return methods, fields
}

func TestGoTypesHaveAtMostTheLimitOfMethodsAndFields(t *testing.T) {
	t.Parallel()
	const root = "../.."
	sizes := map[string]*typeSize{}
	for name, data := range goFiles.sources(t, root) {
		if err := typeSizes(name, data, sizes); err != nil {
			t.Fatal(err)
		}
	}
	methods, fields := counts(sizes)
	for _, c := range []struct {
		what, list string
		limit      int
		counts     map[string]int
	}{
		{"methods", methodList, methodLimit, methods},
		{"fields", fieldList, fieldLimit, fields},
	} {
		listed, err := entries(root, c.list)
		if err != nil {
			t.Fatal(err)
		}
		for _, fault := range countFaults(c.what, c.list, c.limit, c.counts, listed) {
			t.Errorf("%s (scripts/filesize/type_test.go)", fault)
		}
	}
}

func TestTypeSizes(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"p/a.go": "type T struct {\n\ta, b int\n\tU\n}\n\nfunc (t T) f() {}\n\ntype D struct{ a int }\n",
		"p/b.go": "func (t *T) g() {}\n\nfunc (t *T) f() {}\n\ntype G[K any] struct{ k K }\n\nfunc (g *G[K]) f() {}\n",
		"q/a.go": "type T int\n\nfunc (T) f() {}\n",
	}
	sizes := map[string]*typeSize{}
	for name, src := range files {
		if err := typeSizes(name, []byte("package a\n\n"+src), sizes); err != nil {
			t.Fatal(err)
		}
	}
	methods, fields := counts(sizes)
	if want := map[string]int{"p T": 2, "p G": 1, "q T": 1}; !maps.Equal(methods, want) {
		t.Errorf("methods = %v, want %v", methods, want)
	}
	if want := map[string]int{"p T": 3, "p G": 1, "q T": 0}; !maps.Equal(fields, want) {
		t.Errorf("fields = %v, want %v", fields, want)
	}
}

func TestCountFaults(t *testing.T) {
	t.Parallel()
	const name = "p T"
	entry := place(methodList, name)
	for _, tt := range []struct {
		name           string
		counts, listed map[string]int
		want           string
	}{
		{"at the limit", map[string]int{name: 40}, nil, ""},
		{"a new type over the limit", map[string]int{name: 41}, nil, "p.T has 41 methods, more than 40"},
		{"listed as it is", map[string]int{name: 60}, map[string]int{entry: 60}, ""},
		{"a listed type that grew", map[string]int{name: 61}, map[string]int{entry: 60}, "grew from 60 to 61"},
		{"a listed type that shrank", map[string]int{name: 50}, map[string]int{entry: 60}, "lower the number in " + entry},
		{"a listed type at the limit", map[string]int{name: 40}, map[string]int{entry: 60}, "delete its entry " + entry},
		{"a listed type that is gone", nil, map[string]int{entry: 60}, entry + " is the entry of nothing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := countFaults("methods", methodList, methodLimit, tt.counts, tt.listed)
			if tt.want == "" && len(got) == 0 {
				return
			}
			if tt.want == "" || len(got) != 1 || !strings.Contains(got[0], tt.want) {
				t.Errorf("countFaults = %q, want %q", got, tt.want)
			}
		})
	}
}
