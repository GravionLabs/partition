package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The list "leaves" of the rule of the light check, with a package of its own.
func leaving(t *testing.T, leaves string) (rules, map[string]pkg) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "rules.json")
	write(t, filepath.Dir(file), map[string]string{"rules.json": `{"light": {"leaves": ` + leaves + `}}`})
	r, err := readRules(file)
	if err != nil {
		t.Fatal(err)
	}
	return r, map[string]pkg{"a": {}, "b": {deps: map[string]bool{"a": true}}}
}

func TestTheLightCheckLeavesTheListedTestsToTheTrain(t *testing.T) {
	t.Parallel()
	const two = `[{"file": "b/slow_test.go", "run": ["TestSlow", "TestSlower"], "why": "slow"}, {"file": "b/other_test.go", "run": ["TestOther"], "why": "too"}]`
	for _, c := range []struct {
		name, leaves string
		files        []string
		skip         string // the line of the plan
	}{
		{"a file of the package", two, []string{"b/b.go"}, "skip=./b=^(TestOther|TestSlow|TestSlower)$\n"},
		{"a package it depends on", two, []string{"a/a.go"}, "skip=./b=^(TestOther|TestSlow|TestSlower)$\n"},
		{"the file of a test", two, []string{"b/slow_test.go"}, "skip=./b=^(TestOther)$\n"},
		{"the files of all", two, []string{"b/slow_test.go", "b/other_test.go"}, ""},
		{"an empty list", "[]", []string{"b/b.go"}, ""},
		{"a package that is not reached", `[{"file": "a/a_test.go", "run": ["TestA"], "why": "slow"}]`, []string{"b/b.go"}, ""},
	} {
		r, packages := leaving(t, c.leaves)
		lines := ofLight(r, packages, c.files).lines()
		if got := lines[strings.LastIndex(lines, "package="):]; !strings.HasSuffix(got, "./b\n"+c.skip) || strings.Contains(lines, "skip=") != (c.skip != "") {
			t.Errorf("%s: %q", c.name, lines)
		}
		for name, p := range map[string]plan{"the whole gate": decide(r, packages, c.files), "a pull request": ofPull(r, packages, c.files), "a session": selection(r, packages, c.files, true)} {
			if strings.Contains(p.lines(), "skip") {
				t.Errorf("%s: %s leaves tests out: %q", c.name, name, p.lines())
			}
		}
	}
	r, packages := leaving(t, `[{"file": "gone/a_test.go", "run": ["TestA"], "why": "slow"}]`)
	if got := ofLight(r, packages, []string{"a/a.go"}).lines(); got != "all=1\n" {
		t.Errorf("a package that is gone: %q", got)
	}
}

// Every name of the list of this repository is a test of the file it names, with a reason.
func TestEveryTestLeftToTheTrainExists(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	name := regexp.MustCompile(`^Test\w+$`)
	for _, l := range r.Light.Leaves {
		if _, ok := packages[path.Dir(l.File)]; !ok || !strings.HasSuffix(l.File, "_test.go") || l.Why == "" || len(l.Run) == 0 {
			t.Errorf("%s: no test file of a package with names and a reason", l.File)
			continue
		}
		source := file(t, l.File)
		for _, test := range l.Run {
			if !name.MatchString(test) || !strings.Contains(source, "\nfunc "+test+"(t *testing.T) {") {
				t.Errorf("%s has no test %s", l.File, test)
			}
		}
	}
}

func TestTheSelectionNamesWhatIsLeftToTheTrain(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{"go.mod": "module m\n\ngo 1.26\n", "a/a.go": "package a\n", "a/a_test.go": "package a\n"})
	rulesFile := filepath.Join(t.TempDir(), "rules.json")
	write(t, filepath.Dir(rulesFile), map[string]string{"rules.json": `{"light": {"leaves": [{"file": "a/a_test.go", "run": ["TestA"], "why": "it waits"}]}}`})
	write(t, dir, map[string]string{"a/a.go": "package a // changed\n"})
	const said = "select: leaves to the merge train TestA of ./a: it waits\n"
	for m, says := range map[mode]bool{light: true, pull: false, full: false, session: false} {
		var stdout, stderr bytes.Buffer
		run(dir, rulesFile, "HEAD", m, &stdout, &stderr)
		if strings.Contains(stderr.String(), said) != says || strings.Contains(stdout.String(), "skip=./a=^(TestA)$\n") != says {
			t.Errorf("mode %d: %q, %s", m, stdout.String(), stderr.String())
		}
	}
}

