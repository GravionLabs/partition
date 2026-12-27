package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// usesTheApp returns the tests of the files that use the web app or a browser,
// also through a declaration of these files: the packages web and browsertest,
// or a file of web/ or of the embedded app. web/src/testing/ is no part of the
// app; the rules name what reads it.
func usesTheApp(t *testing.T, sources map[string]any) []string {
	t.Helper()
	refers := map[string]map[string]bool{} // declaration, the names it mentions
	uses := map[string]bool{}
	var tests []string
	for name, source := range sources {
		f, err := parser.ParseFile(token.NewFileSet(), name, source, 0)
		if err != nil {
			t.Fatal(err)
		}
		imports := map[string]bool{}
		for _, i := range f.Imports {
			at, _ := strconv.Unquote(i.Path.Value)
			for _, of := range []string{"web", "browsertest"} {
				if strings.HasSuffix(at, "/internal/"+of) {
					if i.Name != nil {
						of = i.Name.Name
					}
					imports[of] = true
				}
			}
		}
		// A name of the package is a declaration of this file at its top, or one
		// that the parser does not resolve: of another file. A method is meant by
		// a selector, and kept with a dot before its name.
		top := func(i *ast.Ident) bool { return i.Obj == nil || f.Scope.Lookup(i.Name) == i.Obj }
		walk := func(declared []string, n ast.Node) {
			for _, d := range declared {
				if refers[d] == nil {
					refers[d] = map[string]bool{}
				}
				var visit func(ast.Node) bool
				visit = func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.Ident:
						if top(n) {
							refers[d][n.Name] = true
						}
					case *ast.KeyValueExpr:
						// A key names a field, not a declaration.
						if _, ok := n.Key.(*ast.Ident); ok {
							ast.Inspect(n.Value, visit)
							return false
						}
					case *ast.SelectorExpr:
						if x, ok := n.X.(*ast.Ident); ok && x.Obj == nil && imports[x.Name] {
							uses[d] = true
						}
						refers[d]["."+n.Sel.Name] = true
						ast.Inspect(n.X, visit)
						return false
					case *ast.Field:
						ast.Inspect(n.Type, visit)
						return false
					case *ast.BasicLit:
						v, err := strconv.Unquote(n.Value)
						if n.Kind == token.STRING && err == nil && !strings.Contains(v, "web/src/testing/") {
							for _, of := range []string{"../web", "web/static", "static/app", "<app-root", "web app is missing"} {
								if strings.Contains(v, of) {
									uses[d] = true
								}
							}
						}
					}
					return true
				}
				ast.Inspect(n, visit)
			}
		}
		for _, decl := range f.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				name := decl.Name.Name
				if decl.Recv != nil {
					name = "." + name
				}
				walk([]string{name}, decl)
				if decl.Recv == nil && strings.HasPrefix(decl.Name.Name, "Test") && decl.Name.Name != "TestMain" {
					tests = append(tests, decl.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.ValueSpec:
						var names []string
						for _, n := range spec.Names {
							names = append(names, n.Name)
						}
						walk(names, spec)
					case *ast.TypeSpec:
						walk([]string{spec.Name.Name}, spec)
					}
				}
			}
		}
	}
	for more := true; more; {
		more = false
		for d, names := range refers {
			for name := range names {
				if !uses[d] && name != d && uses[name] {
					uses[d], more = true, true
				}
			}
		}
	}
	tests = slices.DeleteFunc(tests, func(name string) bool { return !uses[name] })
	slices.Sort(tests)
	return tests
}

