package dispatcher

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/train"
)

func TestWhatHappenedToAPullRequestSinceItGotOn(t *testing.T) {
	t.Parallel()
	state := func(state, base, head string) events.PullState {
		return events.PullState{State: state, BaseRef: base, Head: head}
	}
	for name, c := range map[string]struct {
		state events.PullState
		want  carChange
	}{
		"nothing":                       {state(events.StateOpen, "main", headA), carSame},
		"a host that names no base":     {state(events.StateOpen, "", headA), carSame},
		"merged":                        {state(events.StateMerged, "main", headA), carEnded},
		"closed, whatever else":         {state(events.StateClosed, "other", headB), carEnded},
		"another base, before its head": {state(events.StateOpen, "other", headB), carRetargeted},
		"another head":                  {state(events.StateOpen, "main", headB), carHeadChanged},
	} {
		if got := changeOf(c.state, "main", headA); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestWhatFollowsFromTheTryOfAMerge(t *testing.T) {
	t.Parallel()
	refused := func(reason string) flow.MergeOutcome { return flow.MergeOutcome{Reason: reason} }
	for name, c := range map[string]struct {
		answer mergeAnswer
		tries  int
		want   mergeNext
		why    string
	}{
		"done":                       {mergeAnswer{typ: flow.EventMergeDone}, 0, mergeIsDone, ""},
		"done after two failures":    {mergeAnswer{typ: flow.EventMergeDone}, 2, mergeIsDone, ""},
		"no outcome, as in a pause":  {mergeAnswer{}, 2, mergeOpen, ""},
		"the first failure":          {mergeAnswer{typ: flow.EventMergeFailed, outcome: flow.MergeOutcome{Error: "down"}}, 0, mergeAgain, "down"},
		"the second failure":         {mergeAnswer{typ: flow.EventMergeFailed, outcome: flow.MergeOutcome{Error: "down"}}, 1, mergeAgain, "down"},
		"the third failure":          {mergeAnswer{typ: flow.EventMergeFailed, outcome: flow.MergeOutcome{Error: "down"}}, 2, mergeRefused, "down"},
		"refused is not tried again": {mergeAnswer{typ: flow.EventMergeRefused, outcome: refused(flow.RefusedDraft)}, 0, mergeRefused, "draft"},
		"another head":               {mergeAnswer{typ: flow.EventMergeRefused, outcome: refused(flow.RefusedHeadChanged)}, 0, mergeOffHead, "head_changed"},
		"a base that moved":          {mergeAnswer{movedTo: headB}, 0, mergeOffBase, ""},
		"another base":               {mergeAnswer{otherBase: "other"}, 0, mergeOffTarget, ""},
	} {
		if got := c.answer.next(c.tries); got != c.want || c.answer.why() != c.why {
			t.Errorf("%s: %d %q, want %d %q", name, got, c.answer.why(), c.want, c.why)
		}
	}
}

func TestTheOutcomeOfAPullRequestThatIsOff(t *testing.T) {
	t.Parallel()
	d := &trainData{State: train.State{Base: "main"}, First: 12, RunTrain: 3, RunURL: "https://ci/3"}
	run := &flow.TrainRun{URL: "https://ci/3"}
	green := events.PullState{BaseChecks: events.ConclusionSuccess}
	red := events.PullState{BaseChecks: events.ConclusionFailure, BaseFailedChecks: []string{"go"}}
	for name, c := range map[string]struct {
		code  train.Code
		pull  int
		state events.PullState
		want  flow.MergeOutcome
	}{
		"withdrawn":    {train.CodeWithdrawn, 13, green, flow.MergeOutcome{Reason: "withdrawn"}},
		"another head": {train.CodeHeadChanged, 13, green, flow.MergeOutcome{Reason: "head_changed"}},
		"red": {train.CodeRed, 13, green, flow.MergeOutcome{Reason: "checks_failed", Error: "why",
			FailedChecks: []string{"verify"}, BaseChecks: "success", TrainRun: run}},
		"red on a red base": {train.CodeRed, 13, red, flow.MergeOutcome{Reason: "checks_failed", Error: "why",
			BaseChecks: "failure", BaseFailedChecks: []string{"go"}, TrainRun: run}},
		"a conflict with the base":       {train.CodeConflict, 13, events.PullState{Mergeable: events.Conflicting}, flow.MergeOutcome{Reason: "conflict"}},
		"a conflict of the first":        {train.CodeConflict, 12, green, flow.MergeOutcome{Reason: "conflict"}},
		"a conflict with one before it":  {train.CodeConflict, 13, green, flow.MergeOutcome{}},
		"refused, which has its outcome": {train.CodeRefused, 13, green, flow.MergeOutcome{}},
	} {
		c.want.Request, c.want.Pull, c.want.Head, c.want.BaseRef = 5, c.pull, headB, "main"
		q := train.Decision{Train: 3, Code: c.code, Pull: c.pull, Head: headB, Reason: "why", Checks: []string{"verify"}}
		if got := d.outcomeOf(q, trainCar{Request: mergeRequest{Request: 5}}, c.state); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n%+v, want\n%+v", name, got, c.want)
		}
	}
}

// Only the last commit of a train is judged by its own checks.
func TestTheEndOfATrain(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		code     train.Code
		base     string
		mismatch bool
		event    string
		steps    []string
	}{
		"all merged":                      {train.CodeMerged, "tree", false, "train.merged [12 13]", []string{"a"}},
		"all merged, with another tree":   {train.CodeMerged, "else", true, "train.failed [] mismatch", []string{"a"}},
		"dropped before its end":          {train.CodeBaseMoved, "else", false, "", []string{"a", "b"}},
		"dropped, but at the tested tree": {train.CodeRefused, "tree", false, "", []string{"a"}},
	} {
		d := &trainData{Last: "b", Merged: []int{12, 13}, Steps: []string{"a", "b"}}
		mismatch := d.ended(train.Decision{Train: 1, Code: c.code}, c.base, "tree")
		event := ""
		for _, n := range d.news {
			event = fmt.Sprint(n.typ, " ", n.payload.Pulls)
			if n.payload.Mismatch {
				event += " mismatch"
			}
		}
		if mismatch != c.mismatch || event != c.event || !slices.Equal(d.Steps, c.steps) {
			t.Errorf("%s: %t, %q, steps %v; want %t, %q, %v", name, mismatch, event, d.Steps, c.mismatch, c.event, c.steps)
		}
	}
}

