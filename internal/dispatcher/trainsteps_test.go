package dispatcher

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"testing"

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
