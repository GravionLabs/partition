package dispatcher

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// waiting brings item number to the merge step with an approved headA whose
// checks still run.
func (e *reactEnv) waiting(number, pull int, files ...string) {
	e.t.Helper()
	if err := e.tracker.AcceptTouching(e.ctx, ref(number)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	job := e.take()
	if err := e.host.Push(e.ctx, ref(number), pull, headA, "agent/"+strconv.Itoa(number)+"-delivery"); err != nil {
		e.t.Fatal(err)
	}
	if err := e.host.SetFiles(repo, pull, files...); err != nil {
		e.t.Fatal(err)
	}
	e.finish(job, `{"number":`+strconv.Itoa(pull)+`,"head_commit":"`+headA+`"}`)
	e.react()
	e.approve(e.take(), headA)
	if step := e.itemState(number).Step; step != flow.StepMerge {
		e.t.Fatalf("item %d in step %s, want merge", number, step)
	}
}

// mergedByHand is what the reader appends for a pull request of no item that a
// person merged.
func (e *reactEnv) mergedByHand(pull int, base string) {
	e.t.Helper()
	body, err := json.Marshal(events.Pull{Pull: pull, BaseRef: base})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.MergedKey(repo, pull), Type: events.PullMerged, Payload: body,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) deadline(number int) time.Time {
	e.t.Helper()
	var st struct {
		Deadline time.Time `json:"deadline"`
	}
	if err := json.Unmarshal(e.itemState(number).State, &st); err != nil {
		e.t.Fatal(err)
	}
	return st.Deadline
}

func TestAMergeByAnotherHandReadsEveryWaitingItemAndSolvesItsConflict(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.moreSlots()
	e.waiting(7, 12)
	e.waiting(8, 13)
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	reads, deadline := e.host.Reads(), e.deadline(8)
	e.clock.Advance(10 * time.Minute)
	e.mergedByHand(99, "main")
	e.react()
	e.react()
	if got := e.host.Reads() - reads; got != 2 {
		t.Errorf("%d reads, want one for each waiting item", got)
	}
	solve := e.take()
	if solve.Session.Role != "fix" || e.itemState(7).Step != flow.StepFix || e.events(flow.EventConflictSession) != 1 ||
		e.itemState(7).SessionsUsed != 1 {
		t.Fatalf("session %+v, item %+v, %d conflict events", solve.Session, e.itemState(7), e.events(flow.EventConflictSession))
	}
	// Item 8 has no conflict: nothing changes for it.
	e.none()
	if e.itemState(8).Step != flow.StepMerge || !e.deadline(8).Equal(deadline) || e.itemState(8).SessionsUsed != 1 {
		t.Errorf("item 8: %+v, deadline %v, was %v", e.itemState(8), e.deadline(8), deadline)
	}
	// The checks of the old head end later.
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionFailure); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.react()
	e.none()
	if e.itemState(7).Step != flow.StepFix || e.events(flow.EventConflictSession) != 1 || len(e.host.Merges()) != 0 {
		t.Errorf("after the checks: %+v, %d conflict events, %+v", e.itemState(7), e.events(flow.EventConflictSession), e.host.Merges())
	}
	// The deadline of item 8 still holds.
	e.clock.Advance(50 * time.Minute)
	e.react()
	e.react()
	if step := e.itemState(8).Step; step == flow.StepMerge {
		t.Errorf("item 8 still in %s after its old deadline", step)
	}
}

// baseBench is a store with the item 7 in the merge step, which asked for its
// merge.
func baseBench(t *testing.T) (*memoryStore, func() string) {
	t.Helper()
	m := newMemoryStore(t)
	m.items[ref(7)] = store.Item{Ref: ref(7), FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerge, Policy: json.RawMessage(`{"base":"main"}`)}
	m.write(store.SourceDispatcher, EventMergeRequested, ptr(ref(7)), struct{}{})
	return m, func() string {
		t.Helper()
		if err := (baseMoves{store: m, flows: flow.Builtin()}).run(t.Context()); err != nil {
			t.Fatal(err)
		}
		var notes []string
		for _, ev := range m.events(flow.EventBaseMoved) {
			notes = append(notes, ev.Item.String()+" "+ev.Key+" "+string(ev.Payload))
		}
		return strings.Join(notes, "\n")
	}
}

func handMerged(m *memoryStore, pull int, base string) {
	m.t.Helper()
	if _, _, err := m.AppendEvent(m.t.Context(), store.NewEvent{Source: events.SourceGitHub, Key: events.MergedKey(repo, pull),
		Type: events.PullMerged, Payload: m.json(events.Pull{Pull: pull, BaseRef: base})}); err != nil {
		m.t.Fatal(err)
	}
}

const noteOf99 = `GravionLabs/partition#7 base_moved/GravionLabs/partition#7/99 {"merged":99,"base_ref":"main"}`

func TestSeveralMergesGiveOneNote(t *testing.T) {
	t.Parallel()
	m, notes := baseBench(t)
	if got := notes(); got != "" {
		t.Fatalf("notes %q without a merge", got)
	}
	handMerged(m, 98, "main")
	handMerged(m, 99, "main")
	notes()
	if got := notes(); got != noteOf99 {
		t.Errorf("notes %q, want %q", got, noteOf99)
	}
}

func TestAPausedRepositoryIsNotedOnceThePauseEnds(t *testing.T) {
	t.Parallel()
	m, notes := baseBench(t)
	m.pause(repo, "")
	handMerged(m, 99, "main")
	if got := notes(); got != "" {
		t.Fatalf("notes %q during the pause", got)
	}
	m.unpause(repo)
	if got := notes(); got != noteOf99 {
		t.Errorf("notes %q", got)
	}
}

func TestOnlyAnItemInTheMergeStepIsNoted(t *testing.T) {
	t.Parallel()
	for _, step := range []string{flow.StepReview, flow.StepHandover} {
		m, notes := baseBench(t)
		item := m.items[ref(7)]
		item.Step = step
		m.items[ref(7)] = item
		handMerged(m, 99, "main")
		if got := notes(); got != "" {
			t.Errorf("notes %q of an item in %s", got, step)
		}
	}
}

func TestWhatAMovedBaseMeans(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		merges []store.MergedPull
		want   int
	}{
		"no merge":                      {nil, 0},
		"into another branch":           {[]store.MergedPull{{Pull: 9, BaseRef: "other"}}, 0},
		"the latest into the base":      {[]store.MergedPull{{Pull: 9, BaseRef: "main"}, {Pull: 8, BaseRef: "main"}}, 9},
		"the one behind another branch": {[]store.MergedPull{{Pull: 9, BaseRef: "other"}, {Pull: 8, BaseRef: "main"}}, 8},
		"into a branch no event names":  {[]store.MergedPull{{Pull: 9}, {Pull: 8, BaseRef: "main"}}, 9},
	} {
		if got, ok := moveOfBase(c.merges, "main"); got.Merged != c.want || ok != (c.want != 0) {
			t.Errorf("%s: %+v, %t; want %d", name, got, ok, c.want)
		}
	}
	item := store.Item{Ref: ref(7), FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerge}
	if !followsBase(flow.Builtin(), item) {
		t.Error("the default flow does not follow the base")
	}
	item.FlowVersion = 1
	if followsBase(flow.Builtin(), item) {
		t.Error("an item on a version that is gone is told of its base")
	}
	item.FlowName, item.FlowVersion = "none", 1
	if followsBase(flow.Builtin(), item) {
		t.Error("an item of no flow is told of its base")
	}
}
