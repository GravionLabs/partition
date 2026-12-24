package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type job struct {
	If    string
	Uses  string
	With  map[string]any
	Steps []struct {
		Name, Run, Shell string
		Env              map[string]string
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

func TestCIRunsTheSelectionOfTheBase(t *testing.T) {
	t.Parallel()
	verify := workflow(t, "ci.yml")["verify"]
	// The check partition waits for is always there.
	if verify.If != "" {
		t.Errorf("the job verify has a condition: %s", verify.If)
	}
	var gate, base string
	for _, step := range verify.Steps {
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
		"a selected run":      {with, "--changed " + with + " base's"},
		"a base without it":   {without, ""},
		"a new branch":        {strings.Repeat("0", 40), ""},
		"everything is asked": {"", ""},
	} {
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", gate)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "BASE="+c.base, "RUNNER_TEMP="+t.TempDir(), "PARTITION_GATE_SELECTOR=")
		out, err := cmd.Output()
		lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
		if got := strings.TrimSpace(lines[len(lines)-1]); err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
}
