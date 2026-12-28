package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Which step a pull request gets, by the rules of this repository.
func TestOnlyAPullRequestOfTheTrainGetsTheLightCheck(t *testing.T) {
	t.Parallel()
	r, err := readRules(filepath.Join(root, "scripts/changed-paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	const agent = "agent/12-delivery"
	for _, c := range []struct {
		name, branch string
		files, gone  []string
		light        bool
	}{
		{"code of an item", agent, []string{"internal/flow/default.go", "docs/flow.md"}, nil, true},
		{"a test in a protected folder", agent, []string{"internal/webauth/webauth_test.go"}, nil, true},
		{"a test that is taken away", agent, []string{"internal/flow/x_test.go"}, []string{"internal/flow/x_test.go"}, false},
		{"another file that is taken away", agent, []string{"internal/flow/x.go"}, []string{"internal/flow/x.go"}, true},
		{"a workflow", agent, []string{"docs/flow.md", ".github/workflows/ci.yml"}, nil, false},
		{"a protected path", agent, []string{"internal/store/migrations/0001_init.sql"}, nil, false},
		{"the rule itself", agent, []string{"scripts/select/main.go"}, nil, false},
		{"a test where nothing is merged", agent, []string{"docs/adr/a_test.go"}, nil, false},
		{"foreign code in a new folder", agent, []string{"new/package-lock.json"}, nil, false},
		{"a branch of a person", "feat/agent/12", []string{"docs/flow.md"}, nil, false},
		{"a branch of Renovate", "renovate/pgx", []string{"docs/flow.md"}, nil, false},
		{"a branch of a fork, which CI does not name", "", []string{"docs/flow.md"}, nil, false},
		{"no change", agent, nil, nil, false},
	} {
		if why := r.Light.needsGate(c.branch, c.files, c.gone); (why == "") != c.light {
			t.Errorf("%s: light %t, the reason for the gate is %q", c.name, c.light, why)
		}
	}
	if (lightRule{}).needsGate(agent, []string{"docs/flow.md"}, nil) == "" {
		t.Error("without a rule the light check runs")
	}
}

// The step as CI asks for it, by the files that differ from the base.
func TestTheStepIsReadFromTheDifference(t *testing.T) {
	t.Parallel()
	dir := repo(t, map[string]string{"a.go": "package a\n", "a_test.go": "package a\n", "p/x": "1",
		"rules.json": `{"light": {"branches": ["agent/"], "gate": [{"paths": ["p/"], "why": "protected"}]}}`})
	rulesFile := filepath.Join(dir, "rules.json")
	says := func(rulesFile, base string) string {
		var stdout, stderr strings.Builder
		step(dir, rulesFile, base, "agent/1", &stdout, &stderr)
		return stdout.String()
	}
	write(t, dir, map[string]string{"a.go": "package a // changed\n"})
	if got := says(rulesFile, "HEAD"); got != "light\n" {
		t.Errorf("a change: %q", got)
	}
	if got := says(rulesFile, "gone"); got != "gate\n" {
		t.Errorf("a base that is not there: %q", got)
	}
	if got := says(filepath.Join(dir, "none.json"), "HEAD"); got != "gate\n" {
		t.Errorf("no rules: %q", got)
	}
	if err := os.Remove(filepath.Join(dir, "a_test.go")); err != nil {
		t.Fatal(err)
	}
	if got := says(rulesFile, "HEAD"); got != "gate\n" {
		t.Errorf("a test that is gone: %q", got)
	}
}

// What the light check leaves out is what the train runs: the containers, the
// database and the app that is only built for tests. Every other test runs in both.
func TestTheLightCheckLeavesOnlyContainersToTheTrain(t *testing.T) {
	t.Parallel()
	r, packages := real(t)
	for _, c := range []struct {
		name  string
		files []string
		web   string
		left  []string
		only  string // what still runs of deploy
	}{
		{"a flow", []string{"internal/flow/default.go"}, "all", []string{"deploy", "scripts"}, ""},
		{"a package without the app", []string{"internal/store/jobs.go"}, "none", []string{"deploy", "scripts"}, ""},
		{"the flags of dispatch", []string{"cmd/partition/dispatchflags.go"}, "none", []string{"deploy", "scripts"}, ""},
		{"the image", []string{"Dockerfile"}, "none", []string{"deploy"}, ""},
		{"a document", []string{"docs/handover.md"}, "none", nil, ""},
		{"the routes", []string{"web/src/app/app.routes.ts"}, "all", []string{"scripts"}, "TestEveryRouteHasAPicture"},
	} {
		p, whole := ofLight(r, packages, c.files), decide(r, packages, c.files)
		if p.all != "" || p.web != c.web || !slices.Equal(sorted(p.left), c.left) {
			t.Errorf("%s: all %q, web %q, left %q", c.name, p.all, p.web, sorted(p.left))
		}
		if got := outcome(p)["deploy"]; c.only != "" && got != c.only {
			t.Errorf("%s: of deploy runs %q", c.name, got)
		}
		reached := slices.Sorted(slices.Values(slices.Concat(sorted(p.tests), sorted(p.only), sorted(p.left))))
		if !slices.Equal(reached, sorted(whole.tests)) {
			t.Errorf("%s: %q, but the change reaches %q", c.name, reached, sorted(whole.tests))
		}
		if !strings.Contains(p.lines(), "\nlight=1\n") || strings.Contains(whole.lines(), "light") {
			t.Errorf("%s: the plans %q and %q", c.name, p.lines(), whole.lines())
		}
	}
	if p := ofLight(r, packages, []string{"new/thing.txt"}); p.lines() != "all=1\n" {
		t.Errorf("in doubt: %q", p.lines())
	}
}

// The light check starts no database although there is Docker, and says so.
func TestTheLightCheckStartsNoDatabase(t *testing.T) {
	t.Parallel()
	const plan = "all=0\nweb=all\nsite=0\nlight=1\npackage=./a\npackage=./internal/flow\n"
	run := func(plan string, args ...string) (log, out string) {
		dir, env := fake(t)
		write(t, dir, map[string]string{"scripts/verify.sh": file(t, "scripts/verify.sh"), "web/x": "", "site/x": "",
			"bin/docker": "#!/bin/sh\necho \"docker $*\" >>\"$LOG\"\n"})
		git(t, dir, "init", "--quiet")
		cmd := exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, args...)...)
		cmd.Env = append(env, "PLAN="+plan)
		said, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v: %s", args, err, said)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "log"))
		return string(data), string(said)
	}
	const says = "starts no database and no containers"
	log, out := run(plan, "--part", "rest", "--changed", "--light")
	if strings.Contains(log, "docker") || !strings.Contains(out, says) || !strings.Contains(out, "without the race detector") {
		t.Errorf("rest: %s\n%s", log, out)
	}
	for _, want := range []string{" --light", "npm run lint", "npm test", "npm run build", "go vet ./...", "go build ./...", lintRun, "go test -timeout 30m example.com/partition/a "} {
		if !strings.Contains(log, want) {
			t.Errorf("rest does not run %q: %s", want, log)
		}
	}
	// The other parts build the app for tests that need the database too.
	log, _ = run(plan, "--part", "flow", "--changed", "--light")
	if strings.Contains(log, "npm") || strings.Contains(log, "docker") || !strings.Contains(log, "example.com/partition/internal/flow") {
		t.Errorf("flow: %s", log)
	}
	// In doubt everything runs, with the database, and so does the train.
	for _, args := range [][]string{{"--changed", "--light"}, nil} {
		if log, out := run("all=1\n", args...); !strings.Contains(log, "up --detach") || strings.Contains(out, says) || !strings.Contains(log, "partition/deploy") || strings.Contains(strings.ReplaceAll(log, "go test -race ", ""), "go test") {
			t.Errorf("%q: %s", args, log)
		}
	}
}

