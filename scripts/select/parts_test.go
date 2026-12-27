package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// partNames are the parts CI runs.
func partNames(t *testing.T) []string {
	t.Helper()
	return workflow(t, "ci.yml")["gate"].Strategy.Matrix.Part
}

// runPart runs verify.sh with fake programs and returns what it called, without
// gofmt, and its output.
func runPart(t *testing.T, plan string, args ...string) (calls []string, out string) {
	t.Helper()
	dir, env := fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": file(t, "scripts/verify.sh"), "web/x": "", "site/x": "", "main.go": ""})
	git(t, dir, "init", "--quiet")
	cmd := exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, args...)...)
	cmd.Env = append(env, "PLAN="+plan)
	said, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%q: %v: %s", args, err, said)
	}
	log, err := os.ReadFile(filepath.Join(dir, "log"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(log)) {
		line = strings.TrimSuffix(line, "\n")
		if (!strings.HasPrefix(line, "go run ") || strings.HasPrefix(line, lintRun)) && !strings.HasPrefix(line, "gofmt ") {
			calls = append(calls, line)
		}
	}
	return calls, string(said)
}

// testedBy returns the packages a go test call of calls names.
func testedBy(calls []string) []string {
	var packages []string
	for _, call := range calls {
		if strings.HasPrefix(call, "go test -race ") {
			for _, word := range strings.Fields(call) {
				if _, folder, ok := strings.Cut(word, "example.com/partition/"); ok {
					packages = append(packages, folder)
				} else if folder, ok := strings.CutPrefix(word, "./"); ok {
					packages = append(packages, folder)
				}
			}
		}
	}
	return packages
}

// Every package of the module, one that is new among them, the web app and the
// site are in exactly one part, and each part runs them as the whole gate does.
func TestThePartsTogetherRunTheGate(t *testing.T) {
	t.Parallel()
	_, packages := real(t)
	all := append(sorted(packages), "internal/new")
	var plan strings.Builder
	plan.WriteString("all=0\nweb=all\nsite=1\n")
	for _, folder := range all {
		plan.WriteString("package=./" + folder + "\n")
	}
	want := map[string]string{
		"internal/dispatcher": "dispatcher", "internal/flow": "flow", "cmd/partition": "cmd",
		"deploy": "containers", "scripts": "containers", "internal/new": "rest",
	}
	parts := partNames(t)
	in := map[string][]string{}
	web, site, vet, lint := []string{}, []string{}, []string{}, []string{}
	for _, part := range parts {
		calls, out := runPart(t, plan.String(), "--part", part, "--changed", "abc")
		for _, folder := range testedBy(calls) {
			in[folder] = append(in[folder], part)
		}
		built := slices.Contains(calls, "npm run build full=")
		if !built {
			t.Errorf("%s: the app is not built for its tests: %q, %s", part, calls, out)
		}
		if slices.Contains(calls, "npm run lint full=") && slices.Contains(calls, "npm test full=") {
			web = append(web, part)
		}
		if slices.Contains(calls, "npm test full= in site") {
			site = append(site, part)
		}
		if slices.Contains(calls, "go vet ./... full=") {
			vet = append(vet, part)
		}
		if slices.Contains(calls, lintRun+"full=") {
			lint = append(lint, part)
		}
	}
	for _, folder := range all {
		if len(in[folder]) != 1 {
			t.Errorf("%s is in the parts %q", folder, in[folder])
		} else if part := want[folder]; part != "" && in[folder][0] != part || part == "" && in[folder][0] != "rest" {
			t.Errorf("%s is in the part %s", folder, in[folder][0])
		}
	}
	for name, got := range map[string][]string{"the web app": web, "the site": site, "vet": vet, "the linter": lint} {
		if !slices.Equal(got, []string{"rest"}) {
			t.Errorf("%s runs in %q", name, got)
		}
	}
	usage := "usage: verify.sh [--part " + strings.Join(parts, "|") + "]"
	if !strings.Contains(file(t, "scripts/verify.sh"), usage) {
		t.Errorf("the parts of the workflow are not those verify.sh names: %q", parts)
	}
}

// With everything selected every part runs with PARTITION_TEST_FULL=1, and the
// containers are alone on their runner.
func TestAPartOfEverything(t *testing.T) {
	t.Parallel()
	for part, want := range map[string][]string{
		"containers": {"npm ci full=1", "npm run build full=1",
			"go test -race -timeout 60m -p 1 example.com/partition/deploy example.com/partition/scripts full=1"},
		"rest": {"npm ci full=1", "npm run lint full=1", "npm test full=1", "npm run build full=1",
			"npm ci full=1 in site", "npm test full=1 in site", "npm run build full=1 in site", "go vet ./... full=1", lintRun + "full=1",
			"go tool -modfile=tools/go.mod govulncheck -show verbose ./... full=1",
			"go test -race -timeout 30m example.com/partition/a example.com/partition/b example.com/partition/scripts/select full=1"},
	} {
		for _, args := range [][]string{{"--part", part}, {"--part", part, "--changed"}} {
			if calls, out := runPart(t, "all=1\n", args...); !slices.Equal(calls, want) {
				t.Errorf("%q: %q, want %q: %s", args, calls, want, out)
			}
		}
	}
}

