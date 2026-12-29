package dispatcher

import (
	"errors"
	"reflect"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/train"
)

// wantTrainRun wants the only outcome of an item to be a red train with the run.
func (b *trainBench) wantTrainRun(number int, want flow.TrainRun) {
	b.t.Helper()
	b.wantOutcomes(number, "refused checks_failed")
	if got := b.outcomes(number)[0].TrainRun; got == nil || !reflect.DeepEqual(*got, want) {
		b.t.Errorf("run %+v, want %+v", got, want)
	}
}

func TestARedTrainNamesItsRunAndTheFailedJobs(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		jobs []string
	}{
		"the jobs are read":        {nil, []string{"browser", "go"}},
		"the jobs cannot be read":  {errors.New("host down"), nil},
		"the run has no job named": {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newTrainBench(t, 1)
			b.host.TrainRed(headA)
			b.host.TrainJobs(c.err, c.jobs...)
			b.boarded(7, 12, headA)
			b.settle()
			failed := b.trainEvents(events.TrainFailed)
			if len(failed) != 1 {
				t.Fatalf("failed trains %+v, want one", failed)
			}
			b.wantTrainRun(7, flow.TrainRun{URL: fake.TrainRunURL(repo, failed[0].Commit), FailedJobs: c.jobs})
		})
	}
}

// The second half has the tree that failed in the first train, so CI did not
// run for it: the run is that of the first train.
func TestAKnownTreeNamesTheRunOfTheTrainThatFailed(t *testing.T) {
	t.Parallel()
	b := newTrainBench(t, 2)
	b.host.TrainRed(headA, headB)
	b.host.TrainJobs(nil, "browser")
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.settle()
	failed := b.trainEvents(events.TrainFailed)
	if len(failed) != 2 || failed[1].KnownFrom != failed[0].Train {
		t.Fatalf("failed trains %+v, want a second one known from the first", failed)
	}
	b.wantTrainRun(8, flow.TrainRun{URL: fake.TrainRunURL(repo, failed[0].Commit), FailedJobs: []string{"browser"}})
}

// The run of another build is never taken for the one that failed.
func TestARunThatIsNotKnownIsNotNamed(t *testing.T) {
	t.Parallel()
	for name, d := range map[string]*trainData{
		"no run":                 {RunTrain: 3},
		"the run of another one": {RunTrain: 2, RunURL: "https://ci/2"},
	} {
		if got := d.failedRun(train.Decision{Train: 3}); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
