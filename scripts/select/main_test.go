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
		{name: "a file for agents", files: []string{".agents/skills/web-page/SKILL.md"}, web: "none", exactlyTests: true},
		{name: "the rules for agents", files: []string{"AGENTS.md"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
		{name: "the glossary", files: []string{"GLOSSARY.md"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
		{name: "a document", files: []string{"docs/handover.md"}, web: "none", tests: []string{"docs"}, exactlyTests: true},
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
			tests: []string{"internal/flow", "cmd/partition", "deploy"}},
		{name: "the web app", files: []string{"web/src/app/app.ts"}, web: "all",
			tests: []string{"internal/web", "internal/dispatcher", "cmd/partition", "deploy", "scripts"},
			not:   []string{"internal/store", "internal/flow"}},
		{name: "a schema of the protocol", files: []string{"schema/protocol/read-state.schema.json"}, web: "all",
			tests: []string{"schema", "internal/protocol"}},
		{name: "a removed schema", files: []string{"schema/protocol/gone.schema.json"}, web: "all",
			tests: []string{"schema", "internal/protocol"}},
		{name: "the containers", files: []string{"deploy/compose.yaml"}, web: "build",
			tests: []string{"deploy", "docs"}, exactlyTests: true},
		{name: "the sign-in", files: []string{"deploy/keycloak/check.sh"}, web: "build",
			tests: []string{"deploy", "docs"}, exactlyTests: true},
		{name: "the image", files: []string{"Dockerfile"}, web: "build", tests: []string{"deploy"}, exactlyTests: true},
		{name: "test data of a package", files: []string{"internal/github/testdata/issues_labeled.json"}, web: "none",
			tests: []string{"internal/github"}, exactlyTests: true},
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
		if p.all == "" || p.web != "all" || len(p.tests) != len(packages) {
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
		run(dir, c.rules, c.base, &stdout, &stderr)
		if stdout.String() != "all=1\n" || !strings.Contains(stderr.String(), "everything runs: ") {
			t.Errorf("%s: %q, %q", name, stdout.String(), stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	write(t, dir, map[string]string{"a/a.go": "package a // changed\n"})
	run(dir, good, "HEAD", &stdout, &stderr)
	if stdout.String() != "all=0\nweb=none\npackage=./a\n" {
		t.Errorf("a change: %q, %q", stdout.String(), stderr.String())
	}
	for _, want := range []string{"gofmt and go vet", "leaves out web/", "tests ./a: a/a.go changed"} {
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

// What the rules leave to the workflow of the site.
var siteTests = "site/tests/"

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
		case strings.HasPrefix(file, siteTests):
			pages, err := os.ReadFile(filepath.Join(root, ".github/workflows/pages.yml"))
			if err != nil || !strings.Contains(string(pages), "pull_request:") {
				t.Errorf("%s: pages.yml does not test the site on a pull request", file)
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
					t.Errorf("%s reads %s, but a change of %s does not test %s: %v", test, m[1], file, folder, slices.Collect(maps.Keys(p.tests)))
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
	script := "#!/bin/sh\necho \"$(basename \"$0\") $* full=$PARTITION_TEST_FULL\" >>\"$LOG\"\n"
	files := map[string]string{}
	for _, name := range []string{"npm", "node", "gofmt"} {
		files["bin/"+name] = script
	}
	files["bin/go"] = script + "if [ \"$1\" = run ]; then printf '%s' \"$PLAN\"; exit \"${PLAN_STATUS:-0}\"; fi\n"
	// Without Docker: no database is started.
	files["bin/docker"] = "#!/bin/sh\nexit 1\n"
	write(t, dir, files)
	return dir, append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"LOG="+filepath.Join(dir, "log"), "PARTITION_TEST_FULL=")
}

func TestVerify(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile(filepath.Join(root, "scripts/verify.sh"))
	if err != nil {
		t.Fatal(err)
	}
	everything := []string{"npm ci full=1", "npm run lint full=1", "npm test full=1", "npm run build full=1",
		"go vet ./... full=1", "go test ./... full=1"}
	for _, c := range []struct {
		name, plan, status string
		args               []string
		want               []string
	}{
		{name: "no argument", want: everything},
		{name: "everything selected", args: []string{"--changed"}, plan: "all=1\n", want: everything},
		{name: "a selection that fails", args: []string{"--changed"}, plan: "all=0\nweb=none\n", status: "1", want: everything},
		{name: "a selection that says nothing", args: []string{"--changed"}, want: everything},
		{name: "packages", args: []string{"--changed", "abc"}, plan: "all=0\nweb=none\npackage=./a\npackage=./b\n",
			want: []string{"go vet ./... full=", "go test ./a ./b full="}},
		{name: "the app for a test", args: []string{"--changed"}, plan: "all=0\nweb=build\npackage=./a\n",
			want: []string{"npm ci full=", "npm run build full=", "go vet ./... full=", "go test ./a full="}},
		{name: "the web app", args: []string{"--changed"}, plan: "all=0\nweb=all\npackage=./a\n",
			want: []string{"npm ci full=", "npm run lint full=", "npm test full=", "npm run build full=", "go vet ./... full=", "go test ./a full="}},
		{name: "no test", args: []string{"--changed"}, plan: "all=0\nweb=none\n", want: []string{"go vet ./... full="}},
	} {
		dir, env := fake(t)
		write(t, dir, map[string]string{"scripts/verify.sh": string(script), "web/x": "", "main.go": ""})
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
			if strings.HasPrefix(line, "go run ") {
				if len(c.args) == 2 && !strings.Contains(line, "--base "+c.args[1]) {
					t.Errorf("%s: the base is not passed: %s", c.name, line)
				}
			} else if !strings.HasPrefix(line, "gofmt ") {
				got = append(got, line)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	dir, env := fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": string(script)})
	cmd := exec.Command("bash", filepath.Join(dir, "scripts/verify.sh"), "--change")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "usage:") {
		t.Errorf("an unknown argument: %v, %s", err, out)
	}
}
