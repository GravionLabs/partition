package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The steps of the job verify that say what a run tested; scripts/release-tested.sh reads them by these names.
const (
	intoMain  = "A pull request into main"
	wholeTree = "Everything was tested for main"
)

// verifyJob is the last job of a run of ci.yml as GitHub lists it; into and whole are the conclusions of the steps
// above, without the step when empty.
type verifyJob struct{ name, conclusion, into, whole string }

// pullRun is a run of ci.yml for the head of a pull request.
type pullRun struct {
	id                             int
	event, commit, status, started string
	job                            verifyJob
}

func (r pullRun) url() string {
	return fmt.Sprintf("https://github.com/owner/name/actions/runs/%d", r.id)
}

// releasedMerge is main after the merge of its release pull request: the answers of GitHub on it.
type releasedMerge struct {
	dir                string
	merge, head, other string
	pulls              []map[string]any
	headTree           string
	runs               []pullRun
	broken             string // the start of a path whose answer ends half way with an error
	garbage            bool   // answers that are not JSON
}

func newReleasedMerge(t *testing.T) *releasedMerge {
	t.Helper()
	m := &releasedMerge{dir: repo(t, map[string]string{"go.mod": "module example.com/partition\n"})}
	first := git(t, m.dir, "rev-parse", "HEAD")
	git(t, m.dir, "checkout", "--quiet", "-B", "main")
	git(t, m.dir, "commit", "--quiet", "--allow-empty", "-m", "the release before")
	git(t, m.dir, "checkout", "--quiet", "-B", "next", first)
	m.other = commit(t, m.dir, "a/a.go")
	m.head = commit(t, m.dir, "b/b.go")
	git(t, m.dir, "checkout", "--quiet", "main")
	git(t, m.dir, "merge", "--quiet", "--no-ff", "-m", "release", "next")
	m.merge = git(t, m.dir, "rev-parse", "HEAD")
	m.headTree = git(t, m.dir, "rev-parse", m.head+"^{tree}")
	m.pulls = []map[string]any{m.pull("main", m.merge, "2026-12-28T14:58:25Z")}
	m.runs = []pullRun{{7, "pull_request", m.head, "completed", "2026-12-28T14:42:45Z", verifyJob{"verify", "success", "success", "success"}}}
	return m
}

func (m *releasedMerge) pull(base, merge string, merged any) map[string]any {
	return map[string]any{"base": map[string]string{"ref": base}, "merged_at": merged, "merge_commit_sha": merge, "head": map[string]string{"sha": m.head}}
}

// github is a gh that gives these answers by the filter it is given.
func (m *releasedMerge) github(t *testing.T) string {
	t.Helper()
	answers := t.TempDir()
	put := func(name string, answer any) {
		data, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		write(t, answers, map[string]string{name: string(data)})
	}
	put("commits/"+m.merge+"/pulls?per_page=100", m.pulls)
	put("git/commits/"+m.head, map[string]any{"tree": map[string]string{"sha": m.headTree}})
	list := []map[string]any{}
	for _, r := range m.runs {
		list = append(list, map[string]any{"id": r.id, "event": r.event, "head_sha": r.commit, "status": r.status, "run_started_at": r.started, "html_url": r.url()})
		steps := []map[string]string{{"name": "Result of the parts", "conclusion": r.job.conclusion}}
		for name, conclusion := range map[string]string{intoMain: r.job.into, wholeTree: r.job.whole} {
			if conclusion != "" {
				steps = append(steps, map[string]string{"name": name, "conclusion": conclusion})
			}
		}
		jobs := []map[string]any{{"name": "select", "conclusion": "success", "steps": []any{}}}
		if r.job.name != "" {
			jobs = append(jobs, map[string]any{"name": r.job.name, "conclusion": r.job.conclusion, "steps": steps})
		}
		put(fmt.Sprintf("actions/runs/%d/jobs?per_page=100", r.id), map[string]any{"jobs": jobs})
	}
	put("actions/workflows/ci.yml/runs?head_sha="+m.head+"&event=pull_request&per_page=100", map[string]any{"workflow_runs": list})
	script := `[ "$1 $3" = "api --jq" ] || exit 1
path=${2#repos/owner/name/}
[ -f "` + answers + `/$path" ] || exit 1
`
	if m.garbage {
		script += "echo '<html>'; exit 0\n"
	}
	if m.broken != "" {
		script += "case $path in " + m.broken + "*) jq -r \"$4\" \"" + answers + "/$path\"; exit 1 ;; esac\n"
	}
	return script + `exec jq -r "$4" "` + answers + `/$path"`
}

