package fake

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// The merge trains of the fake code host. A tree is the list of the heads that
// are merged into it; a base branch is at a commit with such a tree.
type trains struct {
	noCI     bool
	bases    map[string]string
	trees    map[string][]string
	branches map[string]string
	builds   [][]string
	// workflows says of each build whether it had the right to write workflow
	// files.
	workflows []bool
	// pushed are the branches that were put somewhere, checked those whose
	// checks were asked for, both in order and without repeats.
	pushed, checked []string
	// red are sets of heads whose tree fails; flaky fails the next runs,
	// running keeps every run open.
	red      [][]string
	flaky    int
	running  bool
	conflict []string
	// moveOnGreen moves the base once as the checks pass, extra puts
	// something of its own into the next merge.
	moveOnGreen string
	extra       bool
	runs        map[string]events.TrainChecks
	buildFails  error
	// failedJobs and jobsErr answer FailedJobs.
	failedJobs []string
	jobsErr    error
	// cancelAsked are the branches whose runs were to be canceled, canceled
	// those of which a run was; cancelFails lets each cancel fail.
	cancelAsked, canceled []string
	cancelFails           error
	// gates are the two steps of CI, one of which the train runs.
	gates gates
}

const trainBase = "main"

func (t *trains) commit(heads []string) string {
	if t.trees == nil {
		t.trees, t.bases, t.branches = map[string][]string{}, map[string]string{}, map[string]string{}
		t.runs = map[string]events.TrainChecks{}
	}
	c := fmt.Sprintf("%x", sha1.Sum([]byte(strings.Join(heads, " "))))
	t.trees[c] = slices.Clone(heads)
	return c
}

func (t *trains) base(repo string) string {
	if c, ok := t.bases[repo]; ok {
		return c
	}
	c := t.commit(nil)
	t.bases[repo] = c
	return c
}

// NoTrainCI makes every repository one without CI for trains.
func (h *CodeHost) NoTrainCI() { h.set(func(t *trains) { t.noCI = true }) }

// TrainRed fails the checks of every tree that has all of the heads.
func (h *CodeHost) TrainRed(heads ...string) {
	h.set(func(t *trains) { t.red = append(t.red, heads) })
}

// TrainFlaky fails the checks of the next runs.
func (h *CodeHost) TrainFlaky(runs int) { h.set(func(t *trains) { t.flaky = runs }) }

// TrainRunning keeps the checks of trains running, or lets them end.
func (h *CodeHost) TrainRunning(running bool) { h.set(func(t *trains) { t.running = running }) }

// TrainConflict lets the head conflict when a train is built.
func (h *CodeHost) TrainConflict(head string) {
	h.set(func(t *trains) { t.conflict = append(t.conflict, head) })
}

// FailBuilds lets every build fail with err, or none with nil.
func (h *CodeHost) FailBuilds(err error) { h.set(func(t *trains) { t.buildFails = err }) }

// FailCancels lets every cancel of runs fail with err, or none with nil.
func (h *CodeHost) FailCancels(err error) { h.set(func(t *trains) { t.cancelFails = err }) }

// MoveBaseAsChecksPass moves the base once, right when checks pass.
func (h *CodeHost) MoveBaseAsChecksPass(repo string) {
	h.set(func(t *trains) { t.moveOnGreen = repo })
}

// MergeOtherThanTested lets the next merge put something else on the base too.
func (h *CodeHost) MergeOtherThanTested() { h.set(func(t *trains) { t.extra = true }) }

// MoveBase moves the base of the repository as another hand does.
func (h *CodeHost) MoveBase(repo string) {
	h.set(func(t *trains) {
		t.bases[repo] = t.commit(append(slices.Clone(t.trees[t.base(repo)]), "another"))
	})
}

// Builds are the heads of the trains built so far.
func (h *CodeHost) Builds() [][]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.builds)
}

// WorkflowBuilds says of each train built so far whether it had the right to
// write workflow files.
func (h *CodeHost) WorkflowBuilds() []bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.workflows)
}

// TrainBranches names the branches of trains that are there.
func (h *CodeHost) TrainBranches() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Sorted(maps.Keys(h.train.branches))
}

func (h *CodeHost) set(change func(*trains)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.train.commit(nil)
	change(&h.train)
}

// mergeTrainBase puts a merged head on the base and returns its commit.
func (h *CodeHost) mergeTrainBase(repo, head string) {
	h.set(func(t *trains) {
		tree := append(slices.Clone(t.trees[t.base(repo)]), head)
		if t.extra {
			tree, t.extra = append(tree, "extra"), false
		}
		t.trees[MergeCommit(head)] = tree
		t.bases[repo] = MergeCommit(head)
	})
}

// BranchHead returns the commit of the base.
func (h *CodeHost) BranchHead(_ context.Context, repo, branch string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.train.commit(nil)
	if branch != trainBase {
		return "", fmt.Errorf("fake: no branch %s", branch)
	}
	return h.train.base(repo), nil
}