func TestATestThatUsesTheAppIsSeen(t *testing.T) {
	t.Parallel()
	got := usesTheApp(t, map[string]any{
		"a_test.go": `package a_test
import (
	w "github.com/GravionLabs/partition/internal/web"
	"github.com/GravionLabs/partition/internal/browsertest"
)
const page = "../../web/src/app/app.routes.ts"
type env struct{}
func (env) open() { browsertest.Chrome(nil) }
func TestImport(t *T) { w.Built() }
func TestConstant(t *T) { read(page) }
func TestMethod(t *T) { env{}.open() }
func TestHelper(t *T) { helper() }
func TestData(t *T) { read("../../web/src/testing/x.json") }
func TestOther(t *T) { read("../../docs/x.md") }
func TestSameNames(t *T) { helper := 1; _ = helper; _ = x.page; _ = y{open: 1} }
`,
		"b_test.go": `package a_test
func helper() { read("static/app/index.html") }
`,
	})
	if want := []string{"TestConstant", "TestHelper", "TestImport", "TestMethod"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// testSources are the test files of a folder of the repository.
func testSources(t *testing.T, folder string) map[string]any {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, folder, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]any{}
	for _, f := range files {
		sources[f] = nil
	}
	return sources
}

// A test that uses the app or a browser is named, so that the narrower run
// does not miss it; a name of the rules is a test that is there.
func TestTheNarrowerRunMissesNoTestOfTheApp(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	named := map[string][]string{}
	for _, a := range r.Apps {
		named[a.Package] = a.Run
	}
	found := 0
	for folder, k := range packages {
		// internal/web runs as a whole.
		if folder == webPackage || !k.deps[webPackage] {
			continue
		}
		want := usesTheApp(t, testSources(t, folder))
		found += len(want)
		got := slices.Sorted(slices.Values(named[folder]))
		if !slices.Equal(got, want) {
			t.Errorf("apps of %s in scripts/changed-paths.json: %v, but the tests that use the app or a browser are %v", folder, got, want)
		}
		delete(named, folder)
	}
	for folder := range named {
		t.Errorf("apps names %s, which does not embed the app", folder)
	}
	if found < 10 {
		t.Fatalf("only %d tests found", found)
	}
	for _, rule := range r.Rules {
		for _, name := range rule.Run {
			if !slices.ContainsFunc(rule.Tests, func(folder string) bool {
				for f := range testSources(t, folder) {
					parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
					if err != nil {
						t.Fatal(err)
					}
					if parsed.Scope.Lookup(name) != nil {
						return true
					}
				}
				return false
			}) {
				t.Errorf("%v: no test %s in %v", rule.Paths, name, rule.Tests)
			}
		}
	}
}

// outcome is what a selection does with each package it reaches: "all", "left"
// or the names of the tests that run.
func outcome(p plan) map[string]string {
	got := map[string]string{}
	for folder := range p.tests {
		got[folder] = "all"
	}
	for folder, s := range p.only {
		got[folder] += strings.Join(sorted(s.run), " ")
	}
	for folder := range p.left {
		got[folder] += "left"
	}
	return got
}

func TestTheNarrowerSelectionOfASession(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	app := map[string]string{}
	for _, a := range r.Apps {
		app[a.Package] = strings.Join(slices.Sorted(slices.Values(a.Run)), " ")
	}
	// What a change of the app is for the packages that only embed it.
	embedded := map[string]string{
		"internal/web": "all", "internal/browsertest": "all",
		"internal/dispatcher": app["internal/dispatcher"], "cmd/partition": app["cmd/partition"],
		"internal/demo": "left", "internal/mcp": "left", "deploy": "left", "scripts": "left",
		// The limit of lines reads every file of web/.
		"scripts/filesize": "all",
		// As the size reads web/src/.
		"scripts/complexity": "all",
	}
	// What the checks test for a spec, and a session does not.
	spec := map[string]string{}
	for folder := range embedded {
		spec[folder] = "left"
	}
	spec["scripts/filesize"], spec["scripts/complexity"] = "all", "all"
	// The same for the report and the searches, but for the package that runs one.
	besides := func(folder, run string) map[string]string {
		got := maps.Clone(spec)
		got[folder] = run
		return got
	}
	for _, c := range []struct {
		name  string
		files []string
		web   string
		want  map[string]string
		// has and not are checked where want is not the whole outcome.
		has map[string]string
		not []string
	}{
		{name: "the web app", files: []string{"web/src/app/app.ts"}, web: "all", want: embedded},
		{name: "the embedded stand-in", files: []string{"internal/web/static/standin.html"}, web: "build",
			has: map[string]string{"internal/dispatcher": app["internal/dispatcher"], "internal/mcp": "left", "deploy": "left"}},
		{name: "a spec", files: []string{"web/src/app/app.spec.ts"}, web: "all", want: spec},
		{name: "testing of the app", files: []string{"web/src/testing/other.ts"}, web: "all", want: spec},
		{name: "the report of the demo", files: []string{"web/src/testing/demo-report.json"}, web: "all",
			want: besides("cmd/partition", "TestTheWebAppIsTestedWithTheReportOfTheDemo")},
		{name: "the searches", files: []string{"web/src/testing/log-search.json"}, web: "all",
			want: besides("internal/dispatcher", "TestTheSearchesOfTheWebAppFindTheLines")},
		{name: "a spec beside the app", files: []string{"web/src/app/app.spec.ts", "web/src/app/app.ts"}, web: "all", want: embedded},
		{name: "the routes", files: []string{"web/src/app/app.routes.ts"}, web: "all",
			has: map[string]string{"deploy": "TestEveryRouteHasAPicture", "scripts": "left"}},
		// A Go file still tests every package that depends on it, and no starter.
		// deploy and scripts import the flows, so they depend on them.
		{name: "the flow", files: []string{"internal/flow/default.go"}, web: "all",
			has: map[string]string{"internal/flow": "all", "internal/dispatcher": "all", "cmd/partition": "all",
				"docs": "all", "scripts/select": "all", "deploy": "all", "scripts": "all"}},
		{name: "the binary", files: []string{"cmd/partition/main.go"}, web: "build",
			has: map[string]string{"cmd/partition": "all", "deploy": "left", "scripts": "left"}},
		{name: "the flow and the app", files: []string{"internal/flow/default.go", "web/src/app/app.ts"}, web: "all",
			has: map[string]string{"internal/dispatcher": "all", "cmd/partition": "all", "internal/web": "all"}},
		{name: "Go of the web package", files: []string{"internal/web/web.go", "web/src/app/app.ts"}, web: "all",
			has: map[string]string{"internal/dispatcher": "all", "cmd/partition": "all", "internal/mcp": "all", "deploy": "left"}},
		{name: "a file of deploy", files: []string{"deploy/compose.yaml", "web/src/app/app.ts"}, web: "all",
			has: map[string]string{"deploy": "all", "scripts": "left"}},
		{name: "a file a rule names for scripts", files: []string{"scripts/try-candidate.sh"}, web: "build",
			has: map[string]string{"scripts": "all"}, not: []string{"deploy"}},
		{name: "a script of deploy", files: []string{"scripts/demo.sh"}, web: "build", has: map[string]string{"deploy": "all"}},
		// screenshots.sh starts another program than the binary.
		{name: "the turn", files: []string{"scripts/turn/main.go"}, web: "build", has: map[string]string{"deploy": "all"}},
	} {
		p := selection(r, packages, c.files, true)
		got := outcome(p)
		if p.all != "" || p.web != c.web {
			t.Errorf("%s: all %q, web %q, want web %q", c.name, p.all, p.web, c.web)
		}
		if c.want != nil && !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		for folder, want := range c.has {
			if got[folder] != want {
				t.Errorf("%s: %s is %q, want %q", c.name, folder, got[folder], want)
			}
		}
		for _, folder := range c.not {
			if got[folder] != "" {
				t.Errorf("%s: %s is %q", c.name, folder, got[folder])
			}
		}
	}
	for _, file := range []string{"go.mod", "scripts/verify.sh", "new/thing.txt"} {
		p := selection(r, packages, []string{"web/src/app/app.ts", file}, true)
		if p.all == "" || len(p.tests) != len(packages) || len(p.only)+len(p.left) != 0 {
			t.Errorf("%s: in doubt everything runs: %q, %d, %v, %v", file, p.all, len(p.tests), p.only, p.left)
		}
	}
}

// A file a test reads selects its package also in the narrower selection.
func TestTheNarrowerSelectionKnowsWhatTheTestsRead(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	files := tracked(t)
	literal := regexp.MustCompile(`"((?:\.\./)+[^"]*)"`)
	read := 0
	for _, test := range files {
		folder := path.Dir(test)
		if !strings.HasSuffix(test, "_test.go") || folder == "scripts/select" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, test))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range literal.FindAllStringSubmatch(string(data), -1) {
			target := path.Join(folder, m[1])
			for _, file := range files {
				glob, _ := path.Match(target, file)
				if file != target && !glob && !strings.HasPrefix(file, target+"/") || strings.HasPrefix(file, folder+"/") {
					continue
				}
				// A test that names web/ as a whole takes axe-core from its
				// node_modules, or reads the app: no spec and no test helper.
				if target == "web" && matches(r.NotInApp, file) {
					continue
				}
				// What a test builds and starts is left to the checks.
				if slices.ContainsFunc(r.Starts, func(s start) bool {
					return s.Checks && s.Package == folder && strings.HasPrefix(file, s.Runs+"/")
				}) {
					continue
				}
				read++
				if p := selection(r, packages, []string{file}, true); p.all == "" && p.tests[folder] == "" && p.only[folder] == nil {
					t.Errorf("%s reads %s, but with --local a change of %s does not test %s", test, m[1], file, folder)
				}
			}
		}
	}
	if read < 20 {
		t.Fatalf("only %d reads found", read)
	}
}

