package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// trainRun is a run of ci.yml as GitHub lists it.
type trainRun struct {
	Event      string         `json:"event"`
	Branch     string         `json:"head_branch"`
	Commit     string         `json:"head_sha"`
	Conclusion string         `json:"conclusion"`
	URL        string         `json:"html_url"`
	Head       map[string]any `json:"head_commit"`
}

const trainURL = "https://github.com/owner/name/actions/runs/7"

// mergedTrain is release/next after a train of three pull requests: its commits, and those of the branch of the
// train, which are in another clone, as the branch is deleted.
type mergedTrain struct {
	dir, there         string
	base               string
	merges, trainSteps []string
}

func newMergedTrain(t *testing.T) mergedTrain {
	t.Helper()
	m := mergedTrain{dir: repo(t, map[string]string{"go.mod": "module example.com/partition\n"}), there: t.TempDir()}
	m.base = git(t, m.dir, "rev-parse", "HEAD")
	git(t, m.there, "clone", "--quiet", m.dir, ".")
	for _, name := range []string{"a", "b", "c"} {
		// The host merges the head into the branch of the train, and squashes it into the base later.
		git(t, m.there, "checkout", "--quiet", "-b", name, m.base)
		commit(t, m.there, name+"/"+name+".go")
		git(t, m.there, "checkout", "--quiet", "-B", "train", at(m.trainSteps, m.base))
		git(t, m.there, "merge", "--quiet", "--no-ff", "-m", "Merge "+name, name)
		m.trainSteps = append(m.trainSteps, git(t, m.there, "rev-parse", "HEAD"))
		m.merges = append(m.merges, commit(t, m.dir, name+"/"+name+".go"))
	}
	return m
}

func at(commits []string, base string) string {
	if len(commits) == 0 {
		return base
	}
	return commits[len(commits)-1]
}

func (m mergedTrain) tree(t *testing.T, commit string) string {
	t.Helper()
	return git(t, m.there, "rev-parse", commit+"^{tree}")
}

// run is the green run of the train.
func (m mergedTrain) run(t *testing.T) trainRun {
	t.Helper()
	tested := m.trainSteps[2]
	return trainRun{"push", "partition/train/release/next/7", tested, "success", trainURL, map[string]any{"tree_id": m.tree(t, tested)}}
}

// github is a gh that answers with these runs and with the commits of the train, by the filter it is given.
func (m mergedTrain) github(t *testing.T, commits bool, runs ...trainRun) string {
	t.Helper()
	answers := t.TempDir()
	put := func(name string, answer any) {
		data, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(answers, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("runs", map[string]any{"workflow_runs": runs})
	for i, c := range m.trainSteps {
		if commits {
			put(c, map[string]any{"tree": map[string]string{"sha": m.tree(t, c)},
				"parents": []map[string]string{{"sha": at(m.trainSteps[:i], m.base)}, {"sha": strings.Repeat("9", 40)}}})
		}
	}
	return fmt.Sprintf(`[ "$1 $3" = "api --jq" ] || exit 1
case "$2" in
"repos/owner/name/actions/workflows/ci.yml/runs?event=push&per_page=100") exec jq -r "$4" %[1]s/runs ;;
repos/owner/name/git/commits/*) exec jq -r "$4" "%[1]s/${2##*/}" ;;
esac
exit 1`, answers)
}

// spared runs the step of ci.yml that asks for the train of a push at the commit and returns its outputs.
func (m mergedTrain) spared(t *testing.T, commit, gh string) (state, run string) {
	t.Helper()
	git(t, m.dir, "checkout", "--quiet", "--detach", commit)
	var script string
	for _, step := range workflow(t, "ci.yml")["select"].Steps {
		if step.ID == "train" {
			script = step.Run
			if step.Shell != "bash" || step.Env["GH_TOKEN"] != "${{ github.token }}" {
				t.Errorf("the step train: shell %q, %v", step.Shell, step.Env)
			}
		}
	}
	bin, outputs := t.TempDir(), filepath.Join(t.TempDir(), "outputs")
	write(t, bin, map[string]string{"gh": "#!/bin/sh\n" + gh + "\n", "scripts/train-tested.sh": file(t, "scripts/train-tested.sh")})
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", strings.ReplaceAll(script, "scripts/", bin+"/scripts/"))
	cmd.Dir = m.dir
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_REPOSITORY=owner/name", "GITHUB_OUTPUT="+outputs)
	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	data, err := os.ReadFile(outputs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Sscanf(strings.ReplaceAll(string(data), "=\n", "=-\n"), "state=%s\nrun=%s\n", &state, &run); err != nil {
		t.Fatalf("%v: the outputs %q", err, data)
	}
	return strings.Trim(state, "-"), strings.Trim(run, "-")
}

func needJQ(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is not installed")
	}
}

// Of a green train of three no push starts the gate, also after the branch of the train is deleted: the clone of
// the push does not have its commits.
func TestTheMergesOfAGreenTrainStartNoGate(t *testing.T) {
	t.Parallel()
	needJQ(t)
	m := newMergedTrain(t)
	gh := m.github(t, true, m.run(t))
	for i, want := range []string{"step", "step", "tested"} {
		if state, run := m.spared(t, m.merges[i], gh); state != want || run != trainURL {
			t.Errorf("merge %d: %q by %q, want %s", i+1, state, run, want)
		}
	}
	if _, err := output(m.dir, "git", "cat-file", "-e", m.trainSteps[2]); err == nil {
		t.Error("the clone of the push has the commit of the train")
	}
}

// CI spares a step by its tree, whoever merged it. partition finds such a commit by the check with this name
// (stepCheck in internal/github), which passes for no other commit.
func TestCISaysOnACommitThatItIsAStep(t *testing.T) {
	t.Parallel()
	j, ok := workflow(t, "ci.yml")["train-step"]
	if !ok || j.Needs != "select" || j.If != "needs.select.outputs.train == 'step'" || len(j.Steps) != 1 {
		t.Fatalf("the job train-step: %t, needs %v, if %q, %d steps", ok, j.Needs, j.If, len(j.Steps))
	}
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", j.Steps[0].Run)
	cmd.Env = append(os.Environ(), "RUN="+trainURL)
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), trainURL) {
		t.Errorf("%v: %s", err, out)
	}
}

