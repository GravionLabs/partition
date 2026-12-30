package dispatcher

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/store"
)

// The keys and the payloads the log has of a train; the read side, the report
// and CI go by them.
func TestTheEventsOfAGreenTrain(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.boarded(7, 12, headA)
	b.m.clock.Advance(90 * time.Second)
	b.boarded(8, 13, headB)
	b.settle()
	b.wantMerged(12, 13)
	b.wantNoBranches()
	var got []string
	for _, ev := range b.m.where(func(ev store.Event) bool { return strings.HasPrefix(ev.Type, "train.") }) {
		got = append(got, ev.Key)
	}
	want := []string{
		"GravionLabs/partition#0/main/1/train.created", "GravionLabs/partition#0/main/1/train.passed",
		"GravionLabs/partition#0/main/1/train.merged",
	}
	if !slices.Equal(got, want) {
		t.Errorf("keys %q, want %q", got, want)
	}
	if created := b.trainEvents(events.TrainCreated)[0]; !slices.Equal(created.Pulls, []int{12, 13}) || !slices.Equal(created.Waited, []int64{90, 0}) {
		t.Errorf("created %+v", created)
	}
	b.wantOutcomes(7, "merged")
	b.wantOutcomes(8, "merged")
}

func TestATrainThatIsNotFullLeavesAfterItsWait(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 3)
	b.boarded(7, 12, headA)
	b.m.clock.Advance(9 * time.Minute)
	b.settle()
	b.wantMerged()
	b.m.clock.Advance(time.Minute)
	b.settle()
	b.wantMerged(12)
}

func TestOfTwoThatAreRedTogetherTheSecondIsNotMerged(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRed(headA, headB)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.settle()
	b.wantMerged(12)
	b.wantNoBranches()
	b.wantOutcomes(8, "refused checks_failed")
	if o := b.outcomes(8)[0]; !slices.Equal(o.FailedChecks, []string{"verify"}) || o.Head != headB || o.BaseRef != "main" {
		t.Errorf("outcome %+v", o)
	}
}

// The base turned red after the train left: no pull request is at fault, also
// not for a known tree.
func TestAKnownTreeOnARedBaseWaitsForTheBase(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRed(headA, headB)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.settle()
	b.host.BaseChecks(events.ConclusionFailure, "go")
	b.host.TrainRunning(false)
	b.settle()
	if failed := b.trainEvents(events.TrainFailed); len(failed) != 2 || failed[1].KnownFrom != 1 {
		t.Errorf("failed trains %+v, want one with a known tree", failed)
	}
	b.wantRedBaseNamed(8)
}

// wantRedBaseNamed wants a refusal that names the checks of the base and none
// of the pull request.
func (b *trainBench) wantRedBaseNamed(number int) {
	b.t.Helper()
	b.wantOutcomes(number, "refused checks_failed")
	o := b.outcomes(number)[0]
	if o.BaseChecks != "failure" || !slices.Equal(o.BaseFailedChecks, []string{"go"}) || len(o.FailedChecks) != 0 {
		b.t.Errorf("outcome %+v, want the red base and no failure of the head", o)
	}
}

func TestAPullRequestRedAloneOnARedBaseWaitsForTheBase(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 1)
	b.host.TrainRed(headA)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.host.BaseChecks(events.ConclusionFailure, "go")
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged()
	b.wantRedBaseNamed(7)
}

func TestAFlakyTrainIsRepeatedAndNotSplit(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainFlaky(1)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.settle()
	b.wantMerged(12, 13)
	b.wantBuilds(1)
	if passed := b.trainEvents(events.TrainPassed); len(passed) != 1 || !passed[0].Flaky || !slices.Equal(passed[0].Checks, []string{"verify"}) {
		t.Errorf("passed %+v, want a flaky one that names the check", passed)
	}
}

// It conflicts only with a pull request before it: it gets no outcome and on
// again, and conflicts with the base once that one is merged.
func TestAHeadThatConflictsInTheTrainIsLeftOut(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainConflict(headB)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.settle()
	b.wantMerged(12)
	b.wantOutcomes(8)
	b.check(b.host.Conflict(repo, 13, true))
	b.m.clock.Advance(11 * time.Minute)
	b.settle()
	b.wantMerged(12)
	b.wantOutcomes(8, "refused conflict")
}

func TestAMovedBaseDropsTheTrainAndBuildsItAnew(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.host.MoveBase(repo)
	b.settle()
	b.wantMerged()
	b.wantBuilds(2)
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged(12, 13)
	b.wantNoBranches()
}

func TestATrainLeavesOnABaseThatMovedDuringItsWait(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 3)
	b.boarded(7, 12, headA)
	b.host.MoveBase(repo)
	b.m.clock.Advance(10 * time.Minute)
	b.settle()
	b.wantMerged(12)
	b.wantBuilds(1)
}

