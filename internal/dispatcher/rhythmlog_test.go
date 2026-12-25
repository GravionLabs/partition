package dispatcher

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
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

func (e *rhythmEnv) statusOf(kind string) protocol.ReadRhythm {
	e.t.Helper()
	all, err := RhythmStatuses(e.ctx, e.store, func(k string) []config.RepoRhythm { return e.others[k] }, e.clock.Now())
	if err != nil || len(all) != 1 || all[0].Kind != kind {
		e.t.Fatalf("statuses %+v, %v", all, err)
	}
	return all[0]
}

func jan(day, hour, minute int) time.Time {
	return time.Date(2030, 1, day, hour, minute, 0, 0, time.UTC)
}

func TestAnObservationOfADayStartsAtItsTimeOnEachDate(t *testing.T) {
	e := newLogRhythm(t, flow.KindObserve, daily)
	start := func(when time.Time, want int) {
		t.Helper()
		if want > 0 {
			e.to(when.Add(-time.Minute))
			e.session(false)
			if n := e.starts(flow.KindObserve, when.Add(-time.Second)); n != want-1 {
				t.Fatalf("%d observations before %s", n, when)
			}
		}
		if n := e.starts(flow.KindObserve, when); n != want {
			t.Fatalf("%d observations at %s, want %d", n, when, want)
		}
	}
	// A slow start: the dispatcher looks five hours late.
	e.to(jan(3, 1, 0))
	e.session(false)
	if n := e.starts(flow.KindObserve, jan(3, 7, 0)); n != 1 {
		t.Fatalf("%d observations after a late start", n)
	}
	e.finish(nothingSeen, 0.1)
	start(jan(4, 2, 0), 2)
	// Its session ends after the next midnight.
	e.to(jan(5, 1, 0))
	e.finish(nothingSeen, 0.1)
	start(jan(5, 2, 0), 3)
	e.finish(nothingSeen, 0.1)
	// By hand in the afternoon, a day after the last one.
	e.to(jan(6, 1, 0))
	start(jan(6, 2, 0), 4)
	e.finish(nothingSeen, 0.1)
	if _, err := e.observe(false, jan(6, 15, 0)); err == nil || !strings.Contains(err.Error(), "within the last day") {
		t.Fatalf("by hand within 24 hours of a start by rhythm: %v", err)
	}
	e.to(jan(7, 15, 0))
	if _, err := e.observe(false, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.finish(nothingSeen, 0.1)
	before := len(e.of(flow.KindObserve))
	start(jan(8, 2, 0), before+1)
}

func TestAStartOrSkipPastMidnightLeavesNoDateOut(t *testing.T) {
	late := config.Rhythm{EveryDays: 1, At: "23:30", TimeZone: "UTC"}
	for kind, result := range map[string]string{flow.KindObserve: nothingSeen, flow.KindLearn: nothingLearned} {
		t.Run(kind+"/start", func(t *testing.T) {
			e := newLogRhythm(t, kind, late)
			// The start that is due on 3 January happens on the 4th.
			e.to(jan(3, 23, 0))
			e.session(true)
			if n := e.starts(kind, jan(4, 0, 10)); n != 1 {
				t.Fatalf("%d tasks after a late start", n)
			}
			e.finish(result, 0.1)
			if got := e.statusOf(kind); !got.NextDue.Equal(jan(4, 23, 30)) {
				t.Errorf("status %+v", got)
			}
			e.session(true)
			if n := e.starts(kind, jan(4, 23, 30)); n != 2 {
				t.Fatalf("%d tasks on the 4th, want 2", n)
			}
		})
		t.Run(kind+"/skip", func(t *testing.T) {
			e := newLogRhythm(t, kind, late)
			if n := e.starts(kind, jan(4, 0, 10)); n != 0 {
				t.Fatalf("%d tasks", n)
			}
			if got := e.statusOf(kind); !got.NextDue.Equal(jan(4, 23, 30)) || got.Skipped == "" {
				t.Errorf("status %+v", got)
			}
			e.session(true)
			if n := e.starts(kind, jan(4, 23, 30)); n != 1 {
				t.Fatalf("%d tasks on the 4th, want 1", n)
			}
		})
	}
}

func TestARhythmOfADayKeepsItsTimeOverTheChangeToSummerTime(t *testing.T) {
	berlin := config.Rhythm{EveryDays: 1, At: "02:00", TimeZone: "Europe/Berlin"}
	e := newRhythmEnv(t)
	e.list = nil
	march := func(day, hour, minute int) time.Time { return time.Date(2030, 3, day, hour, minute, 0, 0, time.UTC) }
	e.to(march(29, 12, 0))
	e.others[flow.KindObserve] = []config.RepoRhythm{{Repo: repo, Rhythm: berlin}}
	e.react()
	// Summer time begins on 31 March 2030: 02:00 is skipped, so it is 03:00.
	for i, when := range []time.Time{march(30, 1, 0), march(31, 1, 0), march(32, 0, 0)} {
		e.to(when.Add(-time.Hour))
		e.session(false)
		if n := e.starts(flow.KindObserve, when.Add(-time.Second)); n != i {
			t.Fatalf("%d observations before %s", n, when)
		}
		if n := e.starts(flow.KindObserve, when); n != i+1 {
			t.Fatalf("%d observations at %s", n, when)
		}
		e.finish(nothingSeen, 0.1)
	}
}

func TestOneLogRhythmStartAfterTheDispatcherWasDown(t *testing.T) {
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
	opts.Repositories = func() ReactorRepositories { return rhythmRepos{fixedReactor{e.reactor}, &e.list, e.others} }
	r, err := NewReactor(opts)
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = r
}

func TestThePeriodOfAnObservation(t *testing.T) {
	const day = 24 * time.Hour
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	since := func(r config.Rhythm) time.Duration {
		t.Helper()
		got, err := ObserveSince(e.ctx, e.store, repo, r, e.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		return e.clock.Now().Sub(got)
	}
	week2 := config.Rhythm{EveryWeeks: 2, At: "02:00", TimeZone: "UTC"}
	for _, c := range []struct {
		rhythm config.Rhythm
		want   time.Duration
	}{{daily, day}, {week2, 14 * day}, {config.Rhythm{}, 7 * day}} {
		if got := since(c.rhythm); got != c.want {
			t.Errorf("without an earlier one, %+v: %s, want %s", c.rhythm, got, c.want)
		}
	}
	e.run(e.clock.Now(), nothingSeen, 0.1)
	e.clock.Advance(3 * day)
	if got := since(daily); got != 3*day {
		t.Errorf("after one of 3 days ago: %s", got)
	}
	// One that did not end done does not count.
	if _, err := e.observe(true, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.end(e.take(), protocol.OutcomeFailed)
	if got := since(daily); got != 3*day {
		t.Errorf("after a failed one: %s", got)
	}
	e.clock.Advance(7 * day)
	if got := since(daily); got != 7*day {
		t.Errorf("after one of 10 days ago: %s", got)
	}
	if got := since(week2); got != 10*day {
		t.Errorf("after one of 10 days ago, every 2 weeks: %s", got)
	}
}

func TestAStartByRhythmIsGivenThePeriodSinceTheLast(t *testing.T) {
	for kind, result := range map[string]string{flow.KindObserve: nothingSeen, flow.KindLearn: nothingLearned} {
		t.Run(kind, func(t *testing.T) {
			e := newLogRhythm(t, kind, daily)
			for day := 3; day <= 4; day++ {
				e.to(jan(day, 1, 0))
				e.session(true)
				e.starts(kind, jan(day, 2, 0))
				e.finish(result, 0.1)
			}
			want := "from 2030-01-03T02:00:00Z to 2030-01-04T02:00:00Z"
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kind' = $2 AND payload->>'input' LIKE '%' || $3 || '%'`,
				flow.EventTaskRequested, kind, want); n != 1 {
				t.Errorf("%d tasks were given %q", n, want)
			}
		})
	}
}

func TestALogRhythmStartsNothingWhileSomethingHoldsItBack(t *testing.T) {
	due := jan(3, 2, 0)
	pause := func(name string) func(e *rhythmEnv, kind string) {
		return func(e *rhythmEnv, kind string) {
			if _, _, err := e.store.Pause(e.ctx, name, "why", "owner"); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	byHand := func(e *rhythmEnv, kind string) {
		if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: kind, Repo: repo, Now: e.clock.Now}); err != nil {
			e.t.Fatal(err)
		}
		e.react()
	}
	cases := map[string]struct {
		kinds        []string
		code, reason string
		hold         func(e *rhythmEnv, kind string)
	}{
		"the instance is paused":   {nil, protocol.RhythmPaused, "the instance is paused", pause("")},
		"the repository is paused": {nil, protocol.RhythmPaused, "the repository is paused", pause(repo)},
		"one is open":              {nil, protocol.RhythmOpen, "still runs", byHand},
		"a limit of the task": {nil, protocol.RhythmCostLimit, "more than $5.00 a run", func(e *rhythmEnv, kind string) {
			byHand(e, kind)
			result := nothingSeen
			if kind == flow.KindLearn {
				result = nothingLearned
			}
			e.finish(result, 6)
		}},
		"the cost limit of the day": {nil, protocol.RhythmDailyLimit, "cost limit of the day", func(e *rhythmEnv, kind string) {
			// Spent by a task of the other kind, which moves no start of this one.
			other, result := flow.KindLearn, nothingLearned
			if kind == flow.KindLearn {
				other, result = flow.KindObserve, nothingSeen
			}
			byHand(e, other)
			e.finish(result, 2)
			e.setLimit(1)
		}},
		"open proposals": {[]string{flow.KindObserve}, protocol.RhythmProposals, "proposals are open", func(e *rhythmEnv, kind string) {
			for n := range maxOpenProposals {
				payload := fmt.Sprintf(`{"repo":%q,"issue":%d,"entry":"e%d"}`, repo, n+1, n)
				if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
					Source: store.SourceDispatcher, Key: fmt.Sprint("p", n), Type: EventProposalWritten, Payload: json.RawMessage(payload),
				}); err != nil {
					e.t.Fatal(err)
				}
			}
		}},
	}
	for name, test := range cases {
		kinds := test.kinds
		if kinds == nil {
			kinds = []string{flow.KindObserve, flow.KindLearn}
		}
		for _, kind := range kinds {
			t.Run(name+"/"+kind, func(t *testing.T) {
				e := newLogRhythm(t, kind, daily)
				e.session(true)
				// The day of the cost limit is that of the start.
				e.to(due.Add(-time.Hour))
				test.hold(e, kind)
				// A task that ran before moves the start to the next date.
				due := daily.First(due)
				if st := e.statusOf(kind); st.NextDue.After(due) {
					due = st.NextDue
					e.to(due.Add(-time.Minute))
					e.session(true)
				}
				before := len(e.of(kind))
				for i := range 3 {
					if n := e.starts(kind, due.Add(time.Duration(i)*time.Minute)); n != before {
						t.Fatalf("%d tasks, %d before", n, before)
					}
				}
				if n := e.notes(test.code); n != 1 {
					t.Errorf("the reason is recorded %d times", n)
				}
				if got := e.statusOf(kind); got.Code != test.code || !strings.Contains(got.Reason, test.reason) || got.EveryDays != 1 {
					t.Errorf("status %+v", got)
				}
			})
		}
	}
}

