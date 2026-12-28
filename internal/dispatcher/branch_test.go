package dispatcher

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
)

// deleting is a reaction loop that deletes the branches of merged pull
// requests.
func deleting(t *testing.T) *reactEnv {
	t.Helper()
	return newReactEnv(t, ReactorOptions{
		DeleteBranches: func(r string) bool { return r == repo },
		CloseIssues:    func(r string) bool { return r == repo },
	})
}

func (e *reactEnv) deletions(kind string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kind' = 'delete_branch'`, kind)
}

var deletion12 = []fake.BranchDeletion{{Repo: repo, Pull: 12}}

func TestAMergeDeletesTheBranchOnce(t *testing.T) {
	t.Parallel()
	e := deleting(t)
	e.merge7()
	e.react()
	if got := e.host.BranchDeletions(); !slices.Equal(got, deletion12) || e.deletions(events.TrackerWriteDone) != 1 {
		t.Errorf("deletions %+v", got)
	}
}

func TestWithoutTheSettingAMergeDeletesNoBranch(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.merge7()
	if got := e.host.BranchDeletions(); len(got) != 0 || e.deletions(events.TrackerWrite) != 0 {
		t.Errorf("deletions %+v", got)
	}
}

func TestAKeptBranchIsNamedAndNotTriedAgain(t *testing.T) {
	t.Parallel()
	e := deleting(t)
	e.host.KeepBranches("it is protected")
	e.merge7()
	e.clock.Advance(2 * closeRetryMax)
	e.react()
	n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kept' = 'it is protected' AND payload->>'branch' <> ''`,
		events.TrackerWriteDone)
	if got := e.host.BranchDeletions(); n != 1 || len(got) != 1 {
		t.Errorf("%d recorded as kept, deletions %+v", n, got)
	}
}

func TestAFailedDeletionHoldsNothingUpAndIsTriedAgain(t *testing.T) {
	t.Parallel()
	e := deleting(t)
	e.host.FailBranchDeletions(errors.New("GitHub is down"))
	e.merge7()
	for range 3 {
		e.react()
	}
	if got := e.closes(); len(got) != 1 || e.step() != flow.StepMerged || e.deletions(events.TrackerWriteFailed) != 1 {
		t.Fatalf("closes %q, step %s, %d failures", got, e.step(), e.deletions(events.TrackerWriteFailed))
	}
	e.clock.Advance(closeRetry)
	e.react()
	if n := e.deletions(events.TrackerWriteFailed); n != 2 {
		t.Fatalf("%d failures after one wait, want 2", n)
	}
	e.host.FailBranchDeletions(nil)
	e.clock.Advance(2 * closeRetry)
	e.react()
	if got := e.host.BranchDeletions(); !slices.Equal(got, deletion12) || len(e.closes()) != 1 || len(e.host.Merges()) != 1 {
		t.Errorf("deletions %+v, closes %q", got, e.closes())
	}
}

// A close and a deletion that fail wait each for itself: the one that is done
// leaves the wait of the other.
func TestADoneDeletionLeavesTheWaitOfAFailedClose(t *testing.T) {
	t.Parallel()
	e := deleting(t)
	review := e.toReview()
	e.checks(events.ConclusionSuccess)
	e.tracker.Fail(errors.New("GitHub is down"))
	e.approve(review, headA)
	for range 3 {
		e.react()
	}
	if len(e.host.BranchDeletions()) != 1 || e.closeFailures() != 1 {
		t.Errorf("deletions %+v, %d failed closes", e.host.BranchDeletions(), e.closeFailures())
	}
}

func TestAMergeByAPersonDeletesTheBranch(t *testing.T) {
	t.Parallel()
	e := deleting(t)
	e.approve(e.toReview(), headA)
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	if _, err := e.host.Merge(context.Background(), repo, 12, headA, "merge"); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.react()
	if got := e.host.BranchDeletions(); e.step() != flow.StepMerged || !slices.Equal(got, deletion12) {
		t.Errorf("step %s, deletions %+v", e.step(), got)
	}
}

func TestADeletionSwitchedOffSinceItWasAskedForDeletesNothing(t *testing.T) {
	t.Parallel()
	on := true
	e := newReactEnv(t, ReactorOptions{DeleteBranches: func(string) bool { return on }})
	e.host.FailBranchDeletions(errors.New("GitHub is down"))
	e.merge7()
	on = false
	e.host.FailBranchDeletions(nil)
	e.clock.Advance(closeRetry)
	e.react()
	if got := e.host.BranchDeletions(); len(got) != 0 || e.deletions(events.TrackerWriteDone) != 1 {
		t.Errorf("deletions %+v, %d done", got, e.deletions(events.TrackerWriteDone))
	}
}