// tested runs the step of ci.yml that asks for the tested tree at the commit and returns the run it names.
func (m *releasedMerge) tested(t *testing.T, commit string) string {
	t.Helper()
	git(t, m.dir, "checkout", "--quiet", "--detach", commit)
	steps := workflow(t, "ci.yml")["select"].Steps
	step := steps[slices.IndexFunc(steps, func(s struct {
		Name, Run, Shell, Uses string
		ID, If                 string
		With                   map[string]any
		Env                    map[string]string
	}) bool {
		return s.ID == "tested"
	})]
	if step.Shell != "bash" || step.Env["GH_TOKEN"] != "${{ github.token }}" {
		t.Errorf("the step tested: shell %q, %v", step.Shell, step.Env)
	}
	bin, outputs := t.TempDir(), filepath.Join(t.TempDir(), "outputs")
	write(t, bin, map[string]string{"gh": "#!/bin/sh\n" + m.github(t) + "\n", "scripts/release-tested.sh": file(t, "scripts/release-tested.sh")})
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", strings.ReplaceAll(step.Run, "scripts/", bin+"/scripts/"))
	cmd.Dir = m.dir
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "GITHUB_REPOSITORY=owner/name", "GITHUB_OUTPUT="+outputs)
	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	data, err := os.ReadFile(outputs)
	if err != nil {
		t.Fatal(err)
	}
	run, ok := strings.CutPrefix(strings.TrimSuffix(string(data), "\n"), "run=")
	if !ok || strings.Contains(run, "\n") {
		t.Fatalf("the outputs %q", data)
	}
	return run
}

func TestAReleaseOfATestedTreeStartsNoGate(t *testing.T) {
	t.Parallel()
	needJQ(t)
	other := verifyJob{"light", "success", "skipped", "skipped"}
	red := verifyJob{"verify", "failure", "success", "skipped"}
	for name, change := range map[string]func(*releasedMerge){
		"the run of the release pull request": func(*releasedMerge) {},
		"a newer run for another base": func(m *releasedMerge) {
			m.runs = append(m.runs, pullRun{8, "pull_request", m.head, "completed", "2026-12-28T14:50:00Z", other})
		},
		"an older red run": func(m *releasedMerge) {
			m.runs = append(m.runs, pullRun{6, "pull_request", m.head, "completed", "2026-12-28T14:00:00Z", red})
		},
		"another pull request with the commit": func(m *releasedMerge) {
			m.pulls = append(m.pulls, m.pull("release/next", m.other, "2026-12-28T12:00:00Z"))
		},
	} {
		m := newReleasedMerge(t)
		change(m)
		if run := m.tested(t, m.merge); run != m.runs[0].url() {
			t.Errorf("%s: tested by %q", name, run)
		}
	}
}