// TrainsPushed names the branches of trains that were ever pushed.
func (h *CodeHost) TrainsPushed() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.pushed)
}

// TrainsChecked names the branches of trains whose checks were asked for.
func (h *CodeHost) TrainsChecked() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.checked)
}

func appendNew(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// treeOf names the tree with the heads, in whatever order they came in.
func treeOf(heads []string) string {
	return strings.Join(slices.Sorted(slices.Values(heads)), " ")
}

// BuildTrain merges the heads onto the commit and puts the branch there, unless
// the tree is known.
func (h *CodeHost) BuildTrain(_ context.Context, _, branch, base string, heads, known []string, workflows bool) (events.TrainBuild, error) {
	var out events.TrainBuild
	var failed error
	h.set(func(t *trains) {
		if failed = t.buildFails; failed != nil {
			return
		}
		if workflows && h.noWorkflows != "" {
			failed = errors.New(h.noWorkflows)
			return
		}
		t.builds = append(t.builds, slices.Clone(heads))
		t.workflows = append(t.workflows, workflows)
		tree := slices.Clone(t.trees[base])
		for i, head := range heads {
			if slices.Contains(t.conflict, head) {
				out.Conflicts = append(out.Conflicts, i)
				continue
			}
			tree = append(tree, head)
		}
		if len(out.Conflicts) == len(heads) {
			return
		}
		out.Commit, out.Tree = t.commit(tree), treeOf(tree)
		if !slices.Contains(known, out.Tree) {
			t.branches[branch] = out.Commit
			t.pushed = appendNew(t.pushed, branch)
		}
	})
	return out, failed
}

// TrainChecks fails a tree as TrainRed and TrainFlaky say. The answer of a run
// stays the same.
func (h *CodeHost) TrainChecks(_ context.Context, repo, branch, commit string, attempt int) (events.TrainChecks, error) {
	var out events.TrainChecks
	url := TrainRunURL(repo, commit)
	h.set(func(t *trains) {
		t.checked = appendNew(t.checked, branch)
		if slices.Contains(t.canceled, branch) {
			out = events.TrainChecks{Done: true, Failed: []string{"verify"}, URL: url}
			return
		}
		if t.running {
			out.URL = url
			return
		}
		key := fmt.Sprintf("%s/%d", commit, attempt)
		if got, ok := t.runs[key]; ok {
			out = got
			return
		}
		red := slices.ContainsFunc(t.red, func(heads []string) bool {
			return !slices.ContainsFunc(heads, func(head string) bool { return !slices.Contains(t.trees[commit], head) })
		})
		if t.flaky > 0 {
			t.flaky--
			red = true
		}
		if repo := t.moveOnGreen; repo != "" && !red {
			t.bases[repo], t.moveOnGreen = t.commit(append(slices.Clone(t.trees[t.base(repo)]), "another")), ""
		}
		out = events.TrainChecks{Done: true, Green: !red, URL: url}
		if red {
			out.Failed = []string{"verify"}
		}
		t.runs[key] = out
	})
	return out, nil
}

// TrainRunURL is the address of the run of CI of a commit of a train.
func TrainRunURL(repo, commit string) string {
	return "https://github.com/" + repo + "/actions/runs/" + commit[:8]
}

// CommitTree names the tree of a commit.
func (h *CodeHost) CommitTree(_ context.Context, _, commit string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	tree, ok := h.train.trees[commit]
	if !ok {
		return "", fmt.Errorf("fake: no commit %s", commit)
	}
	return treeOf(tree), nil
}

// CancelTrainRuns cancels the runs of the branch while they run. Their checks
// have failed from then on, as a canceled run of GitHub.
func (h *CodeHost) CancelTrainRuns(_ context.Context, _, branch string) error {
	var failed error
	h.set(func(t *trains) {
		t.cancelAsked = append(t.cancelAsked, branch)
		if failed = t.cancelFails; failed != nil {
			return
		}
		if _, there := t.branches[branch]; there && t.running {
			t.canceled = append(t.canceled, branch)
		}
	})
	return failed
}

// CancelsAsked names the branches of trains whose runs were to be canceled, in
// order and with repeats.
func (h *CodeHost) CancelsAsked() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.cancelAsked)
}

// TrainsCanceled names the branches of trains of which a run was canceled.
func (h *CodeHost) TrainsCanceled() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.canceled)
}

// DeleteTrainBranch deletes the branch of a train.
func (h *CodeHost) DeleteTrainBranch(_ context.Context, _, branch string) error {
	h.set(func(t *trains) { delete(t.branches, branch) })
	return nil
}

// TrainCI reports true unless NoTrainCI was called.
func (h *CodeHost) TrainCI(context.Context, string, string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.train.noCI, nil
}

// ChecksUnseen sets the checks of a pull request without their event, as
// before it is delivered.
func (h *CodeHost) ChecksUnseen(repo string, number int, conclusion string) error {
	if _, err := h.get(repo, number); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)].checks = conclusion
	return nil
}