// A part without anything to run for a change passes, and the tests that run in
// part stay in their part.
func TestAPartWithNothingToRun(t *testing.T) {
	t.Parallel()
	const plan = "all=0\nweb=build\nsite=1\npackage=./a\nonly=./internal/dispatcher=^(TestX)$\n"
	for _, part := range []string{"flow", "cmd", "containers"} {
		calls, out := runPart(t, plan, "--part", part, "--changed", "--local")
		if len(calls) != 0 || !strings.Contains(out, "nothing to run") {
			t.Errorf("%s: %q, %s", part, calls, out)
		}
	}
	calls, _ := runPart(t, plan, "--part", "dispatcher", "--changed", "--local")
	want := []string{"npm ci full=", "npm run build full=", "go test -race -timeout 30m -run ^(TestX)$ ./internal/dispatcher full="}
	if !slices.Equal(calls, want) {
		t.Errorf("dispatcher: %q, want %q", calls, want)
	}
	calls, _ = runPart(t, plan, "--part", "rest", "--changed", "--local")
	if got := testedBy(calls); !slices.Equal(got, []string{"a"}) {
		t.Errorf("rest: %q", calls)
	}
	// rest has format and vet also when it has no test.
	calls, out := runPart(t, "all=0\nweb=none\nsite=0\npackage=./deploy\n", "--part", "rest", "--changed")
	if !slices.Equal(calls, checked("")) || !strings.Contains(out, "no Go test runs") {
		t.Errorf("rest without a test: %q, %s", calls, out)
	}

	dir, env := fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": file(t, "scripts/verify.sh")})
	for _, args := range [][]string{{"--part"}, {"--part", "flw"}, {"--changed", "--part", "flow"}} {
		cmd := exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "usage:") {
			t.Errorf("%q: %v, %s", args, err, out)
		}
	}
}

// The check verify sums the parts up: it always reports, and only success of all
// of them is green.
func TestTheCheckVerifyIsGreenOnlyForGreenParts(t *testing.T) {
	t.Parallel()
	jobs := workflow(t, "ci.yml")
	gate, verify := jobs["gate"], jobs["verify"]
	if gate.Strategy.FailFast == nil || *gate.Strategy.FailFast || len(gate.Strategy.Matrix.Part) == 0 {
		t.Errorf("the parts: %+v", gate.Strategy)
	}
	if verify.Needs != "gate" || verify.If != "${{ always() }}" || len(verify.Steps) != 1 {
		t.Fatalf("verify: needs %v, if %q, %d steps", verify.Needs, verify.If, len(verify.Steps))
	}
	step := verify.Steps[0]
	if step.Env["GATE"] != "${{ needs.gate.result }}" || step.Shell != "bash" {
		t.Errorf("verify: %v, shell %q", step.Env, step.Shell)
	}
	for result, green := range map[string]bool{"success": true, "failure": false, "cancelled": false, "skipped": false, "": false} {
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", step.Run)
		cmd.Env = append(os.Environ(), "GATE="+result)
		if out, err := cmd.CombinedOutput(); (err == nil) != green {
			t.Errorf("parts %q: %v: %s", result, err, out)
		}
	}
}

// A candidate may check a commit whose verify.sh knows no parts.
func TestACheckedCommitWithoutPartsRunsTheWholeGateOnce(t *testing.T) {
	t.Parallel()
	var run string
	for _, step := range workflow(t, "ci.yml")["gate"].Steps {
		if step.Name == "Gate" {
			run = step.Run
			if step.Env["REF"] != "${{ inputs.ref }}" || step.Env["PART"] != "${{ matrix.part }}" {
				t.Errorf("the environment of the gate: %v", step.Env)
			}
		}
	}
	for _, c := range []struct{ ref, part, script, want string }{
		{"abc", "rest", "", "ran \n"},
		{"abc", "flow", "", ""},
		{"abc", "flow", "# --part", "ran --part flow\n"},
		{"", "flow", "", "ran --part flow\n"},
	} {
		dir := t.TempDir()
		write(t, dir, map[string]string{"scripts/verify.sh": "#!/bin/sh\n" + c.script + "\necho \"ran $*\"\n"})
		if err := os.Chmod(filepath.Join(dir, "scripts/verify.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", run)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "REF="+c.ref, "PART="+c.part, "BASE=")
		out, err := cmd.Output()
		got := string(out)
		if strings.HasPrefix(got, "::notice::") {
			got = ""
		}
		if err != nil || got != c.want {
			t.Errorf("%+v: %q, %v", c, out, err)
		}
	}
}