// The pull request whose merge is under way is left to that merge.
func TestWhichPullRequestsAreWatched(t *testing.T) {
	t.Parallel()
	car := func(pull int) train.Car { return train.Car{Pull: pull} }
	groups := [][]train.Car{{car(12), car(13)}, {car(14)}}
	for phase, want := range map[string][]int{
		train.PhaseBuilding: {15, 12, 13, 14}, train.PhaseTesting: {15, 12, 13, 14}, train.PhaseMerging: {15, 13, 14}, "": {15},
	} {
		d := &trainData{State: train.State{Waiting: []train.Car{car(15)}}}
		if phase != "" {
			d.State.Train = &train.Train{Phase: phase, Groups: groups}
		}
		var got []int
		for _, c := range d.watched() {
			got = append(got, c.Pull)
		}
		if !slices.Equal(got, want) {
			t.Errorf("in phase %q: %v, want %v", phase, got, want)
		}
	}
}

func TestTheLaterOfTwoRequestsStays(t *testing.T) {
	t.Parallel()
	first, second := trainCar{Key: "1", Request: mergeRequest{Request: 1}}, trainCar{Key: "2", Request: mergeRequest{Request: 2}}
	for _, c := range [][2]trainCar{{first, second}, {second, first}} {
		if later, older := laterRequest(c[0], c[1]); later.Key != "2" || older.Key != "1" {
			t.Errorf("%s stays instead of %s", later.Key, older.Key)
		}
	}
}
