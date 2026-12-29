package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type job struct {
	If       string
	Needs    any
	Strategy struct {
		FailFast *bool `yaml:"fail-fast"`
		Matrix   struct{ Part string }
	}
	Uses    string
	With    map[string]any
	Env     map[string]string
	Outputs map[string]string
	Steps   []jobStep
	Timeout int `yaml:"timeout-minutes"`
}

type jobStep struct {
	Name, Run, Shell, Uses string
	ID, If                 string
	With                   map[string]any
	Env                    map[string]string
}

// stepOf returns the step of a job of ci.yml with the id.
func stepOf(t *testing.T, job, id string) jobStep {
	t.Helper()
	for _, step := range workflow(t, "ci.yml")[job].Steps {
		if step.ID == id {
			return step
		}
	}
	t.Fatalf("the job %s has no step %s", job, id)
	return jobStep{}
}

func workflow(t *testing.T, name string) map[string]job {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".github/workflows", name))
	if err != nil {
		t.Fatal(err)
	}
	var w struct{ Jobs map[string]job }
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	return w.Jobs
}

// A merge train is merged when its branch is green, so a push to it has to run the gate, and all of it: the
// condition of BASE names release/next only (TestCIRunsTheSelectionOfTheBase).
func TestCIRunsOnTheBranchesOfTrains(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(root, ".github/workflows/ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		On struct {
			Push struct{ Branches []string }
		}
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"release/next", "partition/train/**"} {
		if !slices.Contains(w.On.Push.Branches, want) {
			t.Errorf("a push to %s does not run the gate: %v", want, w.On.Push.Branches)
		}
	}
}

func TestCIRunsTheSelectionOfTheBase(t *testing.T) {
	t.Parallel()
	env := workflow(t, "ci.yml")["select"].Env
	if got, want := env["PULL_BASE"], "${{ !inputs.full && github.event_name == 'pull_request' && "+
		"github.base_ref == 'release/next' && github.event.pull_request.base.sha || '' }}"; got != want {
		t.Errorf("PULL_BASE is %q", got)
	}
	if got, want := env["PUSHED"], "${{ !inputs.full && github.event_name == 'push' && github.ref == 'refs/heads/release/next' }}"; got != want {
		t.Errorf("PUSHED is %q", got)
	}
	for _, caller := range []string{"release.yml", "candidate.yml"} {
		if job := workflow(t, caller)["gate"]; job.Uses != "./.github/workflows/ci.yml" || job.With["full"] != true {
			t.Errorf("%s does not run everything: %v", caller, job.With)
		}
	}

	// The step itself: the change removes the selection and brings its own.
	says := func(name string) map[string]string {
		return map[string]string{
			"scripts/select/main.go":     name,
			"scripts/changed-paths.json": name,
			"scripts/verify.sh": "#!/bin/sh\ncase \"$EVENT\" in\npull_request) [ \"$1 $3 $4 $5\" = \"--parts --changed --pull $BASE\" ] ;;\n" +
				"*) [ \"$1 $3 $4 $5\" = \"--parts --changed $BASE \" ] ;;\nesac || exit 2\n" +
				"cat \"$PARTITION_GATE_SELECTOR/select/main.go\" >\"$2\"\nprintf '%s\\n' \"$SAYS\"\nexit \"$STATUS\"\n",
		}
	}
	dir := repo(t, says("base's"))
	with := git(t, dir, "rev-parse", "HEAD")
	write(t, dir, says("its own"))
	git(t, dir, "commit", "--quiet", "-am", "change")
	git(t, dir, "rm", "--quiet", "-r", "scripts/select", "scripts/changed-paths.json")
	git(t, dir, "commit", "--quiet", "-m", "without")
	without := git(t, dir, "rev-parse", "HEAD")
	write(t, dir, says("its own"))

	const all = `["dispatcher","flow","cmd","containers","rest"]`
	for name, c := range map[string]struct{ base, says, status, parts, plan string }{
		"a selected run":            {with, "flow rest", "0", `["flow","rest"]`, "base's"},
		"only rest":                 {with, "rest", "0", `["rest"]`, "base's"},
		"every part":                {with, "dispatcher flow cmd containers rest", "0", all, "base's"},
		"a base without it":         {without, "rest", "0", all, ""},
		"a new branch":              {strings.Repeat("0", 40), "rest", "0", all, ""},
		"everything is asked":       {"", "rest", "0", all, ""},
		"a selection that fails":    {with, "rest", "1", all, ""},
		"a selection without parts": {with, "", "0", all, ""},
		"a part that is not known":  {with, "flw rest", "0", all, ""},
		"no rest":                   {with, "flow", "0", all, ""},
		"another answer":            {with, "verify: * rest", "0", all, ""},
	} {
		for _, event := range []string{"pull_request", "push"} {
			parts, plan, out := selectParts(t, dir, "BASE="+c.base, "SAYS="+c.says, "STATUS="+c.status, "EVENT="+event)
			if parts != c.parts || plan != c.plan {
				t.Errorf("%s, %s: the parts %s with the plan %q, want %s with %q: %s", name, event, parts, plan, c.parts, c.plan, out)
			}
		}
	}
}

