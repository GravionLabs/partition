package dispatcher

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/train"
)

func trainOptions(size int) ReactorOptions {
	policy := flow.DefaultPolicy("owner", "main")
	policy.Merge, policy.TrainSize, policy.TrainWaitMinutes = flow.MergeTrain, size, 10
	return ReactorOptions{Route: fixedRoute("default", policy)}
}

func newTrainEnv(t *testing.T, size int) *reactEnv {
	t.Helper()
	// The code host of the environment builds the trains too.
	opts := trainOptions(size)
	e := newReactEnv(t, opts)
	e.trainRestart(size)
	e.moreSlots()
	return e
}

// trainRestart starts the reaction loop anew with the host as train host.
func (e *reactEnv) trainRestart(size int) {
	e.t.Helper()
	opts := trainOptions(size)
	opts.Store, opts.Tracker, opts.CodeHost, opts.Trains, opts.Gate, opts.Now = e.store, e.tracker, e.host, e.host, e.host, e.clock.Now
	r, err := NewReactor(opts)
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
}

// boarded brings an item to the merge of its approved pull request.
func (e *reactEnv) boarded(number, pull int, head string) {
	e.t.Helper()
	if err := e.tracker.AcceptTouching(e.ctx, ref(number)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	job := e.take()
	if err := e.host.Push(e.ctx, ref(number), pull, head, "agent/"+strconv.Itoa(number)+"-delivery"); err != nil {
		e.t.Fatal(err)
	}
	e.finish(job, `{"number":`+strconv.Itoa(pull)+`,"head_commit":"`+head+`"}`)
	e.react()
	if err := e.host.Checks(e.ctx, repo, pull, events.ConclusionSuccess); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	e.approve(e.take(), head)
}

func (e *reactEnv) settle() {
	e.t.Helper()
	for range 8 {
		e.react()
	}
}

func (e *reactEnv) wantMerged(want ...int) {
	e.t.Helper()
	got := e.mergedPulls()
	if !slices.Equal(got, want) {
		e.t.Fatalf("merged %v, want %v", got, want)
	}
}

func (e *reactEnv) wantNoBranches() {
	e.t.Helper()
	if left := e.host.TrainBranches(); len(left) != 0 {
		e.t.Errorf("branches of trains left: %v", left)
	}
}

func TestAGreenTrainMergesAllAndDeletesItsBranch(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.boarded(7, 12, headA)
	e.wantMerged()
	// The first has only the light check, the second the whole gate of CI.
	e.host.SetGate(repo, 12, events.GateLight, events.ConclusionSuccess)
	e.boarded(8, 13, headB)
	e.settle()
	e.wantMerged(12, 13)
	e.wantNoBranches()
	if got := e.host.Verified(); len(got) != 1 || got[0].Commit != headA || got[0].Run == "" || got[0].Merges != 0 {
		t.Errorf("verified %+v, want only %s with the run of the train, before the first merge", got, headA)
	}
	if got := e.host.Builds(); len(got) != 1 {
		t.Errorf("builds %v, want one", got)
	}
	for _, typ := range []string{events.TrainCreated, events.TrainPassed, events.TrainMerged} {
		if n := e.events(typ); n != 1 {
			t.Errorf("%d events %s, want 1", n, typ)
		}
	}
	if n := e.events(events.TrainFailed); n != 0 {
		t.Errorf("%d events of a failed train", n)
	}
	for _, number := range []int{7, 8} {
		if step := e.itemState(number).Step; step != flow.StepMerged {
			t.Errorf("item %d in %s", number, step)
		}
	}
}

// The report reads the merge requests as the dispatcher writes them.
func TestTheReportCountsTheMergesOfATrain(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.wantMerged(12, 13)
	// Of each item a head and half of the run they share: the pushes of the merges start no gate.
	e.wantMerges("train", 2, 1.5)
}

// wantMerges wants the report to have the merges of one way only.
func (e *reactEnv) wantMerges(mode string, items int, runs float64) {
	e.t.Helper()
	got, err := report.Read(e.ctx, e.store, start, e.clock.Now().Add(time.Hour), repo)
	if err != nil {
		e.t.Fatal(err)
	}
	if m := got.Merges; len(m) != 1 || m[0].Mode != mode || m[0].Items != items || m[0].CIRunsPerItem != runs || m[0].MedianToMerge == nil {
		e.t.Errorf("merges of the report %+v, want %d %s with %.1f runs", m, items, mode, runs)
	}
}

func TestATrainThatIsNotFullLeavesAfterItsWait(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 3)
	e.boarded(7, 12, headA)
	e.settle()
	e.wantMerged()
	e.clock.Advance(10 * time.Minute)
	e.settle()
	e.wantMerged(12)
}

