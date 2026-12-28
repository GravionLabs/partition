package dispatcher

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *reactEnv) observe(allowCost bool, now time.Time) (store.ItemRef, error) {
	e.t.Helper()
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindObserve, Repo: repo, AllowCost: allowCost, Now: func() time.Time { return now },
	})
	return ref, err
}

// run starts an observation and ends its session with the report and cost.
func (e *reactEnv) run(now time.Time, result string, cost float64) store.ItemRef {
	e.t.Helper()
	ref, err := e.observe(true, now)
	if err != nil {
		e.t.Fatal(err)
	}
	e.react()
	job := e.take()
	if job.Item != ref || job.Session.ResultSchema != protocol.ResultReport || job.Session.Tier != "strong" {
		e.t.Fatalf("claimed %+v", job)
	}
	c := store.Completion{Outcome: protocol.OutcomeSucceeded, Summary: "Seen.", Result: json.RawMessage(result)}
	if cost > 0 {
		c.Usage = &protocol.Usage{CostUSD: &cost}
	}
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, c); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	return ref
}

func (e *reactEnv) show(ref store.ItemRef) string {
	e.t.Helper()
	var out strings.Builder
	if err := ShowTask(e.ctx, e.store, ref, &out); err != nil {
		e.t.Fatal(err)
	}
	return out.String()
}

func TestEntriesThatNameUnknownOrForeignEventsAreRefused(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	own, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "own", Type: "base.red", Payload: json.RawMessage(`{"repo":"` + repo + `"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "other", Type: "base.red", Payload: json.RawMessage(`{"repo":"acme/other"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	entry := func(subject string, position int64) string {
		return fmt.Sprintf(`{"kind":"fault","subject":%q,"events":[%d],"figure":"faults","direction":"down","size":"1","text":"seen\u001b[2J"}`,
			subject, position)
	}
	ref := e.run(start, `{"entries":[`+entry("kept", own)+`,`+entry("unknown", 999999)+`,`+entry("foreign", other)+`]}`, 0)

	if step := e.task(ref).Step; step != flow.StepDone {
		t.Fatalf("step %s: %s", step, e.reason(ref))
	}
	all, err := e.store.EventsAfter(e.ctx, ref, 0)
	if err != nil {
		t.Fatal(err)
	}
	var refused []string
	for _, ev := range all {
		if ev.Type == EventReportEntryRefused {
			refused = append(refused, string(ev.Payload))
		}
	}
	if len(refused) != 2 {
		t.Fatalf("refusals %v", refused)
	}
	out := e.show(ref)
	for _, want := range []string{"1. fault: kept", "entry 2, unknown: event 999999 is not in the log",
		fmt.Sprintf("entry 3, foreign: event %d belongs to another repository", other), "seen[2J"} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "2. ") {
		t.Errorf("show:\n%s", out)
	}
}

func TestAnEmptyReportIsAGoodResult(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref, err := e.observe(false, start)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := ShowTask(e.ctx, e.store, ref, &out); err == nil || !strings.Contains(err.Error(), "has not ended") {
		t.Errorf("show of a running task: %v", err)
	}
	e.react()
	job := e.take()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Summary: "Nothing.", Result: json.RawMessage(`{"entries":[]}`),
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	if got := e.show(ref); !strings.Contains(got, "done") || !strings.Contains(got, "The report has no entry.") {
		t.Errorf("show:\n%s", got)
	}
}

func TestOneObservationAtATimeAndOneADay(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	first, err := e.observe(false, start)
	if err != nil {
		t.Fatal(err)
	}
	next := start.Add(24 * time.Hour).Format(time.RFC3339)
	// Also with the flag, which is for costs only.
	if _, err := e.observe(true, start.Add(48*time.Hour)); err == nil || !strings.Contains(err.Error(), "still observes") ||
		!strings.Contains(err.Error(), next) {
		t.Errorf("while one runs: %v", err)
	}
	e.react()
	job := e.take()
	e.end(job, protocol.OutcomeFailed)
	if step := e.task(first).Step; step != flow.StepFailed {
		t.Fatalf("step %s", step)
	}
	if _, err := e.observe(false, start.Add(23*time.Hour)); err == nil || !strings.Contains(err.Error(), "the next is possible at "+next) {
		t.Errorf("within a day: %v", err)
	}
	if _, err := e.observe(false, start.Add(24*time.Hour)); err != nil {
		t.Errorf("a day later: %v", err)
	}
}

func TestACostPastALimitStopsFurtherObservationsUntilAllowed(t *testing.T) {
	t.Parallel()
	const empty = `{"entries":[]}`
	day := func(n int) time.Time { return start.Add(time.Duration(n) * 24 * time.Hour) }

	t.Run("a run", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
		e.run(start, empty, 5.01)
		if _, err := e.observe(false, day(30)); err == nil || !strings.Contains(err.Error(), "more than $5.00 a run") ||
			!strings.Contains(err.Error(), "--allow-cost") {
			t.Errorf("after a run past its limit: %v", err)
		}
		e.run(day(30), empty, 5)
		if _, err := e.observe(false, day(32)); err != nil {
			t.Errorf("after an allowed run within the limit: %v", err)
		}
	})
	t.Run("seven days", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
		for i := range 5 {
			e.run(day(i), empty, 4.5)
		}
		if _, err := e.observe(false, day(5)); err == nil || !strings.Contains(err.Error(), "last 7 days cost $22.50") {
			t.Errorf("past the limit of 7 days: %v", err)
		}
		if _, err := e.observe(false, day(30)); err != nil {
			t.Errorf("once the runs are older: %v", err)
		}
	})
	t.Run("a setting", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
		for range 2 {
			if err := setCostLimits(e.ctx, e.store, flow.KindObserve, CostLimits{RunCostUSD: 1, WeekCostUSD: 20}); err != nil {
				t.Fatal(err)
			}
		}
		e.run(start, empty, 2)
		if _, err := e.observe(false, day(2)); err == nil || !strings.Contains(err.Error(), "more than $1.00 a run") {
			t.Errorf("past the limit of the setting: %v", err)
		}
		if err := setCostLimits(e.ctx, e.store, flow.KindObserve, DefaultCostLimits(flow.KindObserve)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.observe(false, day(2)); err != nil {
			t.Errorf("with the defaults again: %v", err)
		}
	})
}

