package dispatcher

import (
	"errors"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

var feature = store.ItemRef{Repo: repo, Number: 5}

type labelEnv struct {
	*breakdownEnv
	noLabel bool
}

type labelSwitches struct {
	ReactorRepositories
	e *labelEnv
}

func (s labelSwitches) BreakdownLabel(string) string {
	if s.e.noLabel || !s.e.switchedOn {
		return ""
	}
	return "partition:breakdown"
}

func newLabelEnv(t *testing.T) *labelEnv {
	t.Helper()
	e := &labelEnv{breakdownEnv: newBreakdownEnv(t)}
	e.routineOpts.Breakdowns = e.tracker
	e.newRoutines()
	current := e.reactor.repositories.current
	e.reactor.repositories.current = func() ReactorRepositories { return labelSwitches{current(), e} }
	return e
}

func (e *labelEnv) labeled(event int64) {
	e.t.Helper()
	if err := e.tracker.RequestBreakdown(e.ctx, feature, event); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func (e *labelEnv) tasks() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = 'breakdown'`)
}

func (e *labelEnv) removals() int {
	e.t.Helper()
	n := 0
	for _, w := range e.tracker.Writes() {
		if w.Kind != fake.WriteUnbreak {
			continue
		}
		if w.Item != feature || w.Text != "partition:breakdown" {
			e.t.Errorf("write %+v", w)
		}
		n++
	}
	return n
}

// succeed runs the session and the check of a breakdown and writes its issues.
func (e *labelEnv) succeed() {
	e.t.Helper()
	e.finish(e.take(), twoIssues(e.t))
	e.react()
	e.finish(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[]}`)
	for range 3 {
		e.react()
	}
}

func (e *labelEnv) want(tasks, removals int) {
	e.t.Helper()
	if e.tasks() != tasks || e.removals() != removals {
		e.t.Errorf("%d tasks and %d removals, want %d and %d", e.tasks(), e.removals(), tasks, removals)
	}
}

func TestTheBreakdownLabelStartsOneTaskAndLeavesAfterItsIssues(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.labeled(1)
	e.labeled(1)
	e.want(1, 0)
	// A second label while the task runs changes nothing.
	e.labeled(2)
	e.want(1, 0)
	e.succeed()
	if len(e.to.Parts) != 2 {
		t.Errorf("parts %v", e.to.Parts)
	}
	e.want(1, 1)
	e.noJob()
	// After it was removed, a new label starts a new task.
	e.labeled(3)
	e.want(2, 1)
}

func TestTheBreakdownLabelStaysUntilTheIssuesAreWritten(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.to.Fail = func() error { return errors.New("down") }
	e.labeled(1)
	e.succeed()
	e.want(1, 0)
	e.labeled(2)
	e.want(1, 0)
	e.to.Fail = nil
	e.later()
	e.later()
	e.want(1, 1)
}

// The removal of the label still waits when a new label starts its own task:
// that label is left to it.
func TestAWaitingRemovalLeavesTheLabelOfANewerTask(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.labeled(1)
	e.finish(e.take(), twoIssues(t))
	e.react()
	e.finish(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[]}`)
	e.tracker.Fail(errors.New("down"))
	for range 3 {
		e.react()
	}
	e.want(1, 0)
	e.tracker.Fail(nil)
	e.labeled(2)
	e.end(e.take(), protocol.OutcomeFailed)
	e.later()
	e.want(2, 0)
}

// The removal of the label still waits when a new label is held back by a
// pause: that label is left to start its task after the pause.
func TestAWaitingRemovalLeavesTheLabelThatAPauseHoldsBack(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.labeled(1)
	e.finish(e.take(), twoIssues(t))
	e.react()
	e.finish(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[]}`)
	e.tracker.Fail(errors.New("down"))
	for range 3 {
		e.react()
	}
	e.want(1, 0)
	if _, _, err := e.store.Pause(e.ctx, repo, "quiet", "owner"); err != nil {
		t.Fatal(err)
	}
	e.tracker.Fail(nil)
	e.labeled(2)
	e.later()
	e.want(1, 0)
	if _, _, err := e.store.Unpause(e.ctx, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.want(2, 0)
}