func TestOfTwoThatAreRedTogetherTheSecondIsNotMerged(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRed(headA, headB)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.wantMerged(12)
	e.wantNoBranches()
	if step := e.itemState(8).Step; step != flow.StepFix {
		t.Errorf("item 8 in %s, want the fix of the failed check", step)
	}
}

// Train 3 has the tree of train 1, which failed twice: #13 goes to the fix with
// those checks, and CI does not start for it. A restart after every pass
// changes nothing.
func TestATreeThatFailedTwiceIsNotTestedAgain(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRed(headA, headB)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	for range 8 {
		e.trainRestart(2)
		e.react()
	}
	e.wantMerged(12)
	e.wantNoBranches()
	if got := e.host.Builds(); len(got) != 3 {
		t.Errorf("builds %v, want the train and its halves", got)
	}
	tested := []string{"partition/train/main/1", "partition/train/main/2"}
	if got := e.host.TrainsPushed(); !slices.Equal(got, tested) {
		t.Errorf("pushed %v, want %v", got, tested)
	}
	if got := e.host.TrainsChecked(); !slices.Equal(got, tested) {
		t.Errorf("checked %v, want %v", got, tested)
	}
	if step := e.itemState(8).Step; step != flow.StepFix {
		t.Errorf("item 8 in %s, want the fix", step)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->'failed_checks' ? 'verify'`, flow.EventMergeRefused); n != 1 {
		t.Errorf("%d refusals with the failed check, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload @> '{"train":3,"known_from":1,"pulls":[13],"checks":["verify"]}'`,
		events.TrainFailed); n != 1 {
		t.Errorf("%d events that the result was known from train 1, want 1", n)
	}
}

