package dispatcher

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// limit sets the limit for the cost of a day and gives the environment a
// server that logs.
func (e *reactEnv) limit(usd float64) {
	e.t.Helper()
	server, err := New(Options{Store: e.store, Now: e.clock.Now, Logger: slog.New(slog.NewTextHandler(e.log, nil))})
	if err != nil {
		e.t.Fatal(err)
	}
	e.server = server
	e.setLimit(usd)
}

func (e *reactEnv) setLimit(usd float64) {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, "admin"); err != nil && !errors.Is(err, store.ErrExists) {
		e.t.Fatal(err)
	}
	value, err := store.CostLimitValue(usd, "")
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.store.SetSetting(e.ctx, store.SettingScope{}, store.SettingCostLimit, value, "admin", nil); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) finishCosting(job *store.ClaimedJob, result string, usd float64) {
	e.t.Helper()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(result), Summary: "done",
		Usage: &protocol.Usage{CostUSD: &usd},
	}); err != nil {
		e.t.Fatal(err)
	}
}

func TestAtTheCostLimitAnApprovedItemIsMergedAndNoJobGivenOut(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.limit(1)
	review := e.toReview()
	// The running session ends although it goes beyond the limit.
	e.finishCosting(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`, 3)
	e.react()
	e.checks(events.ConclusionSuccess)
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Fatalf("step %s, merges %+v", e.step(), e.host.Merges())
	}

	if err := e.tracker.Accept(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.none()
	state, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, InWork())
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(readState(state, e.clock.Now()))
	if err != nil {
		t.Fatal(err)
	}
	want := `"cost_limit":{"day":"` + start.Format(time.DateOnly) + `","time_zone":"UTC","limit_usd":1,"spent_usd":3,"state":"reached",` +
		`"sessions_without_cost":1,"without_cost":["` + repo + `#7"]}`
	if err := protocol.ValidateReadState(body); err != nil || !strings.Contains(string(body), want) ||
		!strings.Contains(string(body), `"reason":"daily_cost_limit"`) {
		t.Errorf("state %s: %v", body, err)
	}

	// The next day goes on by itself.
	e.clock.Advance(24 * time.Hour)
	if job := e.take(); job.Item != ref(8) {
		t.Errorf("job %+v", job)
	}
}

func TestTheCostOfADayIsLoggedOnceAt80PercentAndOnceAtTheLimit(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.limit(10)
	near := func() int { return len(e.log.lines("cost of the day at 80 %")) }
	reached := func() int { return len(e.log.lines("cost of the day at its limit")) }
	check := func(wantNear, wantReached int) {
		t.Helper()
		e.server.logCost(e.ctx)
		e.server.logCost(e.ctx)
		if near() != wantNear || reached() != wantReached {
			t.Fatalf("%d and %d lines, want %d and %d: %s", near(), reached(), wantNear, wantReached, e.log)
		}
	}
	e.accept()
	e.react()
	implement := e.take()
	check(0, 0)
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finishCosting(implement, `{"number":12,"head_commit":"`+headA+`"}`, 8)
	e.react()
	check(1, 0)
	e.finishCosting(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`, 2)
	check(1, 1)
	e.clock.Advance(24 * time.Hour)
	check(1, 1)
}