func TestAPushWithoutTheProofOfATrainRunsTheGate(t *testing.T) {
	t.Parallel()
	needJQ(t)
	m := newMergedTrain(t)
	other := commit(t, m.dir, "d/d.go")
	with := func(change func(*trainRun)) string {
		r := m.run(t)
		change(&r)
		return m.github(t, true, r)
	}
	green := m.github(t, true, m.run(t))
	for name, c := range map[string]struct{ commit, gh string }{
		"a push of no train":            {m.merges[2], m.github(t, true)},
		"a tree no train had":           {other, green},
		"the base of the train":         {m.base, green},
		"a red train":                   {m.merges[2], with(func(r *trainRun) { r.Conclusion = "failure" })},
		"a train that still runs":       {m.merges[2], with(func(r *trainRun) { r.Conclusion = "" })},
		"a step of a red train":         {m.merges[0], with(func(r *trainRun) { r.Conclusion = "failure" })},
		"a run of another branch":       {m.merges[2], with(func(r *trainRun) { r.Branch = "agent/partition/train/1" })},
		"a run of a pull request":       {m.merges[2], with(func(r *trainRun) { r.Event = "pull_request" })},
		"a run without a tree":          {m.merges[2], with(func(r *trainRun) { r.Head = nil })},
		"the runs cannot be read":       {m.merges[2], "exit 1"},
		"half of the runs is read":      {m.merges[2], "echo " + m.trainSteps[2] + " " + m.tree(t, m.trainSteps[2]) + " x; exit 1"},
		"an answer that is no JSON":     {m.merges[2], "echo '<html>' | jq -r \"$4\""},
		"the commits cannot be read":    {m.merges[0], m.github(t, false, m.run(t))},
		"an answer that is not a train": {m.merges[0], "echo no train"},
	} {
		if state, run := m.spared(t, c.commit, c.gh); state != "" || run != "" {
			t.Errorf("%s: spared as %q by %q", name, state, run)
		}
	}
}

// A commit that has the tree of a step again after the train is over is none of its steps.
func TestALaterPushWithTheTreeOfAStepRunsTheGate(t *testing.T) {
	t.Parallel()
	needJQ(t)
	m := newMergedTrain(t)
	git(t, m.dir, "revert", "--no-edit", m.merges[2])
	if state, _ := m.spared(t, git(t, m.dir, "rev-parse", "HEAD"), m.github(t, true, m.run(t))); state != "" {
		t.Errorf("spared as %q", state)
	}
}