// One case for each condition: without it the whole gate runs.
func TestAReleaseWithoutTheProofRunsTheGate(t *testing.T) {
	t.Parallel()
	needJQ(t)
	job := func(j verifyJob) func(*releasedMerge) {
		return func(m *releasedMerge) { m.runs[0].job = j }
	}
	newer := func(status string, j verifyJob) func(*releasedMerge) {
		return func(m *releasedMerge) {
			m.runs = append(m.runs, pullRun{8, "pull_request", m.head, status, "2026-12-28T14:50:00Z", j})
		}
	}
	broken := func(path string) func(*releasedMerge) { return func(m *releasedMerge) { m.broken = path } }
	for name, change := range map[string]func(*releasedMerge){
		"a push without a pull request":       func(m *releasedMerge) { m.pulls = nil },
		"a pull request into another base":    func(m *releasedMerge) { m.pulls[0] = m.pull("release/next", m.merge, "2026-12-28T14:58:25Z") },
		"a pull request that is not merged":   func(m *releasedMerge) { m.pulls[0] = m.pull("main", m.merge, nil) },
		"a commit inside the pull request":    func(m *releasedMerge) { m.pulls[0] = m.pull("main", m.other, "2026-12-28T14:58:25Z") },
		"two merges":                          func(m *releasedMerge) { m.pulls = append(m.pulls, m.pulls[0]) },
		"another tree than that of the head":  func(m *releasedMerge) { m.headTree = strings.Repeat("9", 40) },
		"a head without a tree":               func(m *releasedMerge) { m.headTree = "" },
		"no run":                              func(m *releasedMerge) { m.runs = nil },
		"a run of a push, such as of a train": func(m *releasedMerge) { m.runs[0].event = "push" },
		"a run of another head":               func(m *releasedMerge) { m.runs[0].commit = m.other },
		"a run that goes on":                  func(m *releasedMerge) { m.runs[0].status = "in_progress" },
		"a red run":                           job(verifyJob{"verify", "failure", "success", "skipped"}),
		"a canceled verify":                   job(verifyJob{"verify", "cancelled", "success", "success"}),
		"a run without verify":                job(verifyJob{}),
		"a light check":                       job(verifyJob{"light", "success", "skipped", "skipped"}),
		"a light check into main":             job(verifyJob{"light", "success", "success", "success"}),
		"a run for another base":              job(verifyJob{"verify", "success", "skipped", "skipped"}),
		"a selection, or a tree not the head": job(verifyJob{"verify", "success", "success", "skipped"}),
		"a run from before these steps":       job(verifyJob{"verify", "success", "", ""}),
		"a newer red run":                     newer("completed", verifyJob{"verify", "failure", "success", "skipped"}),
		"a newer run that goes on":            newer("queued", verifyJob{}),
		"the pull requests cannot be read":    broken("commits/"),
		"the head cannot be read":             broken("git/commits/"),
		"the runs cannot be read":             broken("actions/workflows/"),
		"the jobs cannot be read":             broken("actions/runs/"),
		"answers that are not known":          func(m *releasedMerge) { m.garbage = true },
	} {
		m := newReleasedMerge(t)
		change(m)
		if run := m.tested(t, m.merge); run != "" {
			t.Errorf("%s: tested by %q", name, run)
		}
	}
	// main has something the head lacks: no pull request brought this commit.
	m := newReleasedMerge(t)
	if run := m.tested(t, commit(t, m.dir, "c/c.go")); run != "" {
		t.Errorf("a push after the merge: tested by %q", run)
	}
}

// The release gate asks for a push to main only, never for a candidate.
func TestOnlyTheGateOfAReleaseAsksForATestedTree(t *testing.T) {
	t.Parallel()
	jobs := workflow(t, "ci.yml")
	want := "${{ inputs.full && inputs.ref == '' && github.event_name == 'push' && github.ref == 'refs/heads/main' }}"
	if got := jobs["select"].Env["RELEASED"]; got != want {
		t.Errorf("RELEASED is %q", got)
	}
	if got := jobs["select"].Outputs["tested"]; got != "${{ steps.tested.outputs.run }}" {
		t.Errorf("the output tested is %q", got)
	}
	j := jobs["vulnerabilities"]
	if j.Needs != "select" || j.If != "needs.select.outputs.tested != ''" || j.Steps[len(j.Steps)-1].Run != "scripts/verify.sh --vulnerabilities" {
		t.Errorf("vulnerabilities: %+v", j)
	}
}

