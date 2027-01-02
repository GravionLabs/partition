package dispatcher

import (
	"reflect"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheTasksOfARedBase(t *testing.T) {
	t.Parallel()
	red, green := store.Event{Type: events.BaseRed}, store.Event{Type: events.BaseGreen}
	current, before, byPerson := store.ItemRef{Number: 1}, store.ItemRef{Number: 2}, store.ItemRef{Number: 3}
	open := []store.OpenTask{
		{Ref: current, Cause: repo + "#0/base.red/new"}, {Ref: before, Cause: repo + "#0/base.red/old"}, {Ref: byPerson, Cause: "person"},
	}
	for name, tt := range map[string]struct {
		last      store.Event
		accepting bool
		current   store.ItemRef
		starts    bool
		over      []store.ItemRef
	}{
		"red":                             {red, true, current, true, []store.ItemRef{before}},
		"red where nothing is accepted":   {red, false, store.ItemRef{}, false, nil},
		"green":                           {green, true, store.ItemRef{}, false, []store.ItemRef{current, before}},
		"green where nothing is accepted": {green, false, store.ItemRef{}, false, []store.ItemRef{current, before}},
		"never read":                      {store.Event{}, true, store.ItemRef{}, false, []store.ItemRef{current, before}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := startsRedTask(tt.last, tt.accepting); got != tt.starts {
				t.Errorf("starts %t, want %t", got, tt.starts)
			}
			if got := redTasksOver(open, tt.last, tt.accepting, tt.current); !slices.Equal(got, tt.over) {
				t.Errorf("over %v, want %v", got, tt.over)
			}
		})
	}
}

func TestTheNextStepOfTheRepairOfARedBase(t *testing.T) {
	t.Parallel()
	red, green := store.Event{Type: events.BaseRed, Key: "now"}, store.Event{Type: events.BaseGreen, Key: "green"}
	repair := func(phase string, issue int) events.RedRepair { return events.RedRepair{Phase: phase, Issue: issue} }
	released, old := redRepairRecord{RedRepair: repair("now", 2)}, redRepairRecord{RedRepair: repair("old", 1)}
	withdrawn := redRepairRecord{RedRepair: repair("now", 2), withdrawn: true}
	proposed := redRepairRecord{RedRepair: events.RedRepair{Phase: "now", Issue: 2, Proposed: true}}
	oldWithdrawn := redRepairRecord{RedRepair: repair("old", 1), withdrawn: true}
	oldProposed := redRepairRecord{RedRepair: events.RedRepair{Phase: "old", Issue: 1, Proposed: true}}
	for name, tt := range map[string]struct {
		last      store.Event
		accepting bool
		records   []redRepairRecord
		want      redRepairNext
	}{
		"red without an issue":             {red, true, nil, redRepairNext{write: true}},
		"red where nothing is accepted":    {red, false, nil, redRepairNext{}},
		"red with an issue":                {red, true, []redRepairRecord{released}, redRepairNext{release: &released.RedRepair}},
		"an issue, nothing is accepted":    {red, false, []redRepairRecord{released}, redRepairNext{}},
		"red with a proposal":              {red, true, []redRepairRecord{proposed}, redRepairNext{}},
		"red with an issue taken back":     {red, true, []redRepairRecord{withdrawn}, redRepairNext{}},
		"red again after another phase":    {red, true, []redRepairRecord{old}, redRepairNext{over: []events.RedRepair{old.RedRepair}, write: true}},
		"green again":                      {green, true, []redRepairRecord{released}, redRepairNext{over: []events.RedRepair{released.RedRepair}}},
		"green again, nothing is accepted": {green, false, []redRepairRecord{released}, redRepairNext{over: []events.RedRepair{released.RedRepair}}},
		"green, nothing to take back":      {green, true, []redRepairRecord{oldWithdrawn, oldProposed}, redRepairNext{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := nextRedRepair(tt.last, tt.accepting, tt.records); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("next %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTheChecksARepairIsFor(t *testing.T) {
	t.Parallel()
	failed := []events.FailedCheck{{Name: "test"}, {Name: "browser"}}
	for name, tt := range map[string]struct {
		cause string
		flaky map[string]bool
		want  []events.FailedCheck
	}{
		"a merge":                   {"merge", nil, failed},
		"no cause":                  {"", nil, failed},
		"a flaky check":             {"flaky", nil, nil},
		"a broken runner":           {"runner", nil, nil},
		"one check known as flaky":  {"merge", map[string]bool{"browser": true}, failed[:1]},
		"all checks known as flaky": {"merge", map[string]bool{"browser": true, "test": true}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := checksToRepair(tt.cause, failed, tt.flaky); !slices.Equal(got, tt.want) {
				t.Errorf("checks %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTheNextStepOfAConflict(t *testing.T) {
	t.Parallel()
	const same, other, clean = "3/head/base", "3/before/base", 10
	task := func(cause, step string, sessions int, requested int64) store.CauseTask {
		return store.CauseTask{Cause: cause, Step: step, Sessions: sessions, Requested: requested}
	}
	for name, tt := range map[string]struct {
		tasks []store.CauseTask
		want  syncStep
		used  int
	}{
		"no task yet":                       {nil, syncStart, 0},
		"a task goes on":                    {[]store.CauseTask{task(other, flow.KindSync, 1, 11)}, syncNothing, 1},
		"these heads were done":             {[]store.CauseTask{task(same, flow.StepDone, 1, 11)}, syncNothing, 1},
		"these heads were done, used up":    {[]store.CauseTask{task(same, flow.StepDone, 2, 11)}, syncNothing, 2},
		"these heads failed":                {[]store.CauseTask{task(same, flow.StepFailed, 1, 11)}, syncNothing, 1},
		"these heads failed, used up":       {[]store.CauseTask{task(same, flow.StepFailed, 2, 11)}, syncStop, 2},
		"other heads were done":             {[]store.CauseTask{task(other, flow.StepDone, 1, 11)}, syncStart, 1},
		"other heads were done, used up":    {[]store.CauseTask{task(other, flow.StepDone, 2, 11)}, syncStop, 2},
		"sessions before it was clean last": {[]store.CauseTask{task(other, flow.StepDone, 2, 9)}, syncStart, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			use := syncUseOf(&syncState{release: events.ReleasePull{Pull: 3, Head: "head", Base: "base"}, clean: clean}, tt.tasks)
			if got := use.next(2); got != tt.want || use.used != tt.used || use.cause != same {
				t.Errorf("step %d with %+v, want %d with %d sessions", got, use, tt.want, tt.used)
			}
		})
	}
}

func TestTheNextWriteOfAReplayRun(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		item             store.ReplayItem
		recorded, marked bool
		want             replayWrite
	}{
		"nothing is written":      {store.ReplayItem{}, false, false, replayWriteBranch},
		"an issue and no branch":  {store.ReplayItem{Issue: 7}, false, false, replayWriteBranch},
		"the branch":              {store.ReplayItem{Branched: true}, false, false, replayWriteIssue},
		"the issue":               {store.ReplayItem{Branched: true, Issue: 7}, false, false, replayWriteRelease},
		"the release is recorded": {store.ReplayItem{Branched: true, Issue: 7}, true, false, replayNothing},
		"the release is written":  {store.ReplayItem{Branched: true, Issue: 7}, false, true, replayNothing},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := nextReplayWrite(tt.item, tt.recorded, tt.marked); got != tt.want {
				t.Errorf("write %d, want %d", got, tt.want)
			}
		})
	}
}