func TestASkippedWriteOfABreakdownKeepsItsLabel(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.labeled(1)
	e.to.Issues[feature.Number] = events.RefinedIssue{Open: false}
	e.succeed()
	e.later()
	if got := e.count(`SELECT count(*) FROM events WHERE type = 'breakdown.issues_skipped'`); got != 1 {
		t.Fatalf("%d skipped writes", got)
	}
	e.want(1, 0)
}

func TestAFailedBreakdownKeepsItsLabel(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.labeled(1)
	e.end(e.take(), protocol.OutcomeFailed)
	for range 2 {
		e.react()
	}
	if got := e.tasks(); got != 1 || e.removals() != 0 {
		t.Errorf("%d tasks, %d removals", got, e.removals())
	}
	e.labeled(2)
	e.want(2, 0)
}

func TestWithBreakdownIssuesOffTheLabelDoesNothing(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.switchedOn = false
	e.labeled(1)
	e.want(0, 0)
	e.noJob()
}

func TestWhatHoldsABreakdownBackLetsItStartLater(t *testing.T) {
	t.Parallel()
	pause := func(e *labelEnv, on bool) {
		var err error
		if on {
			_, _, err = e.store.Pause(e.ctx, repo, "quiet", "owner")
		} else {
			_, _, err = e.store.Unpause(e.ctx, repo, "owner")
		}
		if err != nil {
			e.t.Fatal(err)
		}
	}
	// A run by command that cost more than the runs of 7 days may.
	limit := func(e *labelEnv, on bool) {
		week := 100.0
		if on {
			week = 20
			if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindBreakdown, Repo: repo, Input: "x", AllowCost: true}); err != nil {
				e.t.Fatal(err)
			}
			e.react()
			e.spend(e.take(), twoIssues(e.t), 30)
			e.react()
			e.spend(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[]}`, 0)
			e.react()
		}
		if err := setCostLimits(e.ctx, e.store, flow.KindBreakdown, CostLimits{RunCostUSD: 40, WeekCostUSD: week}); err != nil {
			e.t.Fatal(err)
		}
	}
	for name, hold := range map[string]func(*labelEnv, bool){
		"pause":                    pause,
		"a repository that is off": func(e *labelEnv, on bool) { e.off = on },
		"cost limit":               limit,
	} {
		t.Run(name, func(t *testing.T) {
			for _, gone := range []bool{false, true} {
				e := newLabelEnv(t)
				hold(e, true)
				before := e.tasks()
				e.labeled(1)
				e.react()
				e.want(before, 0)
				if gone {
					e.tracker.Unasked(feature)
				}
				hold(e, false)
				e.react()
				e.react()
				if want := before + map[bool]int{false: 1, true: 0}[gone]; e.tasks() != want {
					t.Errorf("label gone %t: %d tasks, want %d", gone, e.tasks(), want)
				}
			}
		})
	}
}

// A stop between the start of a task and its record starts no second one.
func TestAStartedBreakdownWithoutARecordIsNotStartedAgain(t *testing.T) {
	t.Parallel()
	e := newLabelEnv(t)
	e.routineOpts.Breakdowns = nil
	e.newRoutines()
	e.labeled(1)
	requests, err := readBreakdownLog(e.ctx, e.store)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindBreakdown, Repo: repo, Cause: requests.requests[0].Key, AllowCost: true,
		Input: "x",
	}); err != nil {
		t.Fatal(err)
	}
	e.routineOpts.Breakdowns = e.tracker
	e.newRoutines()
	e.react()
	e.react()
	e.want(1, 0)
	log, err := readBreakdownLog(e.ctx, e.store)
	if err != nil || len(log.started) != 1 {
		t.Errorf("%d started, %v", len(log.started), err)
	}
}