// The base turned red after the first half was merged: no pull request is at
// fault for a known tree either.
func TestAKnownTreeOnARedBaseWaitsForTheBase(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRed(headA, headB)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.host.BaseChecks(events.ConclusionFailure, "go")
	e.host.TrainRunning(false)
	e.settle()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload ? 'known_from'`, events.TrainFailed); n == 0 {
		t.Error("no build had a known tree")
	}
	if step := e.itemState(8).Step; step == flow.StepFix {
		t.Errorf("item 8 in %s for the failure of the base", step)
	}
}

func TestAFlakyTrainIsRepeatedAndNotSplit(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainFlaky(1)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.wantMerged(12, 13)
	if got := e.host.Builds(); len(got) != 1 {
		t.Errorf("builds %v, want one", got)
	}
}

func TestAHeadThatConflictsInTheTrainIsLeftOut(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainConflict(headB)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	// Once 12 is merged, 13 conflicts with the base.
	if err := e.host.Conflict(repo, 13, true); err != nil {
		t.Fatal(err)
	}
	e.settle()
	e.wantMerged(12)
	if step := e.itemState(8).Step; step != flow.StepFix {
		t.Errorf("item 8 in %s, want the fix of its conflict", step)
	}
}

func TestAMovedBaseDropsTheTrainAndBuildsItAnew(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.host.MoveBase(repo)
	e.settle()
	e.wantMerged()
	if got := e.host.Builds(); len(got) != 2 {
		t.Fatalf("builds %v, want the train built anew", got)
	}
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged(12, 13)
	e.wantNoBranches()
}

func TestATrainLeavesOnABaseThatMovedDuringItsWait(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 3)
	e.boarded(7, 12, headA)
	e.settle()
	e.host.MoveBase(repo)
	e.clock.Advance(10 * time.Minute)
	e.settle()
	e.wantMerged(12)
	if got := e.host.Builds(); len(got) != 1 {
		t.Errorf("builds %v, want one, on the base as it is when the train leaves", got)
	}
}

func TestAChangedHeadDropsTheTrain(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	other := strings.Repeat("d", 40)
	if err := e.host.Push(e.ctx, ref(8), 13, other, "agent/8-delivery"); err != nil {
		t.Fatal(err)
	}
	e.settle()
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged(12)
	if builds := e.host.Builds(); slices.Contains(builds[len(builds)-1], headB) {
		t.Errorf("the old head is in the last build: %v", builds)
	}
}

func TestAWithdrawnIssueLeavesTheTrain(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	if err := e.tracker.Withdraw(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.settle()
	// Dropped and built anew while its checks still run.
	if got := e.host.Builds(); len(got) != 2 || slices.Contains(got[1], headB) {
		t.Fatalf("builds %v, want one anew without the withdrawn head", got)
	}
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged(12)
	e.wantNoBranches()
}

// The checks are green before their event is in: the flow asks for the merge at
// the approval and again with the event, while the first request is open.
func TestASecondRequestForAHeadOnTheTrainEndsThePasses(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 3)
	if err := e.tracker.AcceptTouching(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(job, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	if err := e.host.ChecksUnseen(repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.approve(e.take(), headA)
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()
	if err := e.reactor.ProcessAll(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.events(flow.EventMergeFailed); n != 1 {
		t.Errorf("%d outcomes of the request before, want 1", n)
	}
	e.clock.Advance(10 * time.Minute)
	e.settle()
	e.wantMerged(12)
	e.wantNoBranches()
	if n := e.events(flow.EventMergeDone); n != 1 {
		t.Errorf("%d merges recorded, want 1", n)
	}
	if step := e.itemState(7).Step; step != flow.StepMerged {
		t.Errorf("item 7 in %s", step)
	}
}

func TestAPauseStopsTheTrain(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	if _, _, err := e.store.Pause(e.ctx, repo, "a test", "owner"); err != nil {
		t.Fatal(err)
	}
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged()
	if _, _, err := e.store.Unpause(e.ctx, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	e.settle()
	e.wantMerged(12, 13)
}

func TestATrainDoesNotLeaveDuringAPause(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.boarded(7, 12, headA)
	if _, _, err := e.store.Pause(e.ctx, repo, "a test", "owner"); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(11 * time.Minute)
	e.settle()
	if got := e.host.Builds(); len(got) != 0 {
		t.Errorf("builds during the pause %v", got)
	}
	if _, _, err := e.store.Unpause(e.ctx, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	e.settle()
	e.wantMerged(12)
}

// movingHost moves the base once, while it is asked whether a person merges:
// one of the checks right before a merge.
type movingHost struct {
	*fake.CodeHost
	armed bool
}

func (h *movingHost) NeedsPerson(ctx context.Context, repo string, number int, state events.PullState) (string, error) {
	if h.armed {
		h.armed = false
		h.MoveBase(repo)
	}
	return h.CodeHost.NeedsPerson(ctx, repo, number, state)
}

func TestABaseThatMovesDuringTheChecksOfAMergeIsNotMergedOn(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 1)
	host := &movingHost{CodeHost: e.host}
	opts := trainOptions(1)
	opts.Store, opts.Tracker, opts.CodeHost, opts.Trains, opts.Now = e.store, e.tracker, host, e.host, e.clock.Now
	r, err := NewReactor(opts)
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = r
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.settle()
	host.armed = true
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged(12)
	if got := e.host.Builds(); len(got) != 2 {
		t.Errorf("builds %v, want one on the new base", got)
	}
	if n := e.events(events.TrainFailed); n != 0 {
		t.Errorf("%d events of a failed train", n)
	}
}

// retargetingHost changes the base of a pull request during the checks of its
// merge.
type retargetingHost struct {
	*fake.CodeHost
	armed bool
}

func (h *retargetingHost) NeedsPerson(ctx context.Context, repo string, number int, state events.PullState) (string, error) {
	if h.armed {
		h.armed = false
		h.Retarget(repo, number, "other")
	}
	return h.CodeHost.NeedsPerson(ctx, repo, number, state)
}

func (e *reactEnv) wantRetargetedOff() {
	e.t.Helper()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'base_ref' = 'other'`,
		flow.EventMergeFailed); n != 1 {
		e.t.Errorf("%d failed merges that name the other base, want 1", n)
	}
}