// Without a part, verify is green only when govulncheck is, and it names the run.
func TestVerifyOfATestedRelease(t *testing.T) {
	t.Parallel()
	step := workflow(t, "ci.yml")["verify"].Steps[1]
	if step.Env["TESTED"] != "${{ needs.select.outputs.tested }}" || step.Env["VULNERABILITIES"] != "${{ needs.vulnerabilities.result }}" {
		t.Errorf("verify: %v", step.Env)
	}
	const run = "https://github.com/owner/name/actions/runs/7"
	for _, c := range []struct {
		selection, gate, tested, vulnerabilities string
		green                                    bool
	}{
		{"success", "skipped", run, "success", true},
		{"success", "skipped", run, "failure", false},
		{"success", "skipped", run, "skipped", false},
		{"success", "skipped", run, "cancelled", false},
		{"success", "skipped", "", "success", false},
		{"failure", "skipped", run, "success", false},
		{"success", "failure", run, "success", false},
		{"success", "success", "", "skipped", true},
	} {
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", step.Run)
		cmd.Env = append(os.Environ(), "SELECT="+c.selection, "GATE="+c.gate, "TRAIN=", "RUN=", "TESTED="+c.tested, "VULNERABILITIES="+c.vulnerabilities)
		out, err := cmd.CombinedOutput()
		if (err == nil) != c.green || c.green && c.tested != "" && !strings.Contains(string(out), run) {
			t.Errorf("%+v: %v: %s", c, err, out)
		}
	}
}

// The steps of verify say that a run tested everything only for a pull request into main without a selection, whose
// tested merge has the tree of the head.
func TestVerifySaysWhatARunTested(t *testing.T) {
	t.Parallel()
	steps := workflow(t, "ci.yml")["verify"].Steps
	if len(steps) != 4 {
		t.Fatalf("verify has %d steps", len(steps))
	}
	into, compare, whole := steps[0], steps[2], steps[3]
	const pull = "github.event_name == 'pull_request' && github.base_ref == 'main'"
	if into.Name != intoMain || into.If != pull {
		t.Errorf("%q runs if %q", into.Name, into.If)
	}
	if want := pull + " && needs.select.outputs.step == 'gate' && needs.select.outputs.plan == ''"; compare.ID != "tree" || compare.If != want {
		t.Errorf("%q runs if %q", compare.Name, compare.If)
	}
	if whole.Name != wholeTree || whole.If != "steps.tree.outputs.same == 'true'" {
		t.Errorf("%q runs if %q", whole.Name, whole.If)
	}
	for _, name := range []string{intoMain, wholeTree} {
		if !strings.Contains(file(t, "scripts/release-tested.sh"), "='"+name+"'\n") {
			t.Errorf("release-tested.sh does not read the step %q", name)
		}
	}

	one, two := strings.Repeat("1", 40), strings.Repeat("2", 40)
	for name, c := range map[string]struct{ tested, head, want string }{
		"the same tree":               {one, one, "same=true\n"},
		"main has more than the head": {one, two, ""},
		"no answer":                   {"", "", ""},
		"an answer that is no tree":   {"null", "null", ""},
	} {
		bin, outputs := t.TempDir(), filepath.Join(t.TempDir(), "outputs")
		gh := "#!/bin/sh\ncase \"$2\" in\nrepos/owner/name/git/commits/merge) echo '" + c.tested + "' ;;\nrepos/owner/name/git/commits/head) echo '" + c.head + "' ;;\n*) exit 1 ;;\nesac\n"
		write(t, bin, map[string]string{"gh": gh})
		if err := os.WriteFile(outputs, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", compare.Run)
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "GITHUB_REPOSITORY=owner/name",
			"GITHUB_SHA=merge", "HEAD=head", "GITHUB_OUTPUT="+outputs)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", name, err, out)
		}
		if got, err := os.ReadFile(outputs); err != nil || string(got) != c.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
