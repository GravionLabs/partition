package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// pushedBase runs the step of ci.yml that names the base of a push in dir, with a gh that answers as given, and
// returns that base.
func pushedBase(t *testing.T, dir, gh string, env ...string) string {
	t.Helper()
	var run string
	for _, step := range workflow(t, "ci.yml")["select"].Steps {
		if step.ID == "base" {
			run = step.Run
			if step.Shell != "bash" || step.Env["GH_TOKEN"] != "${{ github.token }}" {
				t.Errorf("the step base: shell %q, %v", step.Shell, step.Env)
			}
		}
	}
	bin, outputs := t.TempDir(), filepath.Join(t.TempDir(), "outputs")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n"+gh+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, map[string]string{"scripts/last-green.sh": file(t, "scripts/last-green.sh")})
	if err := os.Chmod(filepath.Join(dir, "scripts/last-green.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", run)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_REPOSITORY=owner/name", "GITHUB_OUTPUT="+outputs, "PUSHED=true", "PULL_BASE="), env...)
	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	// The script is no change of the repository that the test selects in.
	if err := os.RemoveAll(filepath.Join(dir, "scripts")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(outputs)
	if err != nil {
		t.Fatal(err)
	}
	sha, ok := strings.CutPrefix(strings.TrimSuffix(string(data), "\n"), "sha=")
	if !ok {
		t.Fatalf("the outputs %q", data)
	}
	return sha
}

// answers is a gh that names these commits for the green runs of pushes to release/next, each with a green verify,
// and knows nothing else.
func answers(commits ...string) string { return answersWith("success", commits...) }

// answersWith is answers with this conclusion of verify in the run of the first commit.
func answersWith(verify string, commits ...string) string {
	runs, first := "", ""
	for i, c := range commits {
		runs += c + " " + strconv.Itoa(100+i) + "\n"
		first = "100"
	}
	return `case "$1 $2 $3" in
"api repos/owner/name/actions/workflows/ci.yml/runs?branch=release/next&event=push&status=success&per_page=100 --jq") printf '` + runs + `' ;;
"api repos/owner/name/actions/runs/` + first + `/jobs?per_page=100 --jq") ` + verdict(verify) + ` ;;
"api repos/owner/name/actions/runs/"*"/jobs?per_page=100 --jq") echo success ;;
*) exit 1 ;;
esac`
}

func verdict(verify string) string {
	if verify == "" {
		return "exit 1"
	}
	return "echo " + verify
}

// commit writes a file and commits it, and returns the commit.
func commit(t *testing.T, dir, name string) string {
	t.Helper()
	write(t, dir, map[string]string{name: "package p\n"})
	git(t, dir, "add", name)
	git(t, dir, "commit", "--quiet", "-m", name)
	return git(t, dir, "rev-parse", "HEAD")
}

func TestAPushComparesWithTheLastGreenCommit(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{"go.mod": "module example.com/partition\n"})
	green := git(t, dir, "rev-parse", "HEAD")
	older := commit(t, dir, "a/a.go")
	newer := commit(t, dir, "b/b.go")
	head := commit(t, dir, "c/c.go")
	other := strings.Repeat("1", 40)
	for name, c := range map[string]struct{ gh, want string }{
		"the newest ancestor":        {answers(green, newer, older), newer},
		"whatever the order":         {answers(older, green), older},
		"not the commit itself":      {answers(head, green), green},
		"not one beside the history": {answers(other, green), green},
		"no green run":               {answers(), ""},
		"no ancestor":                {answers(other), ""},
		"not one inside a train":     {answersWith("skipped", newer, older), older},
		"only one inside a train":    {answersWith("skipped", newer), ""},
		"a job cannot be read":       {answersWith("", newer, older), ""},
		"the runs cannot be read":    {"echo " + newer + "; exit 1", ""},
	} {
		if got := pushedBase(t, dir, c.gh); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// A pull request asks for no run, and a script that fails leaves no base.
	if got := pushedBase(t, dir, "exit 1", "PUSHED=false", "PULL_BASE=abc"); got != "abc" {
		t.Errorf("a pull request: %q", got)
	}
	if got := pushedBase(t, dir, answers(green), "GITHUB_REPOSITORY="); got != "" {
		t.Errorf("a script that fails: %q", got)
	}
}

// Of three pushes the second waits and is dropped for the third: GitHub does so for runs of one group that is not
// cancelled. The run of the third then selects what only the second changed.
func TestTheThirdOfThreePushesChecksTheSecond(t *testing.T) {
	t.Parallel()
	var w struct {
		Concurrency struct {
			Group  string
			Cancel string `yaml:"cancel-in-progress"`
		}
	}
	if err := yaml.Unmarshal([]byte(file(t, ".github/workflows/ci.yml")), &w); err != nil {
		t.Fatal(err)
	}
	// The pushes of release/next, and no caller as it asks for everything (inputs.full): one name for every commit,
	// which no other run can get, as theirs start with ci-refs/.
	const pushes = "github.event_name == 'push' && !inputs.full && github.ref == 'refs/heads/release/next'"
	want := "${{ " + pushes + " && 'ci-push-release-next' || format('ci-{0}-{1}-{2}', github.ref, inputs.ref, " +
		"github.event_name == 'push' && !inputs.full && github.sha || github.event.action == 'labeled' && 'labeled' || '') }}"
	if w.Concurrency.Group != want {
		t.Errorf("the group is %q, want %q", w.Concurrency.Group, want)
	}
	if want := "${{ !(" + pushes + ") }}"; w.Concurrency.Cancel != want {
		t.Errorf("a run is cancelled if %q, want %q", w.Concurrency.Cancel, want)
	}
	for _, caller := range []string{"release.yml", "candidate.yml"} {
		if got := workflowPermissions(t, caller, "gate"); got["actions"] != "read" || got["contents"] != "read" {
			t.Errorf("%s grants %v: ci.yml does not start", caller, got)
		}
	}
	if got := workflowPermissions(t, "ci.yml", "select"); got["actions"] != "read" || got["contents"] != "read" {
		t.Errorf("select may %v", got)
	}

	dir := repo(t, map[string]string{"go.mod": "module example.com/partition\n\ngo 1.24\n", "a/a.go": "package a\n",
		"b/b.go": "package b\n", "c/c.go": "package c\n", "rules.json": "{}"})
	first := change(t, dir, "a/a.go")
	second := change(t, dir, "b/b.go")
	change(t, dir, "c/c.go")
	base := pushedBase(t, dir, answers(first))
	if base != first || base == second {
		t.Fatalf("the third compares with %s, want the first %s", base, first)
	}
	var stdout, stderr bytes.Buffer
	run(dir, filepath.Join(dir, "rules.json"), base, full, &stdout, &stderr)
	for _, want := range []string{"package=./b\n", "package=./c\n"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("the run of the third lacks %q: %q %q", want, stdout.String(), stderr.String())
		}
	}
	if strings.Contains(stdout.String(), "package=./a\n") {
		t.Errorf("what was tested green runs again: %q", stdout.String())
	}
}

func change(t *testing.T, dir, name string) string {
	t.Helper()
	write(t, dir, map[string]string{name: "package " + filepath.Base(filepath.Dir(name)) + "\n\nconst Changed = 1\n"})
	git(t, dir, "commit", "--quiet", "-am", name)
	return git(t, dir, "rev-parse", "HEAD")
}

func workflowPermissions(t *testing.T, name, job string) map[string]string {
	t.Helper()
	var w struct {
		Jobs map[string]struct{ Permissions map[string]string }
	}
	if err := yaml.Unmarshal([]byte(file(t, ".github/workflows/"+name)), &w); err != nil {
		t.Fatal(err)
	}
	return w.Jobs[job].Permissions
}
