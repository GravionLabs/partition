package dispatcher

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

var headC = strings.Repeat("c", 40)

// newReadTrainEnv is a train environment whose read side knows the user of the
// repository.
func newReadTrainEnv(t *testing.T, size int) *reactEnv {
	t.Helper()
	e := newReactOn(t, newEnv(t, readOptions()), trainOptions(size))
	e.trainRestart(size)
	e.moreSlots()
	return e
}

func (e *reactEnv) itemTrain(token string, number int) *protocol.ReadItemTrain {
	e.t.Helper()
	for _, i := range e.state(token).Items {
		if i.Repo == repo && i.Number == number {
			return i.Train
		}
	}
	e.t.Fatalf("no item %d in the state", number)
	return nil
}

func TestTheReadSideNamesTheTrainsThatRunAndWait(t *testing.T) {
	t.Parallel()
	e := newReadTrainEnv(t, 2)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.boarded(9, 14, headC)
	e.settle()

	token := e.readToken("owner", false)
	got := e.state(token).Trains
	if len(got) != 2 {
		t.Fatalf("trains %+v, want one that runs and one that waits", got)
	}
	run, wait := got[0], got[1]
	if run.Repo != repo || run.Base != "main" || run.Number != 1 || run.State != protocol.TrainTesting ||
		!slices.Equal(run.Pulls, []int{12, 13}) || !strings.HasPrefix(run.CIURL, "https://github.com/"+repo+"/actions/runs/") {
		t.Errorf("running train %+v", run)
	}
	if wait.Number != 0 || wait.State != protocol.TrainWaiting || !slices.Equal(wait.Pulls, []int{14}) || wait.CIURL != "" {
		t.Errorf("waiting train %+v", wait)
	}
	on := e.itemTrain(token, 8)
	if on == nil || on.Number != 1 || on.State != protocol.TrainTesting || on.CIURL != run.CIURL || on.Base != "main" {
		t.Errorf("item on the train %+v", on)
	}
	next := e.itemTrain(token, 9)
	if next == nil || next.Number != 0 || next.State != protocol.TrainWaiting || next.Reason != "Train 1 runs, so it waits for the next one." {
		t.Errorf("item that waits %+v", next)
	}
	// The trains of a repository are those of its user.
	e.token("guest", "box", otherRepo)
	if other := e.state(e.readToken("guest", false)).Trains; len(other) != 0 {
		t.Errorf("another user sees %+v", other)
	}
}

func TestAnItemThatLeftATrainSaysWhy(t *testing.T) {
	t.Parallel()
	e := newReadTrainEnv(t, 2)
	e.host.TrainRed(headA, headB)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.wantMerged(12)
	token := e.readToken("owner", false)
	red := e.itemTrain(token, 8)
	if red == nil || red.State != "" || red.Number == 0 || !strings.Contains(red.Reason, "checks") || red.CIURL == "" {
		t.Errorf("item at fault %+v", red)
	}
	merged := e.itemTrain(token, 7)
	if merged == nil || merged.State != "" || merged.Reason != "The pull request is merged." || merged.CIURL == "" {
		t.Errorf("merged item %+v", merged)
	}

	got, err := report.Read(e.ctx, e.store, start, e.clock.Now().Add(time.Hour), repo)
	if err != nil {
		t.Fatal(err)
	}
	// Both together, split, the first half green and the second with the tree that was red.
	f := got.Trains
	if f == nil || f.Trains != 3 || f.Repeats != 1 || f.Splits != 1 || f.PullsAtFault != 1 || f.MedianWait == nil {
		t.Errorf("figures of the trains %+v", f)
	}
}

func TestTheReportGivesTheMedianWaitForATrain(t *testing.T) {
	t.Parallel()
	e := newReadTrainEnv(t, 3)
	e.boarded(7, 12, headA)
	e.settle()
	e.clock.Advance(10 * time.Minute)
	e.settle()
	got, err := report.Read(e.ctx, e.store, start, e.clock.Now().Add(time.Hour), repo)
	if err != nil {
		t.Fatal(err)
	}
	if f := got.Trains; f == nil || f.Trains != 1 || f.MedianWait == nil || time.Duration(*f.MedianWait) < 10*time.Minute || time.Duration(*f.MedianWait) > 11*time.Minute {
		t.Fatalf("figures of the trains %+v", f)
	}
	var b strings.Builder
	if err := got.Markdown(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "Median wait for a train") {
		t.Errorf("markdown %q", b.String())
	}
}