// selectParts runs the step of ci.yml that says which parts start, in dir, and returns its outputs.
func selectParts(t *testing.T, dir string, env ...string) (parts, plan, out string) {
	t.Helper()
	step := stepOf(t, "select", "select")
	outputs := filepath.Join(t.TempDir(), "outputs")
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", step.Run)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "ALL="+step.Env["ALL"], "RUNNER_TEMP="+t.TempDir(), "GITHUB_OUTPUT="+outputs), env...)
	said, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%q: %v: %s", env, err, said)
	}
	data, err := os.ReadFile(outputs)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)^step=(?:light|gate)\nparts=([^\n]*)\nplan<<END_OF_PLAN\n(.*)\nEND_OF_PLAN\n$`).FindStringSubmatch(string(data))
	if m == nil {
		t.Fatalf("%q: the outputs %q", env, data)
	}
	return m[1], m[2], string(said)
}

// The parts of the job select are the matrix, its plan is what each part runs, and nothing but a missing base, a
// green merge train or a tested release leaves a step of it out.
func TestThePartsComeFromTheSelection(t *testing.T) {
	t.Parallel()
	jobs := workflow(t, "ci.yml")
	from, gate := jobs["select"], jobs["gate"]
	if from.If != "" || gate.If != "needs.select.outputs.train == '' && needs.select.outputs.tested == '' && needs.select.outputs.step != 'light'" {
		t.Errorf("a condition: select %q, gate %q", from.If, gate.If)
	}
	// One cache for the light check and the part that fills it; the short job of a push must not write it.
	for name, want := range map[string]string{"select": "${{ github.event_name == 'pull_request' && 'tools/go.sum' || '' }}", "gate": "${{ matrix.part == 'rest' && 'tools/go.sum' || '' }}"} {
		for _, step := range jobs[name].Steps {
			if got := step.With["cache-dependency-path"]; strings.HasPrefix(step.Uses, "actions/setup-go@") && got != want {
				t.Errorf("the cache of %s goes by %v", name, got)
			}
		}
	}
	if gate.Needs != "select" || gate.Strategy.Matrix.Part != "${{ fromJSON(needs.select.outputs.parts) }}" {
		t.Errorf("the gate needs %v and runs the parts %q", gate.Needs, gate.Strategy.Matrix.Part)
	}
	for _, name := range []string{"parts", "plan"} {
		if got, want := from.Outputs[name], "${{ steps.select.outputs."+name+" }}"; got != want {
			t.Errorf("the output %s is %q", name, got)
		}
	}
	for i, step := range from.Steps {
		want := ""
		switch {
		case step.Uses != "" && strings.HasPrefix(step.Uses, "actions/checkout@"):
			want = "env.PULL_BASE != '' || env.PUSHED == 'true' || env.RELEASED == 'true'"
		case step.ID == "light" || strings.HasPrefix(step.Uses, "actions/setup-node@"):
			want = "steps.select.outputs.step == 'light'"
		case step.Uses != "":
			want = "steps.base.outputs.sha != ''"
		case step.ID == "train":
			want = "env.PUSHED == 'true'"
		case step.ID == "tested":
			want = "env.RELEASED == 'true'"
		case step.ID == "select" || step.ID == "base":
			want = "steps.train.outputs.state == '' && steps.tested.outputs.run == ''"
		default:
			t.Errorf("step %d of select is not known", i)
		}
		if step.If != want {
			t.Errorf("step %d of select runs if %q, want %q", i, step.If, want)
		}
	}
	if step := stepOf(t, "select", "select"); step.Shell != "bash" {
		t.Errorf("without shell bash a failed git archive is not seen: shell %q", step.Shell)
	} else if step.Env["BASE"] != "${{ steps.base.outputs.sha }}" {
		t.Errorf("the selection compares with %q", step.Env["BASE"])
	} else if step.Env["EVENT"] != "${{ github.event_name }}" {
		t.Errorf("a pull request is not told from a push: %q", step.Env["EVENT"])
	}
}

// Only the label build:containers runs the containers of a pull request, beside ci.yml: another label starts no
// job, cancels nothing and leaves no skipped check in place of a required one.
func TestOnlyItsLabelRequestsTheContainers(t *testing.T) {
	t.Parallel()
	read := func(name string) (w struct {
		On struct {
			Pull struct{ Types []string } `yaml:"pull_request"`
		}
		Concurrency struct {
			Group  string
			Cancel any `yaml:"cancel-in-progress"`
		}
	}) {
		if err := yaml.Unmarshal([]byte(file(t, ".github/workflows/"+name)), &w); err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := read("containers.yml")
	if !slices.Equal(w.On.Pull.Types, []string{"labeled"}) {
		t.Errorf("it starts for %q", w.On.Pull.Types)
	}
	if w.Concurrency.Cancel != false || !strings.Contains(w.Concurrency.Group, "${{ github.event.label.name }}") {
		t.Errorf("another label cancels a run: %+v", w.Concurrency)
	}
	ci := workflow(t, "ci.yml")
	for name, j := range workflow(t, "containers.yml") {
		if j.If != "github.event.label.name == 'build:containers'" {
			t.Errorf("the job %s runs if %q", name, j.If)
		}
		if _, ok := ci[name]; ok {
			t.Errorf("the job %s has the name of one of ci.yml: skipped, it would hide that check", name)
		}
		if run := j.Steps[len(j.Steps)-1].Run; run != "scripts/verify.sh --part containers" {
			t.Errorf("the job %s runs %q", name, run)
		}
	}
	// Without types it is opened, synchronize and reopened: no label.
	if types := read("ci.yml").On.Pull.Types; len(types) != 0 {
		t.Errorf("ci.yml starts for %q", types)
	}
}

// A candidate is published only behind a green gate. A pull request starts no gate here, as ci.yml runs its own.
func TestACandidateIsPublishedOnlyAfterItsGate(t *testing.T) {
	t.Parallel()
	jobs := workflow(t, "candidate.yml")
	if got, want := jobs["gate"].If, "github.event_name == 'workflow_dispatch' && needs.check.outputs.build == 'true'"; got != want {
		t.Errorf("the gate runs if %q, want %q", got, want)
	}
	// Build runs on a pull request too.
	if got, want := jobs["build"].If, "needs.check.outputs.build == 'true'"; got != want {
		t.Errorf("the build runs if %q, want %q", got, want)
	}
	// A job without a status function in its condition is skipped when one it needs did not succeed.
	publish := jobs["publish"]
	if needs, ok := publish.Needs.([]any); !ok || !slices.Contains(needs, any("gate")) || !slices.Contains(needs, any("build")) {
		t.Errorf("publish does not need the gate and the build: %v", publish.Needs)
	}
	if want := "github.event_name == 'workflow_dispatch'"; publish.If != want {
		t.Errorf("publish runs if %q, want %q", publish.If, want)
	}
	for name, j := range jobs {
		if name != "gate" && j.Uses != "" {
			t.Errorf("the job %s calls %s", name, j.Uses)
		}
	}

	var w struct {
		Concurrency struct {
			Group  string
			Cancel string `yaml:"cancel-in-progress"`
		}
	}
	if err := yaml.Unmarshal([]byte(file(t, ".github/workflows/candidate.yml")), &w); err != nil {
		t.Fatal(err)
	}
	if got, want := w.Concurrency.Cancel, "${{ github.event_name == 'pull_request' }}"; got != want {
		t.Errorf("a run is canceled by %q, want %q", got, want)
	}
	if got, want := w.Concurrency.Group, "candidate-${{ github.event_name == 'pull_request' && github.ref || 'publish' }}"; got != want {
		t.Errorf("the group is %q, want %q", got, want)
	}
}

func file(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCILintsTheWorkflowsAndScansForSecrets(t *testing.T) {
	t.Parallel()
	agents := file(t, "docs/agents-md-refs/workflows.md")
	pinned := regexp.MustCompile(`@[0-9a-f]{40}$`)
	for name, c := range map[string]struct {
		depth    any
		commands []string
	}{
		"lint-workflows": {nil, []string{"actionlint", "zizmor --offline --config .github/zizmor.yml .github/workflows"}},
		"secrets": {0, []string{`gitleaks git --config .gitleaks.toml --redact --verbose --ignore-gitleaks-allow ` +
			`--log-opts="--diff-merges=first-parent HEAD" .`}},
	} {
		j, ok := workflow(t, "ci.yml")[name]
		if !ok || j.If != "" {
			t.Errorf("the job %s is not there or has a condition: %q", name, j.If)
			continue
		}
		var runs []string
		checkout := false
		for _, step := range j.Steps {
			runs = append(runs, strings.Split(step.Run, "\n")...)
			if step.Uses != "" && !pinned.MatchString(step.Uses) {
				t.Errorf("%s: %s is not pinned to a commit", name, step.Uses)
			}
			if strings.HasPrefix(step.Uses, "actions/checkout@") {
				checkout = true
				// A candidate is checked at its commit, not at that of the run.
				if step.With["ref"] != "${{ inputs.ref }}" || step.With["fetch-depth"] != c.depth || step.With["persist-credentials"] != false {
					t.Errorf("%s: checkout with %v", name, step.With)
				}
			}
			if strings.Contains(step.Run, "curl ") && !strings.Contains(step.Run, "sha256sum -c") {
				t.Errorf("%s: a download without a check of its hash", name)
			}
		}
		if !checkout {
			t.Errorf("%s: no checkout", name)
		}
		for _, want := range c.commands {
			if !slices.Contains(runs, want) {
				t.Errorf("the job %s does not run %q", name, want)
			}
			if !strings.Contains(agents, "\n"+want+"\n") {
				t.Errorf("docs/agents-md-refs/workflows.md does not say to run %q", want)
			}
		}
		if name == "secrets" && !slices.Contains(runs, "rm -f .gitleaksignore") {
			t.Error("a .gitleaksignore would allow a finding without a reason")
		}
	}
}

// A candidate run may check a commit from before the configuration of a tool; any other run may not.
func TestAToolIsSkippedOnlyForACheckedCommitWithoutItsConfiguration(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ job, step, tool, config string }{
		{"lint-workflows", "zizmor", "zizmor", ".github/zizmor.yml"},
		{"secrets", "gitleaks", "gitleaks", ".gitleaks.toml"},
	} {
		var run string
		for _, step := range workflow(t, "ci.yml")[c.job].Steps {
			if step.Name == c.step {
				run = step.Run
				if step.Shell != "bash" || step.Env["REF"] != "${{ inputs.ref }}" {
					t.Errorf("%s: shell %q, REF %q", c.step, step.Shell, step.Env["REF"])
				}
			}
		}
		for name, v := range map[string]struct {
			ref    string
			config bool
			runs   bool
		}{
			"an older commit":                {ref: "abc", runs: false},
			"a commit with it":               {ref: "abc", config: true, runs: true},
			"the commit of the run":          {config: true, runs: true},
			"the commit of the run lacks it": {runs: true},
		} {
			dir, bin := t.TempDir(), t.TempDir()
			if v.config {
				write(t, dir, map[string]string{c.config: ""})
			}
			// Stands for the tool: it fails without its configuration, as the real one does.
			fake := "#!/bin/sh\necho ran\ntest -e " + c.config + "\n"
			if err := os.WriteFile(filepath.Join(bin, c.tool), []byte(fake), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-eo", "pipefail", "-c", run)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "REF="+v.ref, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			ran := strings.Contains(string(out), "ran\n")
			fails := v.runs && !v.config
			if ran != v.runs || (err != nil) != fails || !v.runs && !strings.Contains(string(out), "::notice::") {
				t.Errorf("%s, %s: ran %t, %v: %s", c.tool, name, ran, err, out)
			}
		}
	}
}

func TestOnlyActionsOfGravionLabsStayOnATag(t *testing.T) {
	t.Parallel()
	var config struct {
		Rules map[string]struct {
			Disable bool
			Ignore  []string
			Config  struct{ Policies map[string]string }
		}
	}
	if err := yaml.Unmarshal([]byte(file(t, ".github/zizmor.yml")), &config); err != nil {
		t.Fatal(err)
	}
	rule := config.Rules["unpinned-uses"]
	want := map[string]string{"GravionLabs/*": "ref-pin", "*": "hash-pin"}
	if !maps.Equal(rule.Config.Policies, want) || rule.Disable || len(rule.Ignore) != 0 {
		t.Errorf("unpinned-uses: %+v", rule)
	}
}

// Each allowed finding is one value of one file, with a reason.
func TestEveryAllowedSecretHasAReason(t *testing.T) {
	t.Parallel()
	parts := strings.Split(file(t, ".gitleaks.toml"), "\n[[allowlists]]\n")
	if strings.Contains(parts[0], "allowlist]") {
		t.Error("an allowlist of another form")
	}
	reason := regexp.MustCompile(`(?m)^description = "[^"]{20,}"$`)
	one := regexp.MustCompile(`(?m)^(paths|regexes) = \['''\^[^,\n]+'''\]$`)
	for _, entry := range parts[1:] {
		if !reason.MatchString(entry) || len(one.FindAllString(entry, -1)) != 2 ||
			!strings.Contains(entry, "\ncondition = \"AND\"\n") {
			t.Errorf("an entry lacks its reason, or allows more than one value of one file:\n%s", entry)
		}
	}
}
