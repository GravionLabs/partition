package dispatcher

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
)

// The sources that register routes, and those that name their paths.
var routeSources = []string{"./*.go", "../../cmd/partition/*.go", "../protocol/*.go", "../github/*.go"}

// registeredRoutes returns the routes of the two listeners as the sources
// register them, each as "<listener> <pattern>". The mux has no list of its
// patterns, so they are read from the calls of Handle, HandleFunc and Mount,
// and from the branches that serve the stream around the mux.
func registeredRoutes(t *testing.T) []string {
	t.Helper()
	constants := map[string]string{}
	files := map[string][]*ast.File{}
	for _, folder := range routeSources {
		paths, err := filepath.Glob(folder)
		if err != nil || len(paths) == 0 {
			t.Fatalf("%s has no Go files: %v", folder, err)
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files[folder] = append(files[folder], file)
			ast.Inspect(file, func(n ast.Node) bool {
				spec, ok := n.(*ast.ValueSpec)
				if !ok {
					return true
				}
				for i, name := range spec.Names {
					if i >= len(spec.Values) {
						break
					}
					if text, ok := literal(spec.Values[i]); ok {
						constants[file.Name.Name+"."+name.Name] = text
					}
				}
				return true
			})
		}
	}

	var routes []string
	for _, folder := range routeSources[:2] {
		for _, file := range files[folder] {
			var value func(ast.Expr) (string, bool)
			value = func(e ast.Expr) (string, bool) {
				switch e := e.(type) {
				case *ast.BasicLit:
					return literal(e)
				case *ast.Ident:
					text, ok := constants[file.Name.Name+"."+e.Name]
					return text, ok
				case *ast.SelectorExpr:
					x, ok := e.X.(*ast.Ident)
					if !ok {
						return "", false
					}
					text, ok := constants[x.Name+"."+e.Sel.Name]
					return text, ok
				case *ast.BinaryExpr:
					a, okA := value(e.X)
					b, okB := value(e.Y)
					return a + b, okA && okB && e.Op == token.ADD
				}
				return "", false
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				// Mount passes on what its callers name.
				if !ok || fn.Body == nil || fn.Name.Name == "Mount" {
					continue
				}
				// The web listener has a mux of its own, webHandler's, which
				// periodPersonRoutes adds to, and serveWeb around it sends the
				// stream past the timeout.
				listener := "workers"
				if fn.Name.Name == "webHandler" || fn.Name.Name == "serveWeb" || fn.Name.Name == "periodPersonRoutes" {
					listener = "web"
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.CallExpr:
						called, ok := n.Fun.(*ast.SelectorExpr)
						if !ok || !slices.Contains([]string{"Handle", "HandleFunc", "Mount"}, called.Sel.Name) || len(n.Args) != 2 {
							return true
						}
						pattern, ok := value(n.Args[0])
						if !ok {
							t.Errorf("a route of %s cannot be read", fn.Name.Name)
							return true
						}
						routes = append(routes, listener+" "+pattern)
					case *ast.BinaryExpr:
						// r.Method == http.MethodGet && r.URL.Path == <path>
						if n.Op != token.LAND {
							return true
						}
						path, ok := n.Y.(*ast.BinaryExpr)
						if !ok || path.Op != token.EQL {
							return true
						}
						if text, ok := value(path.Y); ok && strings.HasPrefix(text, "/") && fn.Name.Name != "logged" {
							routes = append(routes, listener+" GET "+text)
						}
					}
					return true
				})
			}
		}
	}
	slices.Sort(routes)
	return slices.Compact(routes)
}

func literal(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(lit.Value)
	return text, err == nil
}

// TestReferenceListsTheRoutes compares docs/endpoints.md with the registered
// routes, in both directions, and checks that every row says who may call it
// and names schemas that exist, and that every schema of a message is named.
func TestReferenceListsTheRoutes(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../docs/endpoints.md")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("^\\| `([^`]+)` \\| ([^|]+) \\| ([^|]+) \\| ([^|]+) \\|$")
	var documented []string
	listener := ""
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(line, "\n")
		switch line {
		case "## Listener of the workers":
			listener = "workers"
		case "## Web listener":
			listener = "web"
		}
		if m := row.FindStringSubmatch(line); m != nil {
			documented = append(documented, listener+" "+m[1])
		}
	}
	slices.Sort(documented)
	registered := registeredRoutes(t)
	for _, route := range registered {
		if !slices.Contains(documented, route) {
			t.Errorf("docs/endpoints.md does not list %s", route)
		}
	}
	for _, route := range documented {
		if !slices.Contains(registered, route) {
			t.Errorf("docs/endpoints.md lists %s, which is not registered", route)
		}
	}
	if len(documented) != len(slices.Compact(slices.Clone(documented))) {
		t.Error("docs/endpoints.md lists a route twice")
	}

	named := map[string]bool{}
	for _, m := range regexp.MustCompile(`\.\./schema/protocol/([\w-]+)\.schema\.json`).FindAllStringSubmatch(string(data), -1) {
		named[m[1]] = true
		if _, err := os.Stat("../../schema/protocol/" + m[1] + ".schema.json"); err != nil {
			t.Errorf("docs/endpoints.md names a schema that does not exist: %v", err)
		}
	}
	// What a route takes or answers; the others are parts of these.
	message := regexp.MustCompile(`^(register|pull|heartbeat|events|result|take-over|give-back|pause|unpause|priority|slots|worker-change|worker-refused|setting-change|setting-conflict|settings|read-.*|.*-response)$`)
	schemas, err := filepath.Glob("../../schema/protocol/*.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range schemas {
		name := strings.TrimSuffix(filepath.Base(path), ".schema.json")
		if message.MatchString(name) && !named[name] {
			t.Errorf("docs/endpoints.md names no route with the schema %s", name)
		}
	}
}
