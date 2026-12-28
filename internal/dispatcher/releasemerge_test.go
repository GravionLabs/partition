package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// prepared is a release without a candidate workflow and a test whose pull
// request is open and waits for its checks.
func prepared(t *testing.T, releaseWorkflow string) (*releaseEnv, string, int) {
	t.Helper()
	return preparedWith(t, flow.ReleaseSettings{ReleaseWorkflow: releaseWorkflow})
}

// preparedWith is prepared with the release section given.
func preparedWith(t *testing.T, section flow.ReleaseSettings) (*releaseEnv, string, int) {
	t.Helper()
	e := newSectionEnv(t, section)
	e.start()
	e.react()
	item, st := e.release()
	branch := "partition/release-" + strconv.Itoa(item.Ref.Number) + "-1"
	pr := e.host.ReleasePullOf(repo, branch)
	if item.Step != flow.StepPreparing || pr == nil || pr.Head != commitA || st.Pull != pr.Number || !e.host.HasBranch(repo, branch) {
		t.Fatalf("%s %+v, pull %+v", item.Step, st, pr)
	}
	return e, branch, pr.Number
}

// newSectionEnv is a release environment with the release section given and a
// green commit to release.
func newSectionEnv(t *testing.T, section flow.ReleaseSettings) *releaseEnv {
	t.Helper()
	opts := releaseOptions()
	policy := opts.ReleasePolicy
	opts.ReleasePolicy = func(r string) (flow.Policy, error) {
		p, err := policy(r)
		if err == nil {
			settings := section
			p.Release = &settings
		}
		return p, err
	}
	e := &releaseEnv{reactEnv: newReactEnv(t, opts), opts: opts}
	e.restart()
	e.configure(repo)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 7})
	return e
}

// green completes the checks and lets the release read them.
func (e *releaseEnv) green(pull int) (store.Item, flow.ReleaseState) {
	e.t.Helper()
	e.host.SetReleaseChecks(repo, pull, "success")
	return e.later(flow.ReleasePullWait)
}

