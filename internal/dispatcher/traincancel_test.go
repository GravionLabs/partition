package dispatcher

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
)

const (
	firstTrain  = "partition/train/main/1"
	secondTrain = "partition/train/main/2"
)

// underTest is a bench with #12 and #13 on train 1, whose checks run.
func underTest(t *testing.T) *trainBench {
	t.Helper()
	b := newTrainBench(t, 2)
	b.logged = &bytes.Buffer{}
	b.host.TrainRunning(true)
	b.boarded(7, 12, headA)
	b.boarded(8, 13, headB)
	b.check(b.pass())
	b.wantCanceled()
	return b
}

func (b *trainBench) wantCanceled(want ...string) {
	b.t.Helper()
	if got := b.host.TrainsCanceled(); !slices.Equal(got, want) {
		b.t.Errorf("canceled %q, want %q", got, want)
	}
}

func (b *trainBench) wantCancelsAsked(want ...string) {
	b.t.Helper()
	if got := b.host.CancelsAsked(); !slices.Equal(got, want) {
		b.t.Errorf("asked to cancel %q, want %q", got, want)
	}
}

// ends lets the checks of the train that replaced the first one pass.
func (b *trainBench) ends(merged ...int) {
	b.t.Helper()
	b.wantBuilds(2)
	b.host.TrainRunning(false)
	b.settle()
	b.wantMerged(merged...)
	b.wantNoBranches()
}

// The canceled runs of the first train fail nobody, and the train that is
// tested and merged after it keeps its runs.
func TestTheRunsOfADroppedTrainAreCanceledAndFailNobody(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		drop   func(b *trainBench)
		merged []int
	}{
		{"the base moved", func(b *trainBench) { b.host.MoveBase(repo) }, []int{12, 13}},
		{"a head changed", func(b *trainBench) {
			b.check(b.host.Push(b.t.Context(), ref(8), 13, headC, "agent/8-delivery"))
		}, []int{12}},
		{"an issue was withdrawn", func(b *trainBench) {
			b.m.write(events.SourceGitHub, events.ItemWithdrawn, new(ref(8)), struct{}{})
		}, []int{12}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			b := underTest(t)
			c.drop(b)
			b.settle()
			b.wantCanceled(firstTrain)
			b.ends(c.merged...)
			b.wantCancelsAsked(firstTrain)
			b.wantOutcomes(7, "merged")
			if failed := b.trainEvents(events.TrainFailed); len(failed) != 0 {
				t.Errorf("failed trains %+v", failed)
			}
		})
	}
}

func TestATrainThatEndedByItselfCancelsNothing(t *testing.T) {
	t.Parallel()
	for name, red := range map[string][]string{"green": nil, "red twice, then split": {headA, headB}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newTrainBench(t, 2)
			if red != nil {
				b.host.TrainRed(red...)
			}
			b.boarded(7, 12, headA)
			b.boarded(8, 13, headB)
			b.settle()
			b.wantNoBranches()
			b.wantCancelsAsked()
		})
	}
}

// stubbornHost fails the next deletions of the branch of a train.
type stubbornHost struct {
	*fake.CodeHost
	deletes int
}

func (h *stubbornHost) DeleteTrainBranch(ctx context.Context, repo, branch string) error {
	if h.deletes > 0 {
		h.deletes--
		return errors.New("no deletion now")
	}
	return h.CodeHost.DeleteTrainBranch(ctx, repo, branch)
}

// The deletion fails too at first, so the train is closed in a later pass.
func TestACancelThatFailsIsLoggedOnceAndHoldsNothingUp(t *testing.T) {
	t.Parallel()
	b := underTest(t)
	b.host.FailCancels(errors.New("the app needs the permission Actions: write"))
	b.trains = &stubbornHost{CodeHost: b.host, deletes: 2}
	b.host.MoveBase(repo)
	for range 2 {
		if err := b.pass(); err == nil {
			t.Fatal("the deletion did not fail")
		}
	}
	b.settle()
	b.wantCanceled()
	if got := b.host.TrainBranches(); !slices.Equal(got, []string{secondTrain}) {
		t.Errorf("branches %q, want that of the next train", got)
	}
	b.ends(12, 13)
	b.wantCancelsAsked(firstTrain)
	if n := strings.Count(b.logged.String(), "Actions: write"); n != 1 {
		t.Errorf("logged %d times, want once:\n%s", n, b.logged)
	}
}

// stoppingHost stops the dispatcher right before the cancel.
type stoppingHost struct {
	*fake.CodeHost
	stop context.CancelFunc
}

func (h stoppingHost) CancelTrainRuns(ctx context.Context, _, _ string) error {
	h.stop()
	return ctx.Err()
}

func TestARestartBeforeTheCancelLosesNeitherItNorTheNextTrain(t *testing.T) {
	t.Parallel()
	b := underTest(t)
	b.host.MoveBase(repo)
	ctx, stop := context.WithCancel(t.Context())
	b.trains = stoppingHost{b.host, stop}
	if err := b.driver().run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v, want the stop", err)
	}
	b.wantCancelsAsked()
	b.wantBuilds(1)
	b.trains = b.host
	b.settle()
	b.wantCanceled(firstTrain)
	b.ends(12, 13)
	b.wantCancelsAsked(firstTrain)
}
