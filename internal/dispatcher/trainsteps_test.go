package dispatcher

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/store"
)

// rowsOf is a store with these trains.
type rowsOf []store.TrainRow

func (r rowsOf) Trains(context.Context) ([]store.TrainRow, error) { return r, nil }

type noRows struct{ err error }

func (n noRows) Trains(context.Context) ([]store.TrainRow, error) { return nil, n.err }

func TestTheStepsOfARepositoryAreThoseOfItsTrains(t *testing.T) {
	t.Parallel()
	rows := rowsOf{
		{Repo: "o/r", Base: "main", Data: []byte(`{"steps":["a","b"]}`)},
		{Repo: "O/R", Base: "next", Data: []byte(`{"steps":["c"]}`)},
		{Repo: "o/r", Base: "old", Data: []byte(`{}`)},
		{Repo: "o/other", Base: "main", Data: []byte(`{"steps":["d"]}`)},
	}
	got, err := TrainSteps(rows)(t.Context(), "o/r")
	if want := []string{"a", "b", "c"}; err != nil || !slices.Equal(slices.Sorted(maps.Keys(got)), want) {
		t.Errorf("steps %v, %v, want %v", got, err, want)
	}
	if _, err := TrainSteps(rowsOf{{Repo: "o/r", Data: []byte(`{`)}})(t.Context(), "o/r"); err == nil {
		t.Error("a train that cannot be read has no steps")
	}
	broken := errors.New("no database")
	if _, err := TrainSteps(noRows{broken})(t.Context(), "o/r"); !errors.Is(err, broken) {
		t.Errorf("without a store: %v", err)
	}
}

func TestATrainKeepsItsNewestSteps(t *testing.T) {
	t.Parallel()
	d := &trainData{}
	for i := range stepsKept + 2 {
		d.merged(i, strconv.Itoa(i))
	}
	d.merged(stepsKept+1, strconv.Itoa(stepsKept+1)) // the merge is read again after a restart
	if len(d.Steps) != stepsKept || d.Steps[0] != "2" || len(d.Merged) != stepsKept+2 {
		t.Errorf("%d steps from %s, %d merged", len(d.Steps), d.Steps[0], len(d.Merged))
	}
}

func (e *reactEnv) wantSteps(want ...string) {
	e.t.Helper()
	got, err := TrainSteps(e.store)(e.ctx, repo)
	if err != nil {
		e.t.Fatal(err)
	}
	slices.Sort(want)
	if steps := slices.Sorted(maps.Keys(got)); !slices.Equal(steps, want) {
		e.t.Errorf("steps %v, want %v", steps, want)
	}
}

func TestTheMergesBeforeTheLastOfATrainAreItsSteps(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.boarded(7, 12, headA)
	e.boarded(8, 13, headB)
	e.settle()
	e.wantMerged(12, 13)
	e.wantSteps(fake.MergeCommit(headA))
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->'pulls' = '[12, 13]'`, events.TrainMerged); n != 1 {
		t.Errorf("%d events name the merged pull requests, want 1", n)
	}
}

// The host refuses the merges of a green train, and a person merges its first pull request by hand. The record
// does not name that commit, so partition goes by the check train-step of CI (TestACommitCISparedIsNotGreenWhoeverMergedIt
// in internal/github).
func TestAMergeByHandAfterADroppedTrainIsInNoRecord(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 2)
	e.boarded(7, 12, headA)
	e.host.FailMerges(errors.New("refused"), false)
	e.boarded(8, 13, headB)
	for range mergeTries + 1 {
		e.reactOnceMore()
	}
	e.host.FailMerges(nil, false)
	if _, err := e.host.Merge(e.ctx, repo, 12, headA, "squash"); err != nil {
		t.Fatal(err)
	}
	if head, err := e.host.BranchHead(e.ctx, repo, "main"); err != nil || head != fake.MergeCommit(headA) {
		t.Fatalf("the base is at %s, %v", head, err)
	}
	e.reactOnceMore()
	if n := e.events(events.TrainMerged); n != 0 {
		t.Errorf("%d trains merged", n)
	}
	e.wantSteps()
}

// CI tests a tree that is not that of the train, so the checks of the commit say how it stands.
func TestTheLastMergeOfATrainWithAnotherTreeIsNoStep(t *testing.T) {
	t.Parallel()
	e := newTrainEnv(t, 1)
	e.host.MergeOtherThanTested()
	e.boarded(7, 12, headA)
	e.settle()
	e.wantMerged(12)
	e.wantSteps()
}