func TestAChangedHeadDropsTheTrain(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.check(b.host.Push(t.Context(), ref(8), 13, headC, "agent/8-delivery"))
	b.settle()
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged(12)
	if builds := b.wantBuilds(2); slices.Contains(builds[1], headB) {
		t.Errorf("the old head is in the last build: %v", builds)
	}
	b.wantOutcomes(8, "refused head_changed")
}

func TestAWithdrawnIssueLeavesTheTrain(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.m.write(events.SourceGitHub, events.ItemWithdrawn, new(ref(8)), struct{}{})
	b.settle()
	// Dropped and built anew while its checks still run.
	if builds := b.wantBuilds(2); slices.Contains(builds[1], headB) {
		t.Fatalf("builds %v, want one anew without the withdrawn head", builds)
	}
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged(12)
	b.wantNoBranches()
	b.wantOutcomes(8, "refused withdrawn")
}

func TestAPullRequestMergedByAnotherHandHasItsOutcome(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	_, err := b.host.Merge(t.Context(), repo, 12, headA, "squash")
	b.check(err)
	b.check(b.host.Close(t.Context(), repo, 13))
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged(12)
	b.wantNoBranches()
	b.wantOutcomes(7, "merged")
	b.wantOutcomes(8, "refused closed")
}

func TestAPauseStopsTheTrain(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.m.pause(repo, "")
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged()
	b.m.unpause(repo)
	b.settle()
	b.wantMerged(12, 13)
}

func TestATrainDoesNotLeaveDuringAPause(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.boarded(7, 12, headA)
	b.m.pause(repo, "")
	b.m.clock.Advance(11 * time.Minute)
	b.settle()
	b.wantBuilds(0)
	b.m.unpause(repo)
	b.settle()
	b.wantMerged(12)
}

// duringHost does something once, while it is asked for the workflow files:
// one of the checks right before a merge.
type duringHost struct {
	*fake.CodeHost
	then func()
}

func (h *duringHost) WorkflowFiles(ctx context.Context, repo string, number int, state events.PullState) ([]string, string, error) {
	if then := h.then; then != nil {
		h.then = nil
		then()
	}
	return h.CodeHost.WorkflowFiles(ctx, repo, number, state)
}

// tested is a bench with #12 on a train whose checks run; what happens during
// the checks of its merge is then.
func tested(t *testing.T, then func(b *trainBench)) *trainBench {
	t.Helper()
	b := newTrainBench(t, 1)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.asked = &duringHost{CodeHost: b.host, then: func() { then(b) }}
	b.host.TrainRunning(false)
	b.settle()
	return b
}

func TestABaseThatMovesDuringTheChecksOfAMergeIsNotMergedOn(t *testing.T) {
	t.Parallel()
	b := tested(t, func(b *trainBench) { b.host.MoveBase(repo) })
	b.wantMerged(12)
	b.wantBuilds(2)
	if failed := b.trainEvents(events.TrainFailed); len(failed) != 0 {
		t.Errorf("failed trains %+v", failed)
	}
}

func TestAPullRequestRetargetedRightBeforeItsMergeIsNotMerged(t *testing.T) {
	t.Parallel()
	b := tested(t, func(b *trainBench) { b.host.Retarget(repo, 12, "other") })
	b.wantMerged()
	b.wantNoBranches()
	b.wantRetargetedOff(7, "the base of pull request #12 is now other, not main of its train")
}

func (b *trainBench) wantRetargetedOff(number int, why string) {
	b.t.Helper()
	b.wantOutcomes(number, "failed")
	if o := b.outcomes(number)[0]; o.BaseRef != "other" || o.Error != why {
		b.t.Errorf("outcome %+v, want %q", o, why)
	}
}

func TestAPullRequestRetargetedOnTheTrainLeavesIt(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.host.Retarget(repo, 13, "other")
	b.settle()
	// While the checks still run: the check of the merge would catch it too.
	b.wantRetargetedOff(8, "the base of pull request #13 is now other, not main of its train")
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged(12)
	b.wantNoBranches()
}

// The base moves after the checks passed and before the merge: nothing is
// merged on the commit the train does not name.
func TestNothingIsMergedOnAnotherBaseThanTheTrainNames(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.MoveBaseAsChecksPass(repo)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.settle()
	b.wantMerged(12, 13)
	b.wantBuilds(2)
}

func TestATreeOfTheBaseOtherThanTheTestedOneIsRecorded(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 1)
	b.host.MergeOtherThanTested()
	b.boarded(7, 12, headA)
	b.settle()
	b.wantMerged(12)
	if merged := b.trainEvents(events.TrainMerged); len(merged) != 0 {
		t.Errorf("merged trains %+v", merged)
	}
	if failed := b.trainEvents(events.TrainFailed); len(failed) != 1 || !failed[0].Mismatch {
		t.Errorf("failed trains %+v, want the mismatch", failed)
	}
}