// runLight runs verify.sh with fake programs for a plan and returns its log, its output and whether it passed.
func runLight(t *testing.T, plan string, env []string, args ...string) (log, out string, ok bool) {
	t.Helper()
	dir, base := fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": file(t, "scripts/verify.sh"), "web/x": "", "site/x": ""})
	git(t, dir, "init", "--quiet")
	cmd := exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, args...)...)
	cmd.Env = append(append(base, "PLAN="+plan), env...)
	said, err := cmd.CombinedOutput()
	data, _ := os.ReadFile(filepath.Join(dir, "log"))
	return string(data), string(said), err == nil
}

// Only a plan of the light check leaves a test out, and only of its own package.
func TestVerifyLeavesATestOutOnlyInTheLightCheck(t *testing.T) {
	t.Parallel()
	const packages = "all=0\nweb=none\nsite=0\npackage=./a\npackage=./cmd/partition\n"
	const skip = "skip=./cmd/partition=^(TestX|TestY)$\n"
	for vet, args := range map[string][]string{"-vet=off ": {"--changed", "--light"}, "": {"--part", "cmd", "--changed", "--light"}} {
		log, out, ok := runLight(t, packages+"light=1\n"+skip, nil, args...)
		if !ok || !strings.Contains(log, "go test "+vet+"-timeout 30m -skip ^(TestX|TestY)$ example.com/partition/cmd/partition full=\n") ||
			strings.Count(log, "-skip") != 1 || strings.Count(log, "example.com/partition/cmd/partition") != 1 ||
			!strings.Contains(out, "leaves these tests of example.com/partition/cmd/partition to the merge train: ^(TestX|TestY)$") {
			t.Errorf("%q: passed %t: %s\n%s", args, ok, log, out)
		}
	}
	for name, plan := range map[string]string{"everything": "all=1\n", "a plan that is not light": packages + skip, "a line without names": packages + "light=1\nskip=./cmd/partition\n"} {
		log, out, ok := runLight(t, plan, nil, "--changed")
		if !ok || strings.Contains(log, "-skip") || !strings.Contains(log, "partition/deploy") || !strings.Contains(out, "everything runs") {
			t.Errorf("%s: passed %t: %s\n%s", name, ok, log, out)
		}
	}
	// A train, a release and a candidate make no selection.
	if log, _, ok := runLight(t, packages+"light=1\n"+skip, nil); !ok || strings.Contains(log, "-skip") {
		t.Errorf("without a selection: passed %t: %s", ok, log)
	}
}

// What runs beside the rest is waited for, its output is shown, and its failure is one of the light check.
func TestTheLightCheckFailsWithWhatRunsBesideIt(t *testing.T) {
	t.Parallel()
	const plan = "all=0\nweb=all\nsite=1\nlight=1\npackage=./a\npackage=./cmd/partition\npackage=./internal/worker\nskip=./cmd/partition=^(TestX)$\n"
	log, out, ok := runLight(t, plan, nil, "--changed", "--light")
	if !ok {
		t.Fatalf("it fails: %s\n%s", log, out)
	}
	order := func(before, after string) {
		if b, a := strings.Index(log, before), strings.Index(log, after); b < 0 || a < 0 || b > a {
			t.Errorf("%q does not run before %q: %s", before, after, log)
		}
	}
	order("npm run build full=\n", "go vet")
	order("npm run build full= in site", "go test")
	// They have a time limit each and get a quiet machine.
	order("go test -vet=off -timeout 30m example.com/partition/a", "npm run lint")
	order("-skip ^(TestX)$", "npm run lint")
	order("go test -vet=off -timeout 30m example.com/partition/internal/worker full=", "npm run lint")
	if strings.Count(log, "internal/worker") != 1 {
		t.Errorf("the tests of internal/worker do not run once: %s", log)
	}
	if strings.Count(log, "npm test full=\n") != 1 {
		t.Errorf("the tests of the web app do not run once: %s", log)
	}
	for _, name := range []string{"the site", "the linter", "the tests of example.com/partition/internal/worker", "the tests of example.com/partition/cmd/partition"} {
		if !strings.Contains(out, "verify: "+name+", which ran beside the rest:\n") {
			t.Errorf("the output of %s is not shown: %s", name, out)
		}
	}
	for _, c := range []struct{ name, tool, arguments, says string }{
		{"the site", "npm", "run build in site", "the site failed"},
		{"the lint of the web app", "npm", "run lint", ""},
		{"the tests of the web app", "npm", "test", ""},
		{"the build of the web app", "npm", "run build", ""},
		{"vet", "go", "vet ./...", ""},
		{"the build", "go", "build ./...", ""},
		{"the linter", "go", "run ./scripts/lint", "the linter failed"},
		{"the tests of which some are left out", "go", "test -vet=off -timeout 30m -skip ^(TestX)$ example.com/partition/cmd/partition", "partition/cmd/partition failed"},
		{"the tests that wait", "go", "test -vet=off -timeout 30m example.com/partition/internal/worker", "internal/worker failed"},
		{"the other tests", "go", "test -vet=off -timeout 30m example.com/partition/a", ""},
	} {
		log, out, ok := failing(t, plan, c.tool, c.arguments)
		if ok || !strings.Contains(out, c.says) || c.name != "the other tests" && !strings.Contains(log, "example.com/partition/a ") {
			t.Errorf("%s fails: passed %t: %s\n%s", c.name, ok, log, out)
		}
	}
}

