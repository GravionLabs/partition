package dispatcher

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

// fixedWithoutACommit is item 7 on a version of the default flow, whose check
// test is red and whose fix session pushed nothing.
func fixedWithoutACommit(t *testing.T, version int) *reactEnv {
	t.Helper()
	e := newReactEnv(t, ReactorOptions{})
	e.onVersion(version)
	e.approve(e.toReview(), headA)
	e.host.FailedChecks(repo, 12, "test")
	e.checks(events.ConclusionFailure)
	fix := e.take()
	if fix.Session.Role != flow.RoleFix {
		t.Fatalf("session %+v, want a fix", fix.Session)
	}
	e.finish(fix, `{"head_commit":"`+headA+`"}`)
	return e
}

// The case of cartouche#756: the checks stay red, and the session finds nothing.
func TestChecksStillRedAfterAFixWithoutACommitHandOverAfterOneMoreRead(t *testing.T) {
	t.Parallel()
	e := fixedWithoutACommit(t, 19)
	reads := e.host.Reads()
	e.react()
	e.none()
	got := e.handovers()
	if e.step() != flow.StepHandover || len(got) != 1 || !strings.Contains(got[0], "still red after a fix session without a new commit: `test`") {
		t.Fatalf("step %s, handovers %q", e.step(), got)
	}
	// The merge reads once, and the handover for the step of CI.
	if e.host.Reads() != reads+2 || len(e.host.Merges()) != 0 {
		t.Errorf("%d reads and merges %+v, want two reads and no merge", e.host.Reads()-reads, e.host.Merges())
	}
}

func TestChecksThatTurnedGreenDuringAFixWithoutACommitAreMergedWithoutAReview(t *testing.T) {
	t.Parallel()
	e := fixedWithoutACommit(t, 19)
	e.checks(events.ConclusionSuccess)
	e.none()
	if merged := e.host.Merges(); e.step() != flow.StepMerged || len(merged) != 1 || merged[0].Head != headA {
		t.Errorf("step %s, merges %+v, want one of %s", e.step(), merged, headA)
	}
}

func TestAnItemInWorkOnTheVersionBeforeKeepsItsReview(t *testing.T) {
	t.Parallel()
	e := fixedWithoutACommit(t, 18)
	e.react()
	if review := e.take(); e.step() != flow.StepReview || review.Session.Role != flow.RoleReview {
		t.Errorf("step %s, session %+v, want the review", e.step(), review.Session)
	}
}