func TestATrainChecksEachPullRequestAsASingleMerge(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, want string
		block      func(b *trainBench) error
	}{
		{"what only a person merges", "refused workflow_files", func(b *trainBench) error {
			return b.host.NeedPerson(repo, 12, "changes a workflow")
		}},
		{"a protected path", "refused protected_path", func(b *trainBench) error {
			b.listed = []string{"secret/"}
			return b.host.SetFiles(repo, 12, "secret/key.txt")
		}},
		{"another head than approved", "refused head_changed", func(b *trainBench) error {
			return b.host.Push(b.t.Context(), ref(7), 12, headC, "agent/7-delivery")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			b := newTrainBench(t, 2)
			b.host.TrainRunning(true)
			b.boarded(7, 12, headA)
			b.boarded(8, 13, headB)
			// It changes after it got on, while the train is tested.
			b.check(c.block(b))
			b.host.TrainRunning(false)
			b.settle()
			b.wantMerged(13)
			b.wantOutcomes(7, c.want)
		})
	}
}

func TestWithoutCIForTrainsNothingIsMerged(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 1)
	b.host.NoTrainCI()
	b.boarded(7, 12, headA)
	b.settle()
	b.wantMerged()
	b.wantBuilds(0)
	b.wantOutcomes(7, "failed")
	const why = "merge: train is refused: no workflow runs on a push to partition/train/**; add it to the CI of the repository or set merge: direct"
	if o := b.outcomes(7)[0]; o.Error != why {
		t.Errorf("outcome %+v", o)
	}
	// The read side says why it is on no train.
	trains := must(b.driver().load(t.Context()))(t)
	if len(trains) != 1 || trains[0].Notes[12].Reason != why || trains[0].Notes[12].Head != headA {
		t.Errorf("trains %+v, want a note", trains)
	}
}

func TestTheMergesBeforeTheLastOfATrainAreItsSteps(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.settle()
	b.wantMerged(12, 13)
	b.wantSteps(fake.MergeCommit(headA))
	if merged := b.trainEvents(events.TrainMerged); len(merged) != 1 || !slices.Equal(merged[0].Pulls, []int{12, 13}) {
		t.Errorf("merged trains %+v, want one that names both", merged)
	}
}

// The host refuses the merges of a green train, and a person merges its first pull request by hand. The record
// does not name that commit, so partition goes by the check train-step of CI (TestACommitCISparedIsNotGreenWhoeverMergedIt
// in internal/github).
func TestAMergeByHandAfterADroppedTrainIsInNoRecord(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.boarded(7, 12, headA)
	b.host.FailMerges(errors.New("refused"), false)
	b.boarded(8, 13, headB)
	// The merge is tried three times before the train takes it as refused.
	b.wantMerged(12)
	b.wantOutcomes(7)
	b.check(b.pass())
	b.wantMerged(12, 12)
	b.wantOutcomes(7)
	b.check(b.pass())
	b.wantOutcomes(7, "failed")
	// The other one is built anew and refused the same way.
	b.check(b.pass())
	b.check(b.pass())
	b.wantOutcomes(8, "failed")
	b.host.FailMerges(nil, false)
	_, err := b.host.Merge(t.Context(), repo, 12, headA, "squash")
	b.check(err)
	b.check(b.pass())
	if merged := b.trainEvents(events.TrainMerged); len(merged) != 0 {
		t.Errorf("merged trains %+v", merged)
	}
	b.wantSteps()
}

// CI tests a tree that is not that of the train, so the checks of the commit say how it stands.
func TestTheLastMergeOfATrainWithAnotherTreeIsNoStep(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 1)
	b.host.MergeOtherThanTested()
	b.boarded(7, 12, headA)
	b.settle()
	b.wantMerged(12)
	b.wantSteps()
}

// Of two requests for the same head the one asked for last is the car.
func TestALaterRequestForTheSameHeadTakesThePlaceOfTheOneBefore(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 3)
	b.boarded(7, 12, headA)
	b.ask(7, 12, headA)
	b.settle()
	b.wantOutcomes(7, "failed")
	if o := b.outcomes(7)[0]; o.Error != "a later request for the same head is on the train" {
		t.Errorf("outcome %+v", o)
	}
	b.m.clock.Advance(10 * time.Minute)
	b.settle()
	b.wantMerged(12)
	b.wantOutcomes(7, "failed", "merged")
	if first, last := b.outcomes(7)[0].Request, b.outcomes(7)[1].Request; first >= last {
		t.Errorf("the request %d is merged, that of %d ended", last, first)
	}
}

func TestADirectMergeAsksNoTrain(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 0)
	b.boarded(7, 12, headA)
	b.wantMerged(12)
	b.wantBuilds(0)
	b.wantOutcomes(7, "merged")
	if o := b.outcomes(7)[0]; o.Commit != fake.MergeCommit(headA) {
		t.Errorf("outcome %+v", o)
	}
}