func TestAPullRequestRetargetedOnTheTrainLeavesIt(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.host.Retarget(repo, 13, "other")
	e.settle()
	// While the checks still run: the check of the merge would catch it too.
	e.wantRetargetedOff()
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged(12)
	e.wantRetargetedOff()
	e.wantNoBranches()
}

func TestAPullRequestRetargetedRightBeforeItsMergeIsNotMerged(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 1)
	host := &retargetingHost{CodeHost: e.host}
	opts := trainOptions(1)
	opts.Store, opts.Tracker, opts.CodeHost, opts.Trains, opts.Now = e.store, e.tracker, host, e.host, e.clock.Now
	r, err := NewReactor(opts)
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = r
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.settle()
	host.armed = true
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged()
	e.wantRetargetedOff()
	e.wantNoBranches()
}

// On a red base every train is red; that is no failure of the pull request.
func TestAPullRequestRedAloneOnARedBaseWaitsForTheBase(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 1)
	e.host.TrainRed(headA)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.settle()
	e.host.BaseChecks(events.ConclusionFailure, "go")
	e.host.TrainRunning(false)
	e.settle()
	e.wantMerged()
	if step := e.itemState(7).Step; step == flow.StepFix {
		t.Errorf("item 7 in %s for the failure of the base", step)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'base_checks' = 'failure'
		AND payload->'base_failed_checks' ? 'go'`, flow.EventMergeRefused); n != 1 {
		t.Errorf("%d refusals that name the red base, want 1", n)
	}
}

// The base moves after the checks passed and before the merge: nothing is
// merged on the commit the train does not name.
func TestNothingIsMergedOnAnotherBaseThanTheTrainNames(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.MoveBaseAsChecksPass(repo)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.wantMerged(12, 13)
	if got := e.host.Builds(); len(got) != 2 {
		t.Errorf("builds %v, want one on the new base", got)
	}
}

func TestATreeOfTheBaseOtherThanTheTestedOneIsRecorded(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 1)
	e.host.MergeOtherThanTested()
	e.boarded(7, 12, headA)
	e.settle()
	e.wantMerged(12)
	if n := e.events(events.TrainMerged); n != 0 {
		t.Errorf("%d events of a merged train", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND (payload->>'mismatch')::boolean`, events.TrainFailed); n != 1 {
		t.Errorf("%d events of the mismatch, want 1", n)
	}
}

func TestAPullRequestOfATrainThatTouchesAProtectedPathIsNotMerged(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	var listed []string
	opts := trainOptions(2)
	opts.Store, opts.Tracker, opts.CodeHost, opts.Trains, opts.Now = e.store, e.tracker, e.host, e.host, e.clock.Now
	opts.ProtectedPaths = func(string) []string { return listed }
	r, err := NewReactor(opts)
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = r
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	listed = []string{"secret/"}
	if err := e.host.SetFiles(repo, 12, "secret/key.txt"); err != nil {
		t.Fatal(err)
	}
	e.host.TrainRunning(false)
	e.settle()
	if slices.Contains(e.mergedPulls(), 12) {
		t.Errorf("merged %v", e.mergedPulls())
	}
}

