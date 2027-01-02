package dispatcher

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

var daily = config.Rhythm{EveryDays: 1, At: "02:00", TimeZone: "UTC"}

// newLogRhythm is an environment with a rhythm of one kind about the log.
func newLogRhythm(t *testing.T, kind string, r config.Rhythm) *rhythmEnv {
	t.Helper()
	e := newRhythmEnv(t)
	e.list = nil
	e.others[kind] = []config.RepoRhythm{{Repo: repo, Rhythm: r}}
	e.react()
	return e
}

func (e *rhythmEnv) of(kind string) []store.FlowTask {
	e.t.Helper()
	tasks, err := e.store.FlowTasks(e.ctx, kind, flow.EventTaskRequested, flow.EventStepChanged)
	if err != nil {
		e.t.Fatal(err)
	}
	return tasks
}

// session records that a session of an issue ended now, with a review that had
// a finding or without one.
func (e *rhythmEnv) session(finding bool) {
	e.t.Helper()
	payload := `{"outcome":"succeeded","result":{}}`
	if finding {
		payload = `{"outcome":"succeeded","result":{"verdict":"request_changes","findings":[{"kind":"test-missing","text":"x"}]}}`
	}
	item := ref(1)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "test-session/" + e.clock.Now().Format(time.RFC3339Nano), Type: store.EventJobResult,
		Item: &item, Payload: json.RawMessage(payload),
	}); err != nil {
		e.t.Fatal(err)
	}
}

// starts reacts at a time and returns the number of tasks of a kind then.
func (e *rhythmEnv) starts(kind string, at time.Time) int {
	e.t.Helper()
	e.to(at)
	e.react()
	e.react()
	return len(e.of(kind))
}

// finish runs the session of the task that waits.
func (e *rhythmEnv) finish(result string, cost float64) {
	e.t.Helper()
	e.spend(e.take(), result, cost)
	e.react()
}

const (
	nothingSeen    = `{"entries":[]}`
	nothingLearned = `{"proposals":[]}`
)

func jan(day, hour, minute int) time.Time {
	return time.Date(2030, 1, day, hour, minute, 0, 0, time.UTC)
}