func TestTheOutputNamesWhatIsLeftToTheChecks(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{
		"go.mod":                  "module m\n\ngo 1.26\n",
		"internal/web/web.go":     "package web\nimport _ \"embed\"\n//go:embed app.txt\nvar A string\n",
		"internal/web/app.txt":    "",
		"d/d.go":                  "package d\nimport _ \"m/internal/web\"\n",
		"m/m.go":                  "package m\nimport _ \"m/internal/web\"\n",
		"s/s.go":                  "package s\n",
		"rules/unused/ignored.md": "",
	})
	rulesFile := filepath.Join(t.TempDir(), "rules.json")
	write(t, filepath.Dir(rulesFile), map[string]string{"rules.json": `{
		"apps": [{"package": "d", "run": ["TestB", "TestA"]}],
		"starts": [{"package": "s", "runs": "d", "checks": true, "why": "it starts d"}]
	}`})
	write(t, dir, map[string]string{"internal/web/app.txt": "new"})
	var stdout, stderr bytes.Buffer
	run(dir, rulesFile, "HEAD", session, &stdout, &stderr)
	if want := "all=0\nweb=build\nsite=0\npackage=./internal/web\nonly=./d=^(TestA|TestB)$\n"; stdout.String() != want {
		t.Errorf("%q, want %q\n%s", stdout.String(), want, stderr.String())
	}
	for _, want := range []string{
		"tests of ./d only TestA, TestB: internal/web/app.txt changed",
		"leaves to the checks of the pull request every other test of ./d: ",
		"leaves to the checks of the pull request ./m: internal/web/app.txt changed: it depends on internal/web, which only embeds the app",
		"leaves to the checks of the pull request ./s: internal/web/app.txt changed: it starts d",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("not said: %q in %q", want, stderr.String())
		}
	}
	if strings.Contains(stderr.String(), "leaves out ./m") {
		t.Errorf("m is said to be reached by nothing: %q", stderr.String())
	}
	stdout.Reset()
	run(dir, rulesFile, "HEAD", full, &stdout, &stderr)
	if want := "all=0\nweb=build\nsite=0\npackage=./d\npackage=./internal/web\npackage=./m\npackage=./s\n"; stdout.String() != want {
		t.Errorf("without --local: %q, want %q", stdout.String(), want)
	}
}

func TestCIDoesNotUseTheNarrowerSelection(t *testing.T) {
	t.Parallel()
	if got := file(t, ".agents/config.json"); !strings.Contains(got, `"gate": "scripts/verify.sh --changed --local"`) {
		t.Errorf("the gate of a session: %s", got)
	}
	runs := 0
	for _, name := range []string{"ci.yml", "release.yml", "candidate.yml"} {
		for job, j := range workflow(t, name) {
			for _, step := range j.Steps {
				if strings.Contains(step.Run, "verify.sh") {
					runs++
				}
				if strings.Contains(step.Run, "--local") && strings.Contains(step.Run, "verify.sh") {
					t.Errorf("%s, job %s: CI leaves tests out: %s", name, job, step.Run)
				}
			}
		}
	}
	if runs == 0 {
		t.Error("no workflow runs the gate")
	}
}
