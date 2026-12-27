package main

import (
	"bytes"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What a pull request leaves to the run after the merge, and what of it still runs.
func TestAPullRequestStartsContainersOnlyForWhatTheyAreMadeOf(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	for _, c := range []struct {
		name            string
		files           []string
		deploy, scripts string // as outcome says it, empty when nothing reaches it
	}{
		{"the look of the web app", []string{"web/src/app/accessibility.css"}, "left", "left"},
		{"the web app", []string{"web/src/app/app.ts"}, "left", "left"},
		{"a package they import", []string{"internal/store/jobs.go"}, "left", "left"},
		{"a flow and the web app", []string{"internal/flow/default.go", "web/src/app/app.ts"}, "left", "left"},
		{"another command", []string{"cmd/partition/report.go"}, "left", "left"},
		{"a test of dispatch", []string{"cmd/partition/dispatch_test.go"}, "left", "left"},
		{"a document", []string{"docs/flow.md"}, "", ""},
		// Its test needs no container.
		{"the routes", []string{"web/src/app/app.routes.ts"}, "TestEveryRouteHasAPicture", "left"},
		{"the routes and a Compose file", []string{"web/src/app/app.routes.ts", "deploy/compose.yaml"}, "all", "left"},
		{"a Compose file", []string{"deploy/compose.yaml"}, "all", ""},
		{"a test of deploy", []string{"deploy/ports_test.go"}, "all", ""},
		{"the image", []string{"Dockerfile"}, "all", ""},
		{"a script of deploy", []string{"scripts/demo.sh"}, "all", ""},
		{"the turn", []string{"scripts/turn/main.go"}, "all", ""},
		{"a script of scripts", []string{"scripts/try-candidate.sh"}, "", "all"},
		{"a test of scripts", []string{"scripts/candidate_test.go"}, "", "all"},
		{"a migration", []string{"internal/store/migrations/0001_init.sql"}, "all", "all"},
		{"the flags of dispatch", []string{"cmd/partition/dispatchflags.go"}, "all", "all"},
		{"the start of worker", []string{"cmd/partition/worker.go"}, "all", "all"},
	} {
		p := ofPull(r, packages, c.files)
		got := outcome(p)
		if p.all != "" || got["deploy"] != c.deploy || got["scripts"] != c.scripts {
			t.Errorf("%s: all %q, deploy %q, scripts %q, want %q and %q", c.name, p.all, got["deploy"], got["scripts"], c.deploy, c.scripts)
		}
		// Nothing else is left out, and the run after the merge has all of it.
		whole := decide(r, packages, c.files)
		if len(whole.left)+len(whole.only) != 0 {
			t.Errorf("%s: the run after the merge leaves out %v, %v", c.name, whole.left, whole.only)
		}
		if reached := slices.Sorted(maps.Keys(got)); !slices.Equal(reached, sorted(whole.tests)) {
			t.Errorf("%s: %q, want %q", c.name, reached, sorted(whole.tests))
		}
		for folder, how := range got {
			if folder != "deploy" && folder != "scripts" && how != "all" {
				t.Errorf("%s: %s is %q", c.name, folder, how)
			}
		}
		parts, _ := started(t, p.lines())
		runs := c.deploy != "" && c.deploy != "left" || c.scripts == "all"
		if slices.Contains(parts, "containers") != runs {
			t.Errorf("%s starts %q", c.name, parts)
		}
	}
	for _, file := range []string{"go.mod", ".github/workflows/ci.yml", "new/thing.txt"} {
		if p := ofPull(r, packages, []string{file}); p.all == "" || p.lines() != "all=1\n" {
			t.Errorf("%s: in doubt everything runs: %q", file, p.lines())
		}
	}
	// What is left out is the part containers, all of it.
	var after []string
	for _, a := range r.AfterMerge {
		after = append(after, a.Package)
	}
	if slices.Sort(after); !strings.Contains(file(t, "scripts/verify.sh"), "\t"+strings.Join(after, " | ")+") echo containers ;;\n") {
		t.Errorf("after_merge names %q, not the part containers", after)
	}
}

// The app is built only for a test that runs.
func TestAPullRequestBuildsTheAppOnlyForItsTests(t *testing.T) {
	t.Parallel()
	packages := map[string]pkg{webPackage: {}, "b": {deps: map[string]bool{webPackage: true}}, "s": {deps: map[string]bool{"x": true}}, "x": {}}
	r := rules{Starts: []start{{Package: "s", Runs: "b"}}, AfterMerge: []afterMerge{{Package: "s"}}}
	if p := decide(r, packages, []string{"x/x.go"}); p.web != "build" {
		t.Errorf("after the merge: %q", p.web)
	}
	if p := ofPull(r, packages, []string{"x/x.go"}); p.web != "none" || p.left["s"] == "" {
		t.Errorf("a pull request: %q, %v", p.web, p.left)
	}
	r.AfterMerge[0].Package = "gone"
	if p := ofPull(r, packages, []string{"x/x.go"}); p.lines() != "all=1\n" {
		t.Errorf("a package that is gone: %q", p.lines())
	}
}

func TestTheRunAfterTheMergeNamesWhatThePullRequestLeftOut(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{
		"go.mod": "module m\n\ngo 1.26\n", "a/a.go": "package a\n", "s/s.go": "package s\nimport _ \"m/a\"\n",
	})
	rulesFile := filepath.Join(t.TempDir(), "rules.json")
	write(t, filepath.Dir(rulesFile), map[string]string{"rules.json": `{"after_merge": [{"package": "s", "why": "containers"}]}`})
	write(t, dir, map[string]string{"a/a.go": "package a // changed\n"})
	const said = "select: ./s was left out of the pull request"
	for _, c := range []struct {
		m             mode
		plan, message string
		says          bool
	}{
		{pull, "all=0\nweb=none\nsite=0\npackage=./a\n", "leaves to the run after the merge ./s: a/a.go changed: it depends on a", false},
		{full, "all=0\nweb=none\nsite=0\npackage=./a\npackage=./s\n", "tests ./s: a/a.go changed", true},
	} {
		var stdout, stderr bytes.Buffer
		run(dir, rulesFile, "HEAD", c.m, &stdout, &stderr)
		if stdout.String() != c.plan || !strings.Contains(stderr.String(), c.message) || strings.Contains(stderr.String(), said) != c.says {
			t.Errorf("mode %d: %q, %s", c.m, stdout.String(), stderr.String())
		}
	}
}