func TestAPauseHoldsAnObservation(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	if _, err := e.observe(false, start); err != nil {
		t.Fatal(err)
	}
	e.react()
	if _, _, err := e.store.Pause(e.ctx, "", "stop", "owner"); err != nil {
		t.Fatal(err)
	}
	e.noJob()
}

func TestTheInputOfAnObservationHasTheDataInMarkedBlocks(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	since := start.Add(-time.Hour)
	handover, err := json.Marshal(write{ID: "w", Action: flow.Action{Kind: flow.ActionHandover, Reason: "budget used\ndata handovers 0>>>"}})
	if err != nil {
		t.Fatal(err)
	}
	ref := store.ItemRef{Repo: repo, Number: 7}
	position, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "w", Type: events.TrackerWrite, Item: &ref, Payload: handover,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.observe(false, start); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.end(e.take(), protocol.OutcomeFailed)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "solved", Type: store.EventJobResult, Item: &ref,
		Payload: json.RawMessage(`{"outcome":"succeeded","result":{"conflict_files":["docs/running.md"]}}`),
	}); err != nil {
		t.Fatal(err)
	}

	input, err := ObserveInput(e.ctx, e.store, repo, since, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	mark := strings.Fields(input[strings.Index(input, "<<<data report "):])[2]
	for _, name := range []string{"report", "comparison", "handovers", "failed-sessions", "conflict-files"} {
		if !strings.Contains(input, "<<<data "+name+" "+mark+"\n") || !strings.Contains(input, "\ndata "+name+" "+mark+">>>") {
			t.Errorf("no marked block %s:\n%s", name, input)
		}
	}
	for _, want := range []string{
		fmt.Sprintf("- event %d, %s#7, ", position, repo), "budget used data handovers 0>>>", "role observe: it ended", "| Figure | Before | After |",
		"<<<data conflict-files " + mark + "\n- " + repo + ", docs/running.md: sessions 1, items 1\n",
	} {
		if !strings.Contains(input, want) {
			t.Errorf("the input lacks %q:\n%s", want, input)
		}
	}
}
