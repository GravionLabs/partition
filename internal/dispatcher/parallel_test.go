package dispatcher

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// notParallel begins the line of a test's comment that says why it runs alone.
const notParallel = "Not parallel: "

// The tests of this package take minutes, and each has a database of its own.
func TestEveryTestRunsBesideTheOthersOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	set, tests := token.NewFileSet(), 0
	for _, name := range files {
		file, err := parser.ParseFile(set, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		tests += len(testsOf(file))
		for _, fn := range runAlone(file) {
			t.Errorf("%s: %s: begin with t.Parallel(), or say why not in a line %q of its comment",
				set.Position(fn.Pos()), fn.Name.Name, notParallel+"<reason>")
		}
	}
	if tests == 0 {
		t.Fatal("no test was found")
	}
}

func TestATestThatRunsAloneIsFound(t *testing.T) {
	t.Parallel()
	const source = `package p

func TestBeside(t *testing.T) { t.Parallel() }

func TestAlone(t *testing.T) { t.Log() }

// Not parallel: it sets environment variables.
func TestWithAReason(t *testing.T) { t.Log() }

// Not parallel:
func TestWithoutAReason(t *testing.T) { t.Log() }

func TestOnlyItsPartsRunBeside(t *testing.T) {
	t.Run("part", func(t *testing.T) { t.Parallel() })
}

func TestMain(m *testing.M) {}

func helper(t *testing.T) {}
`
	file, err := parser.ParseFile(token.NewFileSet(), "p_test.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, fn := range runAlone(file) {
		got = append(got, fn.Name.Name)
	}
	if want := "TestAlone TestWithoutAReason TestOnlyItsPartsRunBeside"; strings.Join(got, " ") != want {
		t.Errorf("found %q, want %q", got, want)
	}
}

// testsOf returns the test functions of a file, without TestMain.
func testsOf(file *ast.File) []*ast.FuncDecl {
	var tests []*ast.FuncDecl
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if ok && fn.Recv == nil && fn.Body != nil && strings.HasPrefix(fn.Name.Name, "Test") && fn.Name.Name != "TestMain" {
			tests = append(tests, fn)
		}
	}
	return tests
}

// runAlone returns the tests of a file that neither begin with t.Parallel()
// nor say why not.
func runAlone(file *ast.File) []*ast.FuncDecl {
	var alone []*ast.FuncDecl
	for _, fn := range testsOf(file) {
		if !beginsParallel(fn) && !saysWhyNot(fn) {
			alone = append(alone, fn)
		}
	}
	return alone
}

func beginsParallel(fn *ast.FuncDecl) bool {
	if len(fn.Body.List) == 0 {
		return false
	}
	statement, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := statement.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "Parallel"
}

func saysWhyNot(fn *ast.FuncDecl) bool {
	for line := range strings.Lines(fn.Doc.Text()) {
		if reason, ok := strings.CutPrefix(line, notParallel); ok && strings.TrimSpace(reason) != "" {
			return true
		}
	}
	return false
}