// failing is runLight with one call of a tool that fails.
func failing(t *testing.T, plan, tool, arguments string) (log, out string, ok bool) {
	t.Helper()
	dir, env := fake(t)
	real := filepath.Join(dir, "bin", tool)
	if err := os.Rename(real, real+"-passes"); err != nil {
		t.Fatal(err)
	}
	write(t, dir, map[string]string{"scripts/verify.sh": file(t, "scripts/verify.sh"), "web/x": "", "site/x": "",
		"bin/" + tool: fmt.Sprintf("#!/bin/sh\nin=; [ \"$(basename \"$PWD\")\" = site ] && in=' in site'\n[ \"$*$in\" != '%s' ] || exit 1\nexec \"$0-passes\" \"$@\"\n", arguments)})
	if err := os.Chmod(real, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "--quiet")
	cmd := exec.Command("bash", filepath.Join(dir, "scripts/verify.sh"), "--changed", "--light")
	cmd.Env = append(env, "PLAN="+plan)
	said, err := cmd.CombinedOutput()
	data, _ := os.ReadFile(filepath.Join(dir, "log"))
	return string(data), string(said), err == nil
}

// The job that selects goes on with the light check, so that only the result waits for another runner.
func TestTheLightCheckIsTheJobThatSelects(t *testing.T) {
	t.Parallel()
	jobs := workflow(t, "ci.yml")
	step := stepOf(t, "select", "light")
	if step.Env["PLAN"] != "${{ steps.select.outputs.plan }}" || step.Shell != "bash" || jobs["select"].Outputs["light"] != "${{ steps.light.outcome }}" {
		t.Errorf("the light check: %+v, the output %q", step, jobs["select"].Outputs["light"])
	}
	if got := jobs["select"].Timeout; got < 15 {
		t.Errorf("the light check has %d minutes", got)
	}
	dir := t.TempDir()
	write(t, dir, map[string]string{"scripts/verify.sh": "#!/bin/sh\necho \"$1 $#\"\ncat \"$2\"\nexit \"$STATUS\"\n"})
	if err := os.Chmod(filepath.Join(dir, "scripts/verify.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"0", "1"} {
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", step.Run)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PLAN=all=0\nlight=1", "STATUS="+status, "RUNNER_TEMP="+t.TempDir())
		out, err := cmd.Output()
		if string(out) != "--plan 2\nall=0\nlight=1\n" || (err == nil) != (status == "0") {
			t.Errorf("status %s: %q, %v", status, out, err)
		}
	}
}

// A light check that did not run, was canceled or failed is never a green check light.
func TestTheCheckLightIsGreenOnlyForAGreenLightCheck(t *testing.T) {
	t.Parallel()
	verify := workflow(t, "ci.yml")["verify"]
	i := slices.IndexFunc(verify.Steps, func(s jobStep) bool { return s.Name == "Result of the parts" })
	if i < 0 {
		t.Fatal("no result")
	}
	step := verify.Steps[i]
	if step.Env["STEP"] != "${{ needs.select.outputs.step }}" || step.Env["LIGHT"] != "${{ needs.select.outputs.light }}" {
		t.Errorf("the result reads %v", step.Env)
	}
	results := []string{"success", "failure", "cancelled", "skipped", ""}
	for _, selection := range results {
		for _, check := range results {
			for _, parts := range results {
				cmd := exec.Command("bash", "-eo", "pipefail", "-c", step.Run)
				cmd.Env = append(os.Environ(), "STEP=light", "SELECT="+selection, "LIGHT="+check, "GATE="+parts, "TRAIN=", "RUN=")
				out, err := cmd.CombinedOutput()
				if (err == nil) != (selection == "success" && check == "success" && parts == "skipped") {
					t.Errorf("selection %q, light %q, parts %q: %v: %s", selection, check, parts, err, out)
				}
			}
		}
	}
}