// The start by the rhythm of the next day is less than 24 hours after the late
// one, which holds back only a start by hand.
func TestOneLogRhythmStartAfterTheDispatcherWasDown(t *testing.T) {
	t.Parallel()
	for kind, result := range map[string]string{flow.KindObserve: nothingSeen, flow.KindLearn: nothingLearned} {
		t.Run(kind, func(t *testing.T) {
			e := newLogRhythm(t, kind, daily)
			e.to(jan(9, 12, 0))
			e.session(true)
			// Another loop on the same log, as after a restart.
			e.rhythmHostless(t)
			if n := e.starts(kind, jan(9, 12, 1)); n != 1 {
				t.Fatalf("%d tasks after a stop", n)
			}
			e.finish(result, 0.1)
			e.rhythmHostless(t)
			if n := e.starts(kind, jan(9, 13, 0)); n != 1 {
				t.Fatalf("%d tasks after the one made up for", n)
			}
			if e.gh.reads != 0 {
				t.Errorf("GitHub was read %d times", e.gh.reads)
			}
			e.session(true)
			if n := e.starts(kind, jan(10, 2, 0)); n != 2 {
				t.Fatalf("%d tasks the next day", n)
			}
			block := map[string]string{flow.KindObserve: "<<<data report ", flow.KindLearn: "<<<data findings "}[kind]
			want := "from 2030-01-09T12:01:00Z to 2030-01-10T02:00:00Z"
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kind' = $2
				AND payload->>'input' LIKE '%' || $3 || '%' AND payload->>'input' LIKE '%' || $4 || '%'`,
				flow.EventTaskRequested, kind, want, block); n != 1 {
				t.Errorf("%d tasks were given %q", n, want)
			}
		})
	}
}

// rhythmHostless replaces the loop by a new one that does not read GitHub.
func (e *rhythmEnv) rhythmHostless(t *testing.T) {
	t.Helper()
	opts := ReactorOptions{
		Store: e.store, TaskPolicy: configured, Now: e.clock.Now, Tracker: e.tracker, CodeHost: e.host, Sync: e.host,
		Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")),
	}
	opts.Repositories = func() ReactorRepositories {
		return rhythmRepos{fixedReactor{e.reactor, e.routineOpts}, &e.list, e.others}
	}
	r, err := NewReactor(opts, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = r
}

func TestThePeriodOfALogTask(t *testing.T) {
	t.Parallel()
	week2 := config.Rhythm{EveryWeeks: 2, At: "02:00", TimeZone: "UTC"}
	now := jan(20, 10, 0)
	run := func(step, cause string, ago time.Duration) store.TaskRun {
		return store.TaskRun{Ref: ref(1), Step: step, Cause: cause, Started: now.Add(-ago)}
	}
	recent, old := run(flow.StepDone, "", 3*day), run(flow.StepDone, "", 10*day)
	for name, c := range map[string]struct {
		rhythm config.Rhythm
		runs   []store.TaskRun
		// want is the length of an observation, learns that of a learn task.
		want, learns time.Duration
	}{
		"none before":                      {daily, nil, day, 7 * day},
		"none before, every 2 weeks":       {week2, nil, 14 * day, 7 * day},
		"none before, by hand":             {config.Rhythm{}, nil, 7 * day, 7 * day},
		"one of 3 days ago":                {daily, []store.TaskRun{recent, old}, 3 * day, 3 * day},
		"a failed one does not count":      {daily, []store.TaskRun{run(flow.StepFailed, "", day), recent}, 3 * day, 3 * day},
		"one of a pattern does not count":  {daily, []store.TaskRun{run(flow.StepDone, causePattern+"1", day), recent}, 3 * day, day},
		"one of 10 days ago":               {daily, []store.TaskRun{old}, 7 * day, 10 * day},
		"one of 10 days ago, at two weeks": {week2, []store.TaskRun{old}, 10 * day, 10 * day},
	} {
		if got := now.Sub(observeSince(c.runs, c.rhythm, now)); got != c.want {
			t.Errorf("%s: an observation of %s, want %s", name, got, c.want)
		}
		if got := now.Sub(learnSince(c.runs, now)); got != c.learns {
			t.Errorf("%s: a learn task of %s, want %s", name, got, c.learns)
		}
	}
}

func TestALogRhythmStartsNothingWhileSomethingHoldsItBack(t *testing.T) {
	t.Parallel()
	byHand := func(m *memoryRhythms, kind string) {
		if _, _, err := m.startTask(m.t.Context(), TaskRequest{Kind: kind, Repo: repo}); err != nil {
			m.t.Fatal(err)
		}
	}
	both := []string{flow.KindObserve, flow.KindLearn}
	for name, c := range map[string]struct {
		kinds        []string
		code, reason string
		hold         func(m *memoryRhythms, kind string)
	}{
		"the instance is paused":   {both, protocol.RhythmPaused, "the instance is paused", func(m *memoryRhythms, _ string) { m.pause("", "") }},
		"the repository is paused": {both, protocol.RhythmPaused, "the repository is paused", func(m *memoryRhythms, _ string) { m.pause(repo, "") }},
		"one is open":              {both, protocol.RhythmOpen, "still runs", byHand},
		"a limit of the task": {both, protocol.RhythmCostLimit, "more than $5.00 a run", func(m *memoryRhythms, kind string) {
			byHand(m, kind)
			m.end(flow.StepFailed, 6)
		}},
		"a limit a person set": {both, protocol.RhythmCostLimit, "the last 7 days cost $2.00, more than $1.00", func(m *memoryRhythms, kind string) {
			m.set(store.SettingScope{}, protocol.TaskSetting(kind), json.RawMessage(`{"week_cost_usd":1}`))
			byHand(m, kind)
			m.end(flow.StepDropped, 2)
		}},
		"the cost limit of the day": {both, protocol.RhythmDailyLimit, "cost limit of the day", func(m *memoryRhythms, _ string) {
			m.spent = append(m.spent, memoryCost{ref(9), m.clock.Now(), 2})
			m.setDayLimit(1)
		}},
		"open proposals": {both[:1], protocol.RhythmProposals, "10 proposals are open", func(m *memoryRhythms, _ string) {
			for n := range 10 {
				m.write(store.SourceDispatcher, events.ProposalWritten, nil, proposalRecord{Repo: repo, Issue: n + 1, Entry: fmt.Sprint("e", n)})
			}
		}},
	} {
		for _, kind := range c.kinds {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				m := newMemoryRhythms(t)
				m.others[kind] = []config.RepoRhythm{{Repo: repo, Rhythm: daily}}
				m.at(kind, start)
				m.session(ref(1), map[string]any{"verdict": "request_changes", "findings": []any{"x"}})
				// The day of the cost limit is that of the start.
				m.to(jan(3, 1, 0))
				c.hold(m, kind)
				before := len(m.of(kind))
				for minute := range 3 {
					if n := m.at(kind, jan(3, 2, minute)); n != before {
						t.Fatalf("%d tasks, %d before", n, before)
					}
				}
				if n := m.heldBy(c.code); n != 1 {
					t.Errorf("the reason is recorded %d times", n)
				}
				if got := m.status(); got.Code != c.code || !strings.Contains(got.Reason, c.reason) || got.EveryDays != 1 {
					t.Errorf("status %+v", got)
				}
			})
		}
	}
}

func TestALogRhythmSkipsAPeriodInWhichNothingHappened(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind, reason string
		// idle is what happens in a period that is skipped.
		idle func(m *memoryRhythms)
	}{
		{flow.KindObserve, "no session of an issue ended since 2030-01-02T02:00:00Z", func(*memoryRhythms) {}},
		{flow.KindLearn, "no review had a finding since 2029-12-27T02:00:00Z", func(m *memoryRhythms) { m.session(ref(1), nil) }},
	} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			m := newMemoryRhythms(t)
			m.others[c.kind] = []config.RepoRhythm{{Repo: repo, Rhythm: daily}}
			m.at(c.kind, start)
			c.idle(m)
			for minute := range 3 {
				if n := m.at(c.kind, jan(3, 2, minute)); n != 0 {
					t.Fatalf("%d tasks", n)
				}
			}
			if n := m.skips(); n != 1 {
				t.Errorf("the skip is recorded %d times", n)
			}
			if got := m.status(); !got.NextDue.Equal(jan(4, 2, 0)) || got.Skipped != c.reason {
				t.Errorf("status %+v", got)
			}
			m.to(jan(4, 1, 0))
			m.session(ref(1), map[string]any{"verdict": "request_changes", "findings": []any{"x"}})
			if n := m.at(c.kind, jan(4, 2, 0)); n != 1 || len(m.requests) != 1 {
				t.Fatalf("%d tasks once something happened", n)
			}
			since := map[string]string{flow.KindObserve: "2030-01-03", flow.KindLearn: "2029-12-28"}[c.kind]
			if got, want := m.requests[0].Input, c.kind+" from "+since+"T02:00:00Z to 2030-01-04T02:00:00Z"; got != want {
				t.Errorf("input %q, want %q", got, want)
			}
		})
	}
}

func TestALearnTaskHasCostLimits(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	start := func(allow bool) error {
		_, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
			Kind: flow.KindLearn, Repo: repo, AllowCost: allow, Now: e.clock.Now,
		})
		return err
	}
	if got := DefaultCostLimits(flow.KindLearn); got != (CostLimits{RunCostUSD: 5, WeekCostUSD: 20}) {
		t.Errorf("defaults %+v", got)
	}
	if err := start(false); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.spend(e.take(), nothingLearned, 6)
	e.react()
	if err := start(false); err == nil || !strings.Contains(err.Error(), "--allow-cost") {
		t.Fatalf("after an expensive run: %v", err)
	}
	if err := setCostLimits(e.ctx, e.store, flow.KindLearn, CostLimits{RunCostUSD: 10, WeekCostUSD: 4}); err != nil {
		t.Fatal(err)
	}
	if err := start(false); err == nil || !strings.Contains(err.Error(), "the last 7 days") {
		t.Fatalf("after an expensive week: %v", err)
	}
	if err := start(true); err != nil {
		t.Fatal(err)
	}
}