// With direct the train host is never asked.
func TestWithDirectNothingIsBuilt(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.reactor.trains = e.host
	e.boarded(7, 12, headA)
	e.settle()
	e.wantMerged(12)
	if got := e.host.Builds(); len(got) != 0 {
		t.Errorf("builds %v", got)
	}
	e.wantMerges("direct", 1, 2)
}

// A restart after every pass, in each phase of a train, changes nothing: the
// waiting one, the built and tested one, the split and the merges.
func TestATrainGoesOnAfterARestartInEveryState(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.host.TrainRed(headA, headB)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.trainRestart(2)
	e.boarded(8, 13, headB)
	for range 3 {
		e.trainRestart(2)
		e.react()
	}
	e.wantMerged()
	e.host.TrainRunning(false)
	for range 12 {
		e.trainRestart(2)
		e.react()
	}
	e.wantMerged(12)
	e.wantNoBranches()
}

// A build and a merge that fail keep the train in that phase over a restart.
func TestATrainGoesOnAfterARestartWhileItBuildsAndWhileItMerges(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 3)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.host.FailBuilds(errors.New("host down"))
	e.clock.Advance(11 * time.Minute)
	e.reactOnceMore()
	e.wantPhase(train.PhaseBuilding)
	e.trainRestart(3)
	e.host.FailBuilds(nil)
	e.host.FailMerges(errors.New("host down"), false)
	e.reactOnceMore()
	e.wantPhase(train.PhaseMerging)
	e.trainRestart(3)
	e.host.FailMerges(nil, false)
	e.settle()
	for _, number := range []int{7, 8} {
		if step := e.itemState(number).Step; step != flow.StepMerged {
			t.Errorf("item %d in %s", number, step)
		}
	}
	e.wantNoBranches()
}

// reactOnceMore is one pass whose failures, those of the host, are expected.
func (e *reactEnv) reactOnceMore() {
	e.t.Helper()
	_ = e.reactor.ProcessAll(e.ctx)
}

func (e *reactEnv) wantPhase(want string) {
	e.t.Helper()
	trains, err := e.reactor.loadTrains(e.ctx)
	if err != nil || len(trains) != 1 || trains[0].State.Train == nil || trains[0].State.Train.Phase != want {
		e.t.Fatalf("trains %d, %v; want one in %s", len(trains), err, want)
	}
}

func TestWithoutCIForTrainsNothingIsMerged(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 1)
	e.host.NoTrainCI()
	e.boarded(7, 12, headA)
	e.settle()
	e.wantMerged()
	if got := e.host.Builds(); len(got) != 0 {
		t.Errorf("builds %v", got)
	}
	if n := e.events(flow.EventMergeFailed); n == 0 {
		t.Error("no refusal is recorded")
	}
}

func TestATrainChecksEachPullRequestAsASingleMerge(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		block func(e *reactEnv) error
	}{
		{"a workflow file", func(e *reactEnv) error { return e.host.NeedPerson(repo, 12, "changes a workflow") }},
		{"a protected path", func(e *reactEnv) error { return e.host.NeedPerson(repo, 12, "changes a protected path") }},
		{"another head than approved", func(e *reactEnv) error {
			return e.host.Push(e.ctx, ref(7), 12, strings.Repeat("d", 40), "agent/7-delivery")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newTrainEnv(t, 2)
			e.host.TrainRunning(true)
			e.boarded(7, 12, headA)
			e.boarded(8, 13, headB)
			e.settle()
			// It changes after it got on, while the train is tested.
			if err := c.block(e); err != nil {
				t.Fatal(err)
			}
			e.host.TrainRunning(false)
			e.settle()
			if slices.Contains(e.mergedPulls(), 12) {
				t.Errorf("merged %v", e.mergedPulls())
			}
		})
	}
}
