package main

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

const root = "../.."

var repository = sync.OnceValues(func() (map[string]pkg, error) { return load(root) })

func real(t *testing.T) (rules, map[string]pkg) {
	t.Helper()
	r, err := readRules(filepath.Join(root, "scripts", "changed-paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	packages, err := repository()
	if err != nil {
		t.Fatal(err)
	}
	return r, packages
}

func TestAChangeReachesWhatItCanAffect(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	for _, c := range []struct {
		name         string
		files        []string
		web          string
		tests, not   []string
		exactlyTests bool
	}{
		{name: "nothing", web: "none", exactlyTests: true},
		{name: "a file for agents", files: []string{".agents/skills/web-page/SKILL.md"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
		{name: "the configuration of the secret scan", files: []string{".gitleaks.toml"}, web: "none", tests: []string{"scripts/select"}, exactlyTests: true},
		{name: "the rules for agents", files: []string{"AGENTS.md"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
		{name: "an entry of a long function", files: []string{"scripts/filesize/longer/funcs/a.go+f.lines"}, web: "none", tests: []string{"docs", "scripts/filesize"}, exactlyTests: true},
		{name: "the glossary", files: []string{"GLOSSARY.md"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
		{name: "a document", files: []string{"docs/handover.md"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
		{name: "a setting", files: []string{"internal/worker/config.go"}, web: "build",
			tests: []string{"internal/worker", "scripts/complexity"}},
		{name: "the guide", files: []string{"docs/running.md"}, web: "build", tests: []string{"cmd/partition", "docs"}},
		{name: "a compared document", files: []string{"docs/protocol.md"}, web: "none",
			tests: []string{"docs", "internal/protocol"}, not: []string{"deploy", "scripts"}},
		// A test of web/ reads the types of the reference of events.
		{name: "the reference of events", files: []string{"docs/events.md"}, web: "all", tests: []string{"docs"}},
		// The dispatcher embeds the web app, so its test needs the app built.
		{name: "a document the dispatcher is compared with", files: []string{"docs/read.md"}, web: "build",
			tests: []string{"docs", "internal/protocol", "internal/dispatcher"}, not: []string{"deploy", "scripts"}},
		// A test of web/ reads the codes of the flows and of the dispatcher.
		{name: "the flow", files: []string{"internal/flow/default.go"}, web: "all",
			tests: []string{"internal/flow", "internal/dispatcher", "cmd/partition", "deploy", "scripts", "scripts/select", "docs"},
			not:   []string{"internal/notify"}},
		{name: "a code of the protocol", files: []string{"internal/protocol/read.go"}, web: "all",
			tests: []string{"internal/protocol", "internal/dispatcher"}},
		{name: "an embedded prompt", files: []string{"internal/flow/prompts/fix.md"}, web: "build",
			tests: []string{"internal/flow", "cmd/partition", "deploy", "scripts/complexity"}},
		{name: "the web app", files: []string{"web/src/app/app.ts"}, web: "all",
			tests: []string{"internal/web", "internal/browsertest", "internal/dispatcher", "cmd/partition", "deploy", "scripts", "scripts/filesize"},
			not:   []string{"internal/store", "internal/flow"}},
		{name: "a schema of the protocol", files: []string{"schema/protocol/read-state.schema.json"}, web: "all",
			tests: []string{"schema", "internal/protocol"}},
		{name: "a removed schema", files: []string{"schema/protocol/gone.schema.json"}, web: "all",
			tests: []string{"schema", "internal/protocol"}},
		{name: "the containers", files: []string{"deploy/compose.yaml"}, web: "build",
			tests: []string{"deploy", "docs"}, exactlyTests: true},
		{name: "the sign-in", files: []string{"deploy/keycloak/check.sh"}, web: "build",
			tests: []string{"deploy", "docs", "scripts/select"}, exactlyTests: true},
		{name: "the image", files: []string{"Dockerfile"}, web: "build", tests: []string{"deploy"}, exactlyTests: true},
		{name: "test data of a package", files: []string{"internal/github/testdata/issues_labeled.json"}, web: "none",
			tests: []string{"internal/github"}, exactlyTests: true},
		{name: "the linter", files: []string{".golangci.yml"}, web: "none", tests: []string{"scripts/lint"}, exactlyTests: true},
		// scripts/ is compared with the reference of environment variables.
		{name: "the baseline of the linter", files: []string{"scripts/lint-baseline.txt"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
		{name: "fixtures", files: []string{"testdata/flow/one.json"}, web: "none",
			tests: []string{"internal/flow"}, exactlyTests: true},
	} {
		p := decide(r, packages, c.files)
		got := sorted(p.tests)
		if p.all != "" || p.web != c.web {
			t.Errorf("%s: all %q, web %q, want web %q", c.name, p.all, p.web, c.web)
		}
		if c.exactlyTests && !slices.Equal(got, c.tests) {
			t.Errorf("%s: tests %v, want %v", c.name, got, c.tests)
		}
		for _, want := range c.tests {
			if !slices.Contains(got, want) {
				t.Errorf("%s: %s is not tested: %v", c.name, want, got)
			}
		}
		for _, no := range c.not {
			if slices.Contains(got, no) {
				t.Errorf("%s: %s is tested: %s", c.name, no, p.tests[no])
			}
		}
	}
}

func TestADocumentationChangeReachesTheSite(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	// The published pages are those of site/pages.mjs.
	list, err := os.ReadFile(filepath.Join(root, "site/pages.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ = bytes.Cut(list, []byte("export const pages = {"))
	list, _, _ = bytes.Cut(list, []byte("\n};"))
	reached := []string{"GLOSSARY.md", "README.md", "docs/gone.md",
		"site/pages.mjs", "site/src/components/Loop.astro", "web/src/app/app.ts"}
	for _, m := range regexp.MustCompile(`(?m)^  '?([a-z-]+)'?:`).FindAllSubmatch(list, -1) {
		if name := string(m[1]); name != "glossary" {
			reached = append(reached, "docs/"+name+".md")
		}
	}
	if len(reached) < 20 {
		t.Fatalf("only %d files found", len(reached))
	}
	for _, file := range reached {
		if p := decide(r, packages, []string{file}); p.siteWhy == "" {
			t.Errorf("%s: the site is left out: %q", file, p.all)
		}
	}
	for _, file := range []string{"AGENTS.md", "web/angular.json", "internal/flow/default.go", "deploy/compose.yaml"} {
		if p := decide(r, packages, []string{file}); p.all != "" || p.siteWhy != "" {
			t.Errorf("%s: the site runs: %q %q", file, p.all, p.siteWhy)
		}
	}
}

// What the site and its tests read outside site/ selects the site.
func TestTheRulesKnowWhatTheSiteReads(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	files := tracked(t)
	literal := regexp.MustCompile(`'((?:\.\./)+[^'$]*)'`)
	read := 0
	for _, source := range files {
		if !strings.HasPrefix(source, "site/tests/") && !strings.HasPrefix(source, "site/src/") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, source))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range literal.FindAllStringSubmatch(string(data), -1) {
			target := path.Join(path.Dir(source), m[1])
			if strings.HasPrefix(target, "site/") || !slices.Contains(files, target) {
				continue
			}
			read++
			if p := decide(r, packages, []string{target}); p.siteWhy == "" {
				t.Errorf("%s reads %s, but a change of it leaves out the site: %q", source, target, p.all)
			}
		}
	}
	if read < 5 {
		t.Fatalf("only %d reads found", read)
	}
}

func TestInDoubtEverythingRuns(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	for name, file := range map[string]string{
		"a path no rule knows":     "GitVersion.yml",
		"a new folder":             "new/thing.txt",
		"a removed embedded file":  "internal/flow/prompts/gone.md",
		"a Go file of no package":  "internal/gone/gone.go",
		"go.mod":                   "go.mod",
		"go.sum":                   "go.sum",
		"the tools of the gate":    "tools/go.mod",
		"the sums of the tools":    "tools/go.sum",
		"the Node.js version":      "web/.nvmrc",
		"a workflow":               ".github/workflows/ci.yml",
		"verify.sh":                "scripts/verify.sh",
		"the name of the gate":     ".agents/config.json",
		"the selection":            "scripts/select/main.go",
		"a test of the selection":  "scripts/select/main_test.go",
		"the rules":                "scripts/changed-paths.json",
		"the database of the gate": "deploy/compose.test.yaml",
	} {
		p := decide(r, packages, []string{"docs/running.md", file})
		if p.all == "" || p.web != "all" || p.siteWhy == "" || len(p.tests) != len(packages) {
			t.Errorf("%s (%s): all %q, web %q, %d of %d packages", name, file, p.all, p.web, len(p.tests), len(packages))
		}
	}
	broken := r
	broken.Rules = []rule{{Paths: []string{"x"}, Tests: []string{"gone"}}}
	if decide(broken, packages, []string{"x"}).all == "" {
		t.Error("a rule that names no package left something out")
	}
}

// git runs git in a repository of a test.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := output(dir, "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "--quiet")
	write(t, dir, files)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "--quiet", "-m", "base")
	return dir
}

func TestDependentsAlsoThroughTheirTests(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{
		"go.mod":      "module m\n\ngo 1.26\n",
		"a/a.go":      "package a\n",
		"b/b.go":      "package b\nimport _ \"m/a\"\n",
		"c/c.go":      "package c\n",
		"c/c_test.go": "package c_test\nimport _ \"m/b\"\n",
		"d/d.go":      "package d\nimport _ \"m/c\"\n",
		"e/e.go":      "package e\n",
		"e/e_test.go": "package e\nimport _ \"m/a\"\n",
	})
	packages, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := sorted(decide(rules{}, packages, []string{"a/a.go"}).tests)
	// d imports c, but not what the tests of c import.
	if want := []string{"a", "b", "c", "e"}; !slices.Equal(got, want) {
		t.Errorf("tests %v, want %v", got, want)
	}
}

func TestTheChangedFiles(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{"kept": "", "edited": "", "moved": "moved", "removed": "x", ".gitignore": "ignored\n"})
	base := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "update-ref", "refs/remotes/origin/release/next", base)
	git(t, dir, "mv", "moved", "there")
	git(t, dir, "commit", "--quiet", "-m", "move")
	if err := os.Remove(filepath.Join(dir, "removed")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, map[string]string{"edited": "new", "untracked": "", "ignored": ""})
	want := []string{"edited", "moved", "removed", "there", "untracked"}
	for _, given := range []string{"", base} {
		got, err := changes(dir, given)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("base %q: %v, %v, want %v", given, got, err, want)
		}
	}
	// The default is the merge base: what release/next got since is not a change.
	other := git(t, dir, "commit-tree", "-p", base, "-m", "theirs", git(t, dir, "mktree"))
	git(t, dir, "update-ref", "refs/remotes/origin/release/next", other)
	if got, err := changes(dir, ""); err != nil || !slices.Equal(got, want) {
		t.Errorf("after release/next moved: %v, %v, want %v", got, err, want)
	}
}

func TestWithoutABaseOrRulesEverythingRuns(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{"go.mod": "module m\n\ngo 1.26\n", "a/a.go": "package a\n"})
	good := filepath.Join(t.TempDir(), "rules.json")
	unknown := filepath.Join(t.TempDir(), "unknown.json")
	write(t, filepath.Dir(good), map[string]string{"rules.json": "{}"})
	write(t, filepath.Dir(unknown), map[string]string{"unknown.json": `{"except": []}`})
	for name, c := range map[string]struct{ rules, base string }{
		"no origin/release/next": {good, ""},
		"a base that is not":     {good, "0000000000000000000000000000000000000000"},
		"an option as base":      {good, "--all"},
		"no rules":               {filepath.Join(dir, "none.json"), "HEAD"},
		"a field not known":      {unknown, "HEAD"},
	} {
		var stdout, stderr bytes.Buffer
		run(dir, c.rules, c.base, full, &stdout, &stderr)
		if stdout.String() != "all=1\n" || !strings.Contains(stderr.String(), "everything runs: ") {
			t.Errorf("%s: %q, %q", name, stdout.String(), stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	sites := filepath.Join(t.TempDir(), "site.json")
	write(t, filepath.Dir(sites), map[string]string{"site.json": `{"rules": [{"paths": ["docs/"], "site": true, "why": "published"}]}`})
	write(t, dir, map[string]string{"docs/x.md": ""})
	run(dir, sites, "HEAD", full, &stdout, &stderr)
	if stdout.String() != "all=0\nweb=none\nsite=1\n" || !strings.Contains(stderr.String(), "runs tests and build of site/: docs/x.md changed: published") {
		t.Errorf("a document: %q, %q", stdout.String(), stderr.String())
	}
	if err := os.RemoveAll(filepath.Join(dir, "docs")); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	write(t, dir, map[string]string{"a/a.go": "package a // changed\n"})
	run(dir, good, "HEAD", full, &stdout, &stderr)
	if stdout.String() != "all=0\nweb=none\nsite=0\npackage=./a\n" {
		t.Errorf("a change: %q, %q", stdout.String(), stderr.String())
	}
	for _, want := range []string{"gofmt and go vet", "leaves out web/", "leaves out site/", "tests ./a: a/a.go changed"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("not said: %q in %q", want, stderr.String())
		}
	}
}

func tracked(t *testing.T) []string {
	t.Helper()
	out, err := output(root, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		t.Fatal(err)
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
}

func TestEveryFolderWithTestsIsReached(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	testFile := regexp.MustCompile(`(_test\.go|\.(spec|test)\.(ts|mjs|js))$`)
	found := 0
	for _, file := range tracked(t) {
		if !testFile.MatchString(file) {
			continue
		}
		found++
		p := decide(r, packages, []string{file})
		switch {
		case strings.HasPrefix(file, "scripts/select/"):
		case strings.HasSuffix(file, "_test.go"):
			if p.all != "" || p.tests[path.Dir(file)] == "" {
				t.Errorf("%s: its tests are not selected by a rule: %q", file, p.all)
			}
		case strings.HasPrefix(file, "web/"):
			if p.all != "" || p.web != "all" {
				t.Errorf("%s: no rule runs the tests of the web app: %q", file, p.all)
			}
		case strings.HasPrefix(file, "site/"):
			if p.all != "" || p.siteWhy == "" {
				t.Errorf("%s: no rule runs the tests of the site: %q", file, p.all)
			}
		default:
			t.Errorf("%s: a folder with tests that no rule reaches", file)
		}
	}
	if found < 50 {
		t.Fatalf("only %d test files found", found)
	}
}

// A test that reads a file outside its folder is selected when that changes.
func TestTheRulesKnowWhatTheTestsRead(t *testing.T) {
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
			// A file, those of a folder or those of a glob; what is not there is no read.
			for _, file := range files {
				glob, _ := path.Match(target, file)
				if file != target && !glob && !strings.HasPrefix(file, target+"/") || strings.HasPrefix(file, folder+"/") {
					continue
				}
				read++
				if p := decide(r, packages, []string{file}); p.all == "" && p.tests[folder] == "" {
					t.Errorf("%s reads %s, but a change of %s does not test %s: %v; add a rule to scripts/changed-paths.json", test, m[1], file, folder, slices.Collect(maps.Keys(p.tests)))
				}
			}
		}
	}
	if read < 20 {
		t.Fatalf("only %d reads found", read)
	}
}

func TestEveryPathOfTheRulesIsThere(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	files := tracked(t)
	var patterns, names []string
	for _, e := range r.Everything {
		patterns = append(patterns, e.Paths...)
	}
	for _, rule := range r.Rules {
		patterns = append(patterns, rule.Paths...)
		names = append(append(names, rule.Tests...), rule.Changes...)
		if rule.Why == "" {
			t.Errorf("%v has no reason", rule.Paths)
		}
	}
	for _, s := range r.Starts {
		names = append(names, s.Package, s.Runs)
	}
	for _, a := range r.AfterMerge {
		names = append(names, a.Package)
		for _, n := range a.Needs {
			patterns = append(patterns, n.Paths...)
			if a.Why == "" || n.Why == "" {
				t.Errorf("%s, %v has no reason", a.Package, n.Paths)
			}
		}
	}
	for _, g := range r.Light.Gate {
		patterns = append(patterns, g.Paths...)
		if g.Why == "" {
			t.Errorf("%v has no reason", g.Paths)
		}
	}
	// The repository has no .claude/ yet.
	patterns = slices.DeleteFunc(patterns, func(p string) bool { return p == ".claude/" })
	for _, p := range patterns {
		if !slices.ContainsFunc(files, func(f string) bool { return match(p, f) }) {
			t.Errorf("no file matches %s", p)
		}
	}
	for _, name := range names {
		if _, ok := packages[name]; !ok {
			t.Errorf("%s is no package", name)
		}
	}
}

// fake writes programs that log how they are called in place of those of verify.sh.
func fake(t *testing.T) (dir string, env []string) {
	t.Helper()
	dir = t.TempDir()
	bin := filepath.Join(dir, "bin")
	script := "#!/bin/sh\nin=; [ \"$(basename \"$PWD\")\" = site ] && in=' in site'\necho \"$(basename \"$0\") $* full=$PARTITION_TEST_FULL$in\" >>\"$LOG\"\n"
	files := map[string]string{}
	for _, name := range []string{"npm", "node", "gofmt"} {
		files["bin/"+name] = script
	}
	files["bin/go"] = "#!/bin/sh\nif [ \"$1\" = list ]; then shift; [ \"$*\" = ./... ] && set -- ./a ./deploy ./b ./scripts ./scripts/select; " +
		"for p; do echo \"example.com/partition/${p#./}\"; done; exit; fi\n" +
		// The turn of the gate is taken by the program TURN names, when a test
		// gives one, and is otherwise neither logged nor taken.
		"if [ \"$1 $2\" = \"run ./scripts/turn\" ]; then shift 2; [ -z \"$TURN\" ] || exec \"$TURN\" \"$@\"; exit 0; fi\n" +
		strings.TrimPrefix(script, "#!/bin/sh\n") +
		"[ \"$1 $2\" != \"run ./scripts/leftovers\" ] || exit \"${LEFTOVERS_STATUS:-0}\"\n" +
		"[ \"$1 $2\" != \"run ./scripts/lint\" ] || exit \"${LINT_STATUS:-0}\"\n" +
		"if [ \"$1\" = run ]; then printf '%s' \"$PLAN\"; exit \"${PLAN_STATUS:-0}\"; fi\n" +
		"[ \"$1\" != test ] || exit \"${TEST_STATUS:-0}\"\n" +
		"if [ \"$1\" = tool ]; then printf '%s\\n' \"$VULN_REPORT\"; exit \"${VULN_STATUS:-0}\"; fi\n"
	// Without Docker: no database is started.
	files["bin/docker"] = "#!/bin/sh\nexit 1\n"
	write(t, dir, files)
	return dir, append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"LOG="+filepath.Join(dir, "log"), "PARTITION_TEST_FULL=", "TURN=",
		// Not that of the machine, which a gate around this test holds.
		"PARTITION_GATE_TURN_FILE="+filepath.Join(dir, "turn"))
}

// lintRun is how verify.sh starts the linter.
const lintRun = "go run ./scripts/lint "

// checked is what verify.sh runs on the whole repository before the Go tests.
func checked(full string) []string {
	return []string{"go vet ./... full=" + full, lintRun + "full=" + full}
}

func TestVerify(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile(filepath.Join(root, "scripts/verify.sh"))
	if err != nil {
		t.Fatal(err)
	}
	app := []string{"npm ci full=1", "npm run lint full=1", "npm test full=1", "npm run build full=1"}
	site := func(full string) []string {
		return []string{"npm ci full=" + full + " in site", "npm test full=" + full + " in site", "npm run build full=" + full + " in site"}
	}
	named := func(packages []string) string {
		return " example.com/partition/" + strings.Join(packages, " example.com/partition/") + " full="
	}
	tested := func(packages ...string) string { return "go test -race -timeout 30m" + named(packages) }
	// The packages with containers, one after the other; deploy waits for its
	// turn behind other runs.
	alone := func(packages ...string) string { return "go test -race -timeout 60m -p 1" + named(packages) }
	// The containers of deploy and scripts take the network from the browsers
	// of the others.
	vulncheck := "go tool -modfile=tools/go.mod govulncheck -show verbose ./... full=1"
	everything := slices.Concat(app, site("1"), checked("1"), []string{vulncheck, tested("a", "b", "scripts/select") + "1", alone("deploy", "scripts") + "1"})
	for _, c := range []struct {
		name, plan, status string
		args               []string
		want               []string
	}{
		{name: "no argument", want: everything},
		{name: "everything selected", args: []string{"--changed"}, plan: "all=1\n", want: everything},
		{name: "a selection that fails", args: []string{"--changed"}, plan: "all=0\nweb=none\nsite=0\n", status: "1", want: everything},
		{name: "a selection that says nothing", args: []string{"--changed"}, want: everything},
		{name: "packages", args: []string{"--changed", "abc"}, plan: "all=0\nweb=none\nsite=0\npackage=./a\npackage=./b\n",
			want: append(checked(""), tested("a", "b"))},
		{name: "deploy alone", args: []string{"--changed"}, plan: "all=0\nweb=none\nsite=0\npackage=./deploy\n",
			want: append(checked(""), alone("deploy"))},
		{name: "containers apart", args: []string{"--changed"}, plan: "all=0\nweb=none\nsite=0\npackage=./scripts\npackage=./a\npackage=./deploy\n",
			want: append(checked(""), tested("a"), alone("scripts", "deploy"))},
		{name: "the site", args: []string{"--changed"}, plan: "all=0\nweb=none\nsite=1\npackage=./a\n",
			want: slices.Concat(site(""), checked(""), []string{tested("a")})},
		// The selection of a base commit that does not know the site.
		{name: "a selection without a word on the site", args: []string{"--changed"}, plan: "all=0\nweb=none\n",
			want: slices.Concat(site(""), checked(""))},
		{name: "the app for a test", args: []string{"--changed"}, plan: "all=0\nweb=build\nsite=0\npackage=./a\n",
			want: slices.Concat([]string{"npm ci full=", "npm run build full="}, checked(""), []string{tested("a")})},
		{name: "the web app", args: []string{"--changed"}, plan: "all=0\nweb=all\nsite=0\npackage=./a\n",
			want: slices.Concat([]string{"npm ci full=", "npm run lint full=", "npm test full=", "npm run build full="}, checked(""), []string{tested("a")})},
		{name: "no test", args: []string{"--changed"}, plan: "all=0\nweb=none\nsite=0\n", want: checked("")},
		{name: "some tests of packages", args: []string{"--changed", "--local"},
			plan: "all=0\nweb=none\nsite=0\npackage=./a\nonly=./b=^(TestX|TestY)$\nonly=./deploy=^(TestZ)$\n",
			want: append(checked(""), tested("a"), "go test -race -timeout 30m -run ^(TestX|TestY)$ ./b full=",
				"go test -race -timeout 60m -run ^(TestZ)$ ./deploy full=")},
		{name: "some tests only", args: []string{"--changed", "--local", "abc"}, plan: "all=0\nweb=none\nsite=0\nonly=./b=^(TestX)$\n",
			want: append(checked(""), "go test -race -timeout 30m -run ^(TestX)$ ./b full=")},
		{name: "a pull request", args: []string{"--changed", "--pull", "abc"}, plan: "all=0\nweb=none\nsite=0\npackage=./a\n",
			want: append(checked(""), tested("a"))},
		{name: "govulncheck alone", args: []string{"--vulnerabilities"}, want: []string{vulncheck}},
		{name: "everything with --local", args: []string{"--changed", "--local"}, plan: "all=1\n", want: everything},
	} {
		dir, env := fake(t)
		write(t, dir, map[string]string{"scripts/verify.sh": string(script), "web/x": "", "site/x": "", "main.go": ""})
		git(t, dir, "init", "--quiet")
		cmd := exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, c.args...)...)
		cmd.Env = append(env, "PLAN="+c.plan, "PLAN_STATUS="+c.status)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", c.name, err, out)
		}
		log, err := os.ReadFile(filepath.Join(dir, "log"))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for line := range strings.Lines(string(log)) {
			line = strings.TrimSuffix(line, "\n")
			if strings.HasPrefix(line, "go run ") && !strings.HasPrefix(line, lintRun) {
				if last := c.args[len(c.args)-1]; !strings.HasPrefix(last, "--") && !strings.Contains(line, "--base "+last) {
					t.Errorf("%s: the base is not passed: %s", c.name, line)
				}
				for _, narrower := range []string{"--local", "--pull", "--light"} {
					if strings.Contains(line+" ", " "+narrower+" ") != slices.Contains(c.args, narrower) {
						t.Errorf("%s: %s is not passed as given: %s", c.name, narrower, line)
					}
				}
			} else if !strings.HasPrefix(line, "gofmt ") {
				got = append(got, line)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// With Docker it removes what stopped runs left before it starts its
	// database, and goes on when that fails.
	for _, status := range []string{"0", "1"} {
		dir, env := fake(t)
		write(t, dir, map[string]string{"scripts/verify.sh": string(script),
			"bin/docker": "#!/bin/sh\necho \"docker $*\" >>\"$LOG\"\n"})
		git(t, dir, "init", "--quiet")
		cmd := exec.Command("bash", filepath.Join(dir, "scripts/verify.sh"), "--changed")
		cmd.Env = append(env, "PLAN=all=0\nweb=none\nsite=0\npackage=./a\n", "PLAN_STATUS=0", "LEFTOVERS_STATUS="+status)
		out, err := cmd.CombinedOutput()
		log, _ := os.ReadFile(filepath.Join(dir, "log"))
		removal := strings.Index(string(log), "go run ./scripts/leftovers")
		start := strings.Index(string(log), " up --detach")
		if err != nil || removal < 0 || start < removal || !strings.Contains(string(log), tested("a")) {
			t.Errorf("leftovers with status %s: %v, %s\n%s", status, err, out, log)
		}
		if said := strings.Contains(string(out), "could not remove what stopped test runs left"); said != (status == "1") {
			t.Errorf("leftovers with status %s: %s", status, out)
		}
	}
	// A failure of the first tests does not hide those of deploy, and is kept.
	dir, env := fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": string(script)})
	git(t, dir, "init", "--quiet")
	cmd := exec.Command("bash", filepath.Join(dir, "scripts/verify.sh"), "--changed")
	cmd.Env = append(env, "PLAN=all=0\nweb=none\nsite=0\npackage=./deploy\npackage=./a\n", "TEST_STATUS=1")
	out, err := cmd.CombinedOutput()
	log, _ := os.ReadFile(filepath.Join(dir, "log"))
	if err == nil || !strings.Contains(string(log), tested("a")) || !strings.Contains(string(log), alone("deploy")) {
		t.Errorf("tests that fail: %v, %s\n%s", err, out, log)
	}
	// Without Node.js the site and the web app are left out, and it says so.
	dir, env = fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": string(script), "web/x": "", "site/x": ""})
	git(t, dir, "init", "--quiet")
	bin := filepath.Join(dir, "bin")
	for _, name := range []string{"node", "npm"} {
		if err := os.Remove(filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"bash", "basename", "dirname", "git", "xargs"} {
		at, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(at, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	without := exec.Command("bash", filepath.Join(dir, "scripts/verify.sh"))
	without.Env = append(env, "PATH="+bin)
	out, err = without.CombinedOutput()
	for _, want := range []string{"the web app in web/ is not built", "the site in site/ is not built or tested"} {
		if err != nil || !strings.Contains(string(out), want) {
			t.Errorf("without Node.js: %v, not said: %q in %s", err, want, out)
		}
	}

	// A finding of the linter fails the gate, also without a test to run.
	dir, env = fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": string(script)})
	git(t, dir, "init", "--quiet")
	cmd = exec.Command("bash", filepath.Join(dir, "scripts/verify.sh"), "--changed")
	cmd.Env = append(env, "PLAN=all=0\nweb=none\nsite=0\n", "LINT_STATUS=1")
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Errorf("a linter that fails: %s", out)
	}

	// A failure of the tests that run in part is kept.
	dir, env = fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": string(script)})
	git(t, dir, "init", "--quiet")
	cmd = exec.Command("bash", filepath.Join(dir, "scripts/verify.sh"), "--changed", "--local")
	cmd.Env = append(env, "PLAN=all=0\nweb=none\nsite=0\nonly=./b=^(TestX)$\n", "TEST_STATUS=1")
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Errorf("tests that run in part and fail: %s", out)
	}

	dir, env = fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": string(script)})
	for _, args := range [][]string{{"--change"}, {"--local"}, {"--changed", "abc", "--local"}, {"--changed", "--loca"}, {"--changed", "--pull", "--local"}, {"--changed", "--light", "--pull"}, {"--pull"}, {"--vulnerabilities", "--changed"}, {"--part", "rest", "--vulnerabilities"}} {
		cmd = exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "usage:") {
			t.Errorf("%q: %v, %s", args, err, out)
		}
	}

	// govulncheck prints what it found, and fails the gate only when the code reaches a
	// vulnerability or it did not check, with a message that says which.
	for _, c := range []struct {
		name, report, status, said string
	}{
		{name: "a module the code does not reach", report: "your code doesn't appear to call these vulnerabilities", status: "0"},
		{name: "a reached vulnerability", report: "Vulnerability #1: GO-0000-0000", status: "3", said: "the code reaches a known vulnerability"},
		{name: "no database", report: "govulncheck: fetching vulnerabilities: connection refused", status: "1", said: "could not load its vulnerability database"},
		{name: "an unreadable database", report: "creating client: unrecognized vulndb format", status: "1", said: "could not load its vulnerability database"},
		{name: "another failure", report: "govulncheck: loading packages", status: "1", said: "govulncheck failed with status 1"},
	} {
		dir, env := fake(t)
		write(t, dir, map[string]string{"scripts/verify.sh": string(script), "web/x": "", "site/x": ""})
		git(t, dir, "init", "--quiet")
		for _, args := range [][]string{nil, {"--vulnerabilities"}} {
			cmd := exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, args...)...)
			cmd.Env = append(env, "VULN_REPORT="+c.report, "VULN_STATUS="+c.status)
			out, err := cmd.CombinedOutput()
			if (err == nil) != (c.said == "") || !strings.Contains(string(out), c.report) || !strings.Contains(string(out), c.said) {
				t.Errorf("%s, %q: %v, %s", c.name, args, err, out)
			}
			if blamed := strings.Contains(string(out), "could not load its vulnerability database"); blamed != strings.Contains(c.said, "vulnerability database") {
				t.Errorf("%s, %q: the database is blamed: %v: %s", c.name, args, blamed, out)
			}
		}
	}
}
