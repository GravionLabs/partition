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
		Matrix   struct{ Part []string }
	}
	Uses  string
	With  map[string]any
	Steps []struct {
		Name, Run, Shell, Uses string
		With                   map[string]any
		Env                    map[string]string
	}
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
	parts := workflow(t, "ci.yml")["gate"]
	if parts.If != "" {
		t.Errorf("the job gate has a condition: %s", parts.If)
	}
	var gate, base string
	for _, step := range parts.Steps {
		if step.Name == "Gate" {
			gate, base = step.Run, step.Env["BASE"]
			if step.Shell != "bash" {
				t.Error("without shell bash a failed git archive is not seen")
			}
		}
	}
	for _, want := range []string{"!inputs.full", "github.base_ref == 'release/next' && github.event.pull_request.base.sha",
		"github.ref == 'refs/heads/release/next' && github.event.before"} {
		if !strings.Contains(base, want) {
			t.Errorf("BASE lacks %q: %s", want, base)
		}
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
			"scripts/verify.sh":          "#!/bin/sh\necho \"$* $(cat \"${PARTITION_GATE_SELECTOR:-none}/select/main.go\" 2>/dev/null)\"\n",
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

	for name, c := range map[string]struct{ base, want string }{
		"a selected run":      {with, "--part flow --changed " + with + " base's"},
		"a base without it":   {without, "--part flow"},
		"a new branch":        {strings.Repeat("0", 40), "--part flow"},
		"everything is asked": {"", "--part flow"},
	} {
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", gate)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "BASE="+c.base, "RUNNER_TEMP="+t.TempDir(), "PARTITION_GATE_SELECTOR=",
			"PART=flow", "REF=")
		out, err := cmd.Output()
		lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
		if got := strings.TrimSpace(lines[len(lines)-1]); err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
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