// The job select takes the light check only when the base commit says so and its
// plan is one, and never for the push of a train or without a branch.
func TestCITakesTheStepOfTheBase(t *testing.T) {
	t.Parallel()
	// The program of the base answers --step, verify.sh writes what it is asked for.
	program := func(says string) string {
		return "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"slices\"\n)\n\nfunc main() {\n" +
			"\tif slices.Contains(os.Args, \"agent/1\") && slices.Contains(os.Args, \"--step\") {\n\t\tfmt.Println(\"" + says + "\")\n\t\treturn\n\t}\n\tos.Exit(1)\n}\n"
	}
	const verify = "#!/bin/sh\n[ \"$4\" = --light ] && echo \"$LIGHT_PLAN\" >\"$2\" || echo all=0 >\"$2\"\necho rest\n"
	with := func(says string) (dir, base string) {
		dir = repo(t, map[string]string{"scripts/select/main.go": program(says), "scripts/changed-paths.json": "{}", "scripts/verify.sh": verify})
		if err := os.Chmod(filepath.Join(dir, "scripts/verify.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		base = git(t, dir, "rev-parse", "HEAD")
		// The change brings a rule of its own.
		write(t, dir, map[string]string{"scripts/select/main.go": program("light")})
		return dir, base
	}
	light, lightBase := with("light")
	gate, gateBase := with("gate")
	const plan = "all=0\nlight=1"
	for _, c := range []struct{ name, dir, base, branch, event, plan, want string }{
		{"an item", light, lightBase, "agent/1", "pull_request", plan, "light"},
		{"the base says gate", gate, gateBase, "agent/1", "pull_request", plan, "gate"},
		{"no branch: a fork or the label", light, lightBase, "", "pull_request", plan, "gate"},
		{"a branch the rule fails for", light, lightBase, "other", "pull_request", plan, "gate"},
		{"everything is selected", light, lightBase, "agent/1", "pull_request", "all=1", "gate"},
		{"a push", light, lightBase, "agent/1", "push", plan, "gate"},
		{"a train, which has no base", light, "", "agent/1", "push", plan, "gate"},
	} {
		_, got, out := selectParts(t, c.dir, "BASE="+c.base, "BRANCH="+c.branch, "EVENT="+c.event, "LIGHT_PLAN="+c.plan)
		if step := stepIn(out); step != c.want || (step == "light") != strings.Contains(got, "light=1") {
			t.Errorf("%s: the step %q with the plan %q: %s", c.name, step, got, out)
		}
	}
	steps := workflow(t, "ci.yml")["select"].Steps
	const branch = "${{ github.event_name == 'pull_request' && github.event.pull_request.head.repo.full_name == github.repository " +
		"&& !contains(github.event.pull_request.labels.*.name, 'partition:full-gate') && github.head_ref || '' }}"
	if got := steps[len(steps)-1].Env["BRANCH"]; got != branch {
		t.Errorf("BRANCH is %q", got)
	}
}

func stepIn(out string) string {
	if m := regexp.MustCompile(`(?m)^gate: the step (\w+)$`).FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}

// GitHub takes a skipped check for a passed one. So no job that may be skipped is
// named verify, and the light check and the gate are one job with two names.
func TestNoSkippedCheckStandsForTheGate(t *testing.T) {
	t.Parallel()
	names := func(workflow string) map[string]string {
		var w struct {
			Jobs map[string]struct{ Name string }
		}
		if err := yaml.Unmarshal([]byte(file(t, ".github/workflows/"+workflow)), &w); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for id, j := range w.Jobs {
			out[id] = j.Name
		}
		return out
	}
	ci := names("ci.yml")
	if want := "${{ needs.select.outputs.step == 'light' && 'light' || 'verify' }}"; ci["verify"] != want {
		t.Errorf("the result of ci.yml is named %q", ci["verify"])
	}
	if got := workflow(t, "ci.yml")["select"].Outputs["step"]; got != "${{ steps.select.outputs.step }}" {
		t.Errorf("the output step is %q", got)
	}
	if _, ok := ci["light"]; ok {
		t.Error("ci.yml has a job light of its own")
	}
	full := workflow(t, "full-gate.yml")
	if got := names("full-gate.yml")["result"]; got != "${{ github.event.label.name == 'partition:full-gate' && 'verify' || 'another label' }}" {
		t.Errorf("the result of full-gate.yml is named %q", got)
	}
	if got := full["result"].If; got != "always() && github.event.label.name == 'partition:full-gate'" {
		t.Errorf("the result of full-gate.yml runs if %q", got)
	}
	if j := full["gate"]; j.If != "github.event.label.name == 'partition:full-gate'" || j.Uses != "./.github/workflows/ci.yml" || j.With["full"] != false {
		t.Errorf("the gate of full-gate.yml: %+v", j)
	}
	if got := workflowPermissions(t, "full-gate.yml", "gate")["actions"]; got != "read" {
		t.Errorf("ci.yml may not read Actions: %q", got)
	}
	result := full["result"].Steps[0]
	for _, c := range []string{"success", "failure", "cancelled", "skipped", ""} {
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", result.Run)
		cmd.Env = append(os.Environ(), "GATE="+c)
		if err := cmd.Run(); (err == nil) != (c == "success") {
			t.Errorf("a gate that is %q: %v", c, err)
		}
	}
	// Both run for one head: the group of a run the label started is its own.
	if group := file(t, ".github/workflows/ci.yml"); !strings.Contains(group, "github.event.action == 'labeled' && 'labeled'") {
		t.Error("the gate of the label and the run of the push cancel each other")
	}
}