func TestALogRhythmSkipsAPeriodInWhichNothingHappened(t *testing.T) {
	for _, c := range []struct {
		kind, reason string
		// idle is what happens in a period that is skipped.
		idle func(e *rhythmEnv)
	}{
		{flow.KindObserve, "no session of an issue ended since", func(*rhythmEnv) {}},
		{flow.KindLearn, "no review had a finding since", func(e *rhythmEnv) { e.session(false) }},
	} {
		t.Run(c.kind, func(t *testing.T) {
			e := newLogRhythm(t, c.kind, daily)
			e.to(jan(3, 1, 0))
			c.idle(e)
			for i := range 3 {
				if n := e.starts(c.kind, jan(3, 2, i)); n != 0 {
					t.Fatalf("%d tasks", n)
				}
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type = 'rhythm.noted' AND payload->>'note' = 'skipped'`); n != 1 {
				t.Errorf("the skip is recorded %d times", n)
			}
			got := e.statusOf(c.kind)
			if !got.NextDue.Equal(jan(4, 2, 0)) || !strings.Contains(got.Skipped, c.reason) {
				t.Errorf("status %+v", got)
			}
			e.to(jan(4, 1, 0))
			e.session(true)
			if n := e.starts(c.kind, jan(4, 2, 0)); n != 1 {
				t.Fatalf("%d tasks once something happened", n)
			}
		})
	}
}

func TestALearnTaskHasCostLimits(t *testing.T) {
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
	if err := RecordCostLimits(e.ctx, e.store, flow.KindLearn, CostLimits{RunCostUSD: 10, WeekCostUSD: 4}); err != nil {
		t.Fatal(err)
	}
	if err := start(false); err == nil || !strings.Contains(err.Error(), "the last 7 days") {
		t.Fatalf("after an expensive week: %v", err)
	}
	if err := start(true); err != nil {
		t.Fatal(err)
	}
}