func TestAnItemThatTheTrainRefusesSaysWhy(t *testing.T) {
	t.Parallel()
	e := newReadTrainEnv(t, 2)
	e.host.NoTrainCI()
	e.boarded(7, 12, headA)
	e.settle()
	got := e.itemTrain(e.readToken("owner", false), 7)
	if got == nil || got.State != "" || got.Number != 0 || !strings.Contains(got.Reason, "no workflow runs on a push") {
		t.Errorf("refused item %+v", got)
	}
}

func TestAnItemWhoseMergeTheHostRefusesSaysWhy(t *testing.T) {
	t.Parallel()
	e := newReadTrainEnv(t, 1)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.settle()
	e.host.FailMerges(errors.New("the branch is protected"), false)
	e.host.TrainRunning(false)
	e.settle()
	// The flow asks again and the pull request boards again, so the note of the
	// refusal is read from the store before that is over.
	rows, err := e.store.Trains(e.ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("trains %v %v", rows, err)
	}
	if !strings.Contains(string(rows[0].Data), "The host refused the merge: the branch is protected") {
		t.Errorf("train %s", rows[0].Data)
	}
}

func TestAnItemAtItsMergeThatIsOnNoTrainYetSaysSo(t *testing.T) {
	t.Parallel()
	item := store.ItemState{Ref: ref(7), Pull: 12, Step: flow.StepMerge, MergeTrain: true}
	if got := itemTrain(nil, item); got == nil || *got != (protocol.ReadItemTrain{}) {
		t.Errorf("at the merge %+v", got)
	}
	item.Step = flow.StepReview
	if got := itemTrain(nil, item); got != nil {
		t.Errorf("before the merge %+v", got)
	}
}

func TestAPullRequestThatAnotherHandMergedOrRetargetedSaysSo(t *testing.T) {
	t.Parallel()
	e := newReadTrainEnv(t, 2)
	e.host.TrainRunning(true)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.host.Retarget(repo, 13, "other")
	e.settle()
	if _, err := e.host.Merge(e.ctx, repo, 12, headA, "squash"); err != nil {
		t.Fatal(err)
	}
	e.settle()
	token := e.readToken("owner", false)
	// The flow asks again for the retargeted one, so its reason may be that of
	// the base it has no train on.
	if got := e.itemTrain(token, 7); got == nil || got.Reason != "Another hand merged or closed the pull request." {
		t.Errorf("merged by another hand %+v", got)
	}
	// The reason of the retargeted one is read from the store, as the item may
	// show that of its new base by now.
	rows, err := e.store.Trains(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	why := "the base of pull request #13 is now other, not main of its train"
	if !slices.ContainsFunc(rows, func(r store.TrainRow) bool { return strings.Contains(string(r.Data), why) }) {
		t.Errorf("no train keeps %q: %+v", why, rows)
	}
}

func TestTheNotesOfATrainAreBounded(t *testing.T) {
	t.Parallel()
	var d trainData
	for pull := range trainNotes + 5 {
		d.note(pull+1, "h", 0, "why", start.Add(time.Duration(pull)*time.Second))
	}
	if _, kept := d.Notes[1]; kept || len(d.Notes) != trainNotes {
		t.Errorf("%d notes, the oldest kept %v", len(d.Notes), kept)
	}
}

func TestARepositoryThatMergesDirectlyShowsNothingAboutTrains(t *testing.T) {
	t.Parallel()
	e := newReactOn(t, newEnv(t, readOptions()), ReactorOptions{})
	// The approval comes before the checks, so the item waits in the step merge.
	e.approve(e.toReview(), headA)
	token := e.readToken("owner", false)
	if got := e.itemTrain(token, 7); e.step() != flow.StepMerge || got != nil {
		t.Errorf("in step %s, item %+v", e.step(), got)
	}
	e.checks(events.ConclusionSuccess)
	e.wantMerged(12)
	state := e.state(token)
	if len(state.Trains) != 0 {
		t.Errorf("trains %+v", state.Trains)
	}
	if got := e.itemTrain(token, 7); got != nil {
		t.Errorf("item %+v", got)
	}
	got, err := report.Read(e.ctx, e.store, start, e.clock.Now().Add(time.Hour), repo)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := got.Markdown(&b); err != nil {
		t.Fatal(err)
	}
	if got.Trains != nil || strings.Contains(strings.ToLower(b.String()), "train") {
		t.Errorf("report %+v:\n%s", got.Trains, b.String())
	}
}
