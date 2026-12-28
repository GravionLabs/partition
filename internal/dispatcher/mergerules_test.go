package dispatcher

import (
	"encoding/json"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestWhenAnIssueCountsAsTakenBack(t *testing.T) {
	t.Parallel()
	issue := store.Item{Ref: ref(7), FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerge}
	gone, ended := issue, issue
	gone.FlowVersion = 1
	ended.FlowVersion, ended.Step = 1, flow.StepMerged
	none := issue
	none.FlowName = "none"
	task := store.Item{Ref: store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}, FlowName: "sync", FlowVersion: 2, Step: flow.StepMerge}
	withdrawn := store.Event{Source: events.SourceGitHub, Type: events.ItemWithdrawn}
	accepted := store.Event{Source: events.SourceGitHub, Type: events.ItemAccepted}
	forged := store.Event{Source: store.SourceDispatcher, Type: events.ItemWithdrawn}
	dropped := store.Event{Source: store.SourceDispatcher, Type: flow.EventTaskDropped}
	for name, c := range map[string]struct {
		item  store.Item
		after []store.Event
		want  bool
	}{
		"nothing since":                   {issue, nil, false},
		"withdrawn":                       {issue, []store.Event{withdrawn}, true},
		"withdrawn and accepted again":    {issue, []store.Event{withdrawn, accepted}, true},
		"accepted anew":                   {issue, []store.Event{accepted}, false},
		"withdrawn by another source":     {issue, []store.Event{forged}, false},
		"open on a version that is gone":  {gone, nil, true},
		"ended on a version that is gone": {ended, nil, false},
		"a flow that does not follow it":  {none, []store.Event{withdrawn}, false},
		"a dropped task":                  {task, []store.Event{dropped}, true},
		"a task is not withdrawn":         {task, []store.Event{withdrawn}, false},
		"an issue is not dropped":         {issue, []store.Event{dropped}, false},
	} {
		if got := withdrawnAfter(flow.Builtin(), c.item, c.after); got != c.want {
			t.Errorf("%s: %t, want %t", name, got, c.want)
		}
	}
}

func TestWhichMergeClosesTheIssue(t *testing.T) {
	t.Parallel()
	by := func(source, typ, payload string) *store.Event {
		return &store.Event{Position: 9, Source: source, Type: typ, Payload: json.RawMessage(payload)}
	}
	hand := func(payload string) *store.Event { return by("github", events.PullMerged, payload) }
	for name, c := range map[string]struct {
		step, state string
		ev          *store.Event
		want        int
	}{
		"by a person":                  {flow.StepMerge, `{"pull":12}`, hand(`{"pull":12,"base_ref":"main"}`), 12},
		"by the dispatcher":            {flow.StepMerge, `{"pull":12}`, by("dispatcher", flow.EventMergeDone, `{"pull":12}`), 12},
		"no state yet":                 {flow.StepImplement, ``, hand(`{"pull":12}`), 12},
		"into another branch":          {flow.StepMerge, `{"pull":12}`, hand(`{"pull":12,"base_ref":"other"}`), 0},
		"of another pull request":      {flow.StepMerge, `{"pull":13}`, hand(`{"pull":12}`), 0},
		"of another than was opened":   {flow.StepImplement, `{"opened":{"pull":13}}`, hand(`{"pull":12}`), 0},
		"of another during a handover": {flow.StepHandover, `{"pull":13}`, hand(`{"pull":12}`), 12},
		"an outcome from outside":      {flow.StepMerge, `{"pull":12}`, by("github", flow.EventMergeDone, `{"pull":12}`), 0},
		"another event":                {flow.StepMerge, `{"pull":12}`, by("github", events.PullClosed, `{"pull":12}`), 0},
	} {
		before := store.Item{Ref: ref(7), Step: c.step, State: json.RawMessage(c.state)}
		if got, err := pullToClose(before, flow.Policy{Base: "main"}, c.ev); err != nil || got != c.want {
			t.Errorf("%s: %d, %v; want %d", name, got, err, c.want)
		}
	}
	if _, err := pullToClose(store.Item{}, flow.Policy{}, hand(`[]`)); err == nil {
		t.Error("an event that cannot be read was taken")
	}
}

func TestAMergeClosesTheIssueOnceAndOnlyWhileItIsAccepted(t *testing.T) {
	t.Parallel()
	events12 := map[string]store.Event{
		"accepted":  {Source: "github", Type: events.ItemAccepted},
		"withdrawn": {Source: "github", Type: events.ItemWithdrawn},
		"merged":    {Source: "github", Type: events.PullMerged, Payload: json.RawMessage(`{"pull":12}`)},
		"other":     {Source: "github", Type: events.PullMerged, Payload: json.RawMessage(`{"pull":13}`)},
		"done":      {Source: "dispatcher", Type: flow.EventMergeDone, Payload: json.RawMessage(`{"pull":12}`)},
		"reverted":  {Source: "dispatcher", Type: events.ItemReverted, Payload: json.RawMessage(`{"pull":12}`)},
	}
	// The last of before is the merge that is looked at.
	for _, c := range []struct {
		before, after []string
		want          bool
	}{
		{[]string{"accepted", "merged"}, nil, true},
		{[]string{"accepted", "done"}, []string{"merged"}, true},
		{[]string{"accepted", "done", "merged"}, nil, false},
		{[]string{"accepted", "other", "merged"}, nil, true},
		{[]string{"merged"}, []string{"accepted"}, false},
		{[]string{"accepted", "withdrawn", "merged"}, nil, false},
		{[]string{"accepted", "withdrawn", "accepted", "merged"}, nil, true},
		{[]string{"accepted", "merged"}, []string{"reverted"}, false},
	} {
		var all []store.Event
		for i, name := range append(append([]string{}, c.before...), c.after...) {
			ev := events12[name]
			ev.Position = int64(i + 1)
			all = append(all, ev)
		}
		if got, err := closesIssue(all, 12, int64(len(c.before))); err != nil || got != c.want {
			t.Errorf("%v then %v: %t, %v; want %t", c.before, c.after, got, err, c.want)
		}
	}
}

func TestTheDeletionOfTheBranchOfAMergedPullRequest(t *testing.T) {
	t.Parallel()
	w, ok, err := branchDeletion(ref(7), &store.Event{Payload: json.RawMessage(`{"pull":12}`)})
	if err != nil || !ok || w.ID != "write/GravionLabs/partition#7/delete_branch/12" || w.Action.Pull != 12 {
		t.Errorf("write %+v, %t, %v", w, ok, err)
	}
	if _, ok, err := branchDeletion(ref(7), &store.Event{Payload: json.RawMessage(`{}`)}); ok || err != nil {
		t.Errorf("a write without a pull request: %t, %v", ok, err)
	}
}

func TestWhatAReplayRunForbidsToMerge(t *testing.T) {
	t.Parallel()
	open := events.PullState{State: events.StateOpen, BaseRef: "partition/replay-1"}
	elsewhere, merged := open, open
	elsewhere.BaseRef, merged.State = "main", events.StateMerged
	for name, c := range map[string]struct {
		branch string
		marked bool
		state  events.PullState
		want   string
	}{
		"an item of no run":        {"", false, elsewhere, ""},
		"into its branch":          {"partition/replay-1", true, open, ""},
		"into another branch":      {"partition/replay-1", true, elsewhere, "a pull request of a replay run is merged into partition/replay-1 only"},
		"no sandbox any more":      {"partition/replay-1", false, open, store.ReplayNoSandbox},
		"merged before that ended": {"partition/replay-1", false, merged, ""},
	} {
		if got := againstReplay(c.branch, c.marked, c.state); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