func (e *releaseEnv) approve(candidate string) {
	e.t.Helper()
	if _, err := ApproveRelease(e.ctx, e.store, "owner", repo, candidate); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func (e *releaseEnv) goOn() (store.Item, flow.ReleaseState) {
	e.t.Helper()
	if _, err := ContinueRelease(e.ctx, e.store, repo); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	return e.release()
}

func (e *releaseEnv) noMerge() {
	e.t.Helper()
	if merges := e.host.Merges(); len(merges) != 0 {
		e.t.Fatalf("merged: %+v", merges)
	}
}

func TestAnApprovedReleaseIsMergedWithTheCommitOfTheCandidate(t *testing.T) {
	t.Parallel()
	e, branch, pull := prepared(t, "")
	if _, err := ApproveRelease(e.ctx, e.store, "owner", repo, commitA); err == nil {
		t.Error("approved before the checks")
	}
	item, st := e.green(pull)
	if item.Step != flow.StepApproval || !strings.Contains(st.Waiting, "release approve owner "+repo+" "+commitA) ||
		!strings.Contains(st.Waiting, "#7") || !strings.Contains(st.Waiting, "Nothing was tried") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	// Without an approval nothing reaches the default branch, restarts or not.
	for range 3 {
		e.restart()
		e.later(flow.ReleasePullWait)
	}
	e.noMerge()
	if _, err := ApproveRelease(e.ctx, e.store, "other", repo, commitA); err == nil {
		t.Error("approved by another user")
	}
	if _, err := ApproveRelease(e.ctx, e.store, "owner", repo, commitB); err == nil {
		t.Error("approved another candidate")
	}
	e.approve(commitA)
	item, st = e.release()
	merges := e.host.Merges()
	if item.Step != flow.StepReleased || len(merges) != 1 || merges[0].Pull != pull || merges[0].Head != commitA ||
		merges[0].Method != "merge" || st.ApprovedBy != "owner" {
		t.Fatalf("%s %+v, merges %+v", item.Step, st, merges)
	}
	if e.host.HasBranch(repo, branch) {
		t.Error("the branch is still there")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'commit' = $2`, flow.EventReleaseMerged, commitA); n != 1 {
		t.Errorf("%d records of the merge", n)
	}
}

// conventionalTitle is "type(scope): description" with a type of Conventional
// Commits.
var conventionalTitle = regexp.MustCompile(`^(build|chore|ci|docs|feat|fix|perf|refactor|revert|style|test)\([a-z0-9-]+\): \S.*$`)

func TestTheTitleOfAReleasePullRequestIsAConventionalCommit(t *testing.T) {
	t.Parallel()
	commit := strings.Repeat("0123456789", 4)
	for name, tc := range map[string]struct {
		state flow.ReleaseState
		want  string
	}{
		"version": {
			flow.ReleaseState{Commit: commit, Candidate: &flow.Candidate{Commit: commit, Version: "0.3.0-rc017"}},
			"chore(release): candidate 0.3.0-rc017",
		},
		"no version": {
			flow.ReleaseState{Commit: commit, Candidate: &flow.Candidate{Commit: commit}},
			"chore(release): candidate 01234567",
		},
		"no candidate": {flow.ReleaseState{Commit: commit}, "chore(release): candidate 01234567"},
	} {
		title, _ := releaseText(store.ItemRef{Repo: repo, Number: 1}, tc.state)
		if title != tc.want || !conventionalTitle.MatchString(title) {
			t.Errorf("%s: %q, want %q", name, title, tc.want)
		}
	}
}

func TestAReleaseWithAPullRequestOfTheOldTitleGoesOn(t *testing.T) {
	t.Parallel()
	e := newSectionEnv(t, flow.ReleaseSettings{})
	ref, _ := e.start()
	branch := "partition/release-" + strconv.Itoa(ref.Number) + "-1"
	old := "release: candidate " + commitA
	opened, err := e.host.OpenRelease(e.ctx, repo, branch, commitA, old, "")
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	item, st := e.release()
	if item.Step != flow.StepPreparing || st.Pull != opened.Pull {
		t.Fatalf("%s %+v, want pull request %d", item.Step, st, opened.Pull)
	}
	e.green(opened.Pull)
	e.approve(commitA)
	item, _ = e.release()
	merges := e.host.Merges()
	if item.Step != flow.StepReleased || len(merges) != 1 || merges[0].Pull != opened.Pull {
		t.Fatalf("%s, merges %+v", item.Step, merges)
	}
	if pr := e.host.ReleasePullOf(repo, branch); pr.Title != old {
		t.Errorf("title %q", pr.Title)
	}
}

func TestAMergeRequestWithoutAnApprovalInTheLogMergesNothing(t *testing.T) {
	t.Parallel()
	e, _, pull := prepared(t, "")
	item, st := e.green(pull)
	// A state that claims an approval the log does not have.
	st.Approved = commitA
	state, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	item.Step, item.State = flow.StepMerging, state
	payload, err := json.Marshal(runRequest{Request: 1, Pull: pull, Commit: commitA})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		if err := e.store.PutItem(ctx, tx, item); err != nil {
			return err
		}
		return e.reactor.appendTx(ctx, tx, item.Ref, EventReleaseMergeRequested, "release-merge/forged", payload)
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.noMerge()
}

func TestChangesOfTheDefaultBranchLapseTheApprovalAndAContinueTakesANewerCommit(t *testing.T) {
	t.Parallel()
	e, branch, pull := prepared(t, "")
	e.green(pull)
	// They arrive between the approval and the merge.
	e.host.SetDefaultBranch(true, false, false)
	e.approve(commitA)
	item, st := e.release()
	if item.Step != flow.StepAsking || st.Asks != flow.AsksMain || st.Approved != "" {
		t.Fatalf("%s %+v", item.Step, st)
	}
	e.noMerge()
	e.host.SetDefaultBranch(false, false, false)
	if item, _ = e.later(flow.ReleasePullWait); item.Step != flow.StepAsking {
		t.Fatalf("went on without a continue: %s", item.Step)
	}
	item, st = e.goOn()
	old := e.host.ReleasePullOf(repo, branch)
	if item.Step != flow.StepChoosing || !old.Closed || !strings.Contains(old.Reason, "changes") || e.host.HasBranch(repo, branch) {
		t.Fatalf("%s %+v, old pull %+v", item.Step, st, old)
	}
	e.host.SetReleaseCommits(repo,
		flow.ReleaseCommit{Commit: commitB, Checks: "success", Item: 8},
		flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 7})
	e.later(flow.ReleaseBaseWait)
	item, st = e.release()
	next := "partition/release-" + strconv.Itoa(item.Ref.Number) + "-2"
	if item.Step != flow.StepPreparing || st.Commit != commitB || st.Branch != next || !e.host.HasBranch(repo, next) {
		t.Fatalf("%s %+v", item.Step, st)
	}
	// The new candidate needs an approval of its own.
	item, _ = e.green(st.Pull)
	if item.Step != flow.StepApproval {
		t.Fatalf("%s", item.Step)
	}
	e.noMerge()
}

func TestARefusedMergeKeepsTheApprovalUntilAContinue(t *testing.T) {
	t.Parallel()
	e, _, pull := prepared(t, "release.yml")
	e.green(pull)
	e.host.FailMerges(errors.New("HTTP 405: repository rule violations"), false)
	e.approve(commitA)
	e.later(flow.ReleasePullWait)
	item, st := e.release()
	if item.Step != flow.StepAsking || st.Asks != flow.AsksRefused || st.Approved != commitA ||
		!strings.Contains(st.Waiting, "rule violations") || len(e.host.Merges()) != 1 {
		t.Fatalf("%s %+v, %d merges", item.Step, st, len(e.host.Merges()))
	}
	e.host.FailMerges(nil, false)
	e.restart()
	if item, _ = e.goOn(); item.Step != flow.StepReleasing || len(e.host.Merges()) != 2 {
		t.Fatalf("%s, %d merges", item.Step, len(e.host.Merges()))
	}
	// A merge is not taken back: while the run is followed there is no stop.
	if _, err := StopRelease(e.ctx, e.store, repo); err == nil {
		t.Error("stopped while the release run is followed")
	}
}

func TestAPauseHoldsTheMergeOfARelease(t *testing.T) {
	t.Parallel()
	e, _, pull := prepared(t, "")
	e.green(pull)
	if _, _, err := e.store.Pause(e.ctx, repo, "test", "owner"); err != nil {
		t.Fatal(err)
	}
	e.approve(commitA)
	e.react()
	e.noMerge()
	if _, _, err := e.store.Unpause(e.ctx, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if item, _ := e.release(); item.Step != flow.StepReleased || len(e.host.Merges()) != 1 {
		t.Errorf("%s, %d merges", item.Step, len(e.host.Merges()))
	}
}

func TestAReleaseThatChangesWorkflowFilesIsMergedByAPerson(t *testing.T) {
	t.Parallel()
	e, _, pull := prepared(t, "")
	e.host.SetDefaultBranch(false, false, true)
	item, st := e.green(pull)
	if item.Step != flow.StepAsking || st.Asks != flow.AsksPerson || !strings.Contains(st.Waiting, st.PullURL) {
		t.Fatalf("%s %+v", item.Step, st)
	}
	if _, err := ApproveRelease(e.ctx, e.store, "owner", repo, commitA); err == nil {
		t.Error("approved a release that a person merges")
	}
	e.host.MergeByHand(repo, pull)
	if item, _ = e.later(flow.ReleasePullWait); item.Step != flow.StepReleased {
		t.Fatalf("%s", item.Step)
	}
	e.noMerge()
}

func TestARefusedBranchNamesTheCommandAndThePullRequestFollows(t *testing.T) {
	t.Parallel()
	opts := releaseOptions()
	e := &releaseEnv{reactEnv: newReactEnv(t, opts), opts: opts}
	e.restart()
	e.configure(repo)
	e.host.RefuseBranch("HTTP 403: workflows")
	policy := opts.ReleasePolicy
	e.opts.ReleasePolicy = func(r string) (flow.Policy, error) {
		p, err := policy(r)
		if err == nil {
			p.Release = &flow.ReleaseSettings{}
		}
		return p, err
	}
	e.restart()
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 7})
	e.start()
	e.react()
	item, st := e.release()
	if item.Step != flow.StepAsking || st.Asks != flow.AsksBranch ||
		!strings.Contains(st.Waiting, "git push origin "+commitA+":refs/heads/"+st.Branch) {
		t.Fatalf("%s %+v", item.Step, st)
	}
	e.host.CreateBranch(repo, st.Branch, commitA)
	e.later(flow.ReleasePullWait)
	if item, st = e.release(); item.Step != flow.StepPreparing || e.host.ReleasePullOf(repo, st.Branch) == nil {
		t.Errorf("%s %+v", item.Step, st)
	}
}

func TestAPersonWhoClosesThePullRequestStopsTheReleaseAndAStopClosesIt(t *testing.T) {
	t.Parallel()
	e, branch, pull := prepared(t, "")
	e.green(pull)
	e.host.CloseByHand(repo, pull)
	if item, _ := e.later(flow.ReleasePullWait); item.Step != flow.StepStopped || e.host.HasBranch(repo, branch) {
		t.Fatalf("%s", item.Step)
	}

	e, branch, _ = prepared(t, "")
	// The close that fails is tried again.
	e.host.FailCloses(errors.New("HTTP 502"))
	e.stop()
	if item, _ := e.release(); item.Step != flow.StepStopped || !e.host.HasBranch(repo, branch) {
		t.Fatalf("%s", item.Step)
	}
	e.host.FailCloses(nil)
	e.clock.Advance(2 * time.Hour)
	e.react()
	if pr := e.host.ReleasePullOf(repo, branch); !pr.Closed || e.host.HasBranch(repo, branch) {
		t.Errorf("after the retry: %+v", pr)
	}
	e.noMerge()
}

// The dispatcher may be down between the two commands: it then decides the
// approval first and finds the release merging when it comes to the stop.
func TestAStopBeforeTheMergeCallWinsOverTheApproval(t *testing.T) {
	t.Parallel()
	for _, paused := range []bool{false, true} {
		e, branch, pull := prepared(t, "")
		e.green(pull)
		if paused {
			if _, _, err := e.store.Pause(e.ctx, repo, "test", "owner"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := ApproveRelease(e.ctx, e.store, "owner", repo, commitA); err != nil {
			t.Fatal(err)
		}
		e.stop()
		if paused {
			// Nothing of a release is merged or decided by a merge request
			// during a pause; it ends once that is over.
			e.noMerge()
			if _, _, err := e.store.Unpause(e.ctx, repo, "owner"); err != nil {
				t.Fatal(err)
			}
			e.react()
		}
		e.noMerge()
		item, st := e.release()
		if item.Step != flow.StepStopped || st.Reason != "a person stopped it" {
			t.Fatalf("paused %t: %s %+v", paused, item.Step, st)
		}
		if pr := e.host.ReleasePullOf(repo, branch); !pr.Closed || e.host.HasBranch(repo, branch) {
			t.Errorf("paused %t: %+v", paused, pr)
		}
	}
}

// A stop that was decided without ending the release does not use up the next
// one.
func TestAStopCanBeSaidAgain(t *testing.T) {
	t.Parallel()
	e, _, _ := prepared(t, "")
	item, _ := e.release()
	for range 2 {
		if _, err := StopRelease(e.ctx, e.store, repo); err != nil {
			t.Fatal(err)
		}
		// As if the flow had decided the stop and left the release open.
		position := e.count(`SELECT max(position) FROM events`)
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.MarkProcessed(ctx, tx, item.Ref, int64(position))
		}); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventReleaseStop); n != 2 {
		t.Errorf("%d stops in the log", n)
	}
}
