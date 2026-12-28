package dispatcher

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// deliver brings item n, accepted already, to its merge with the pull request.
func (e *reactEnv) deliver(number, pull int) {
	e.t.Helper()
	e.react()
	job := e.take()
	if err := e.host.Push(e.ctx, ref(number), pull, headA, "agent/7-delivery"); err != nil {
		e.t.Fatal(err)
	}
	e.finish(job, `{"number":`+strconv.Itoa(pull)+`,"head_commit":"`+headA+`"}`)
	e.react()
	if err := e.host.Checks(e.ctx, repo, pull, events.ConclusionSuccess); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	e.finish(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
	e.react()
	e.react()
	if item := e.itemState(number); item.Step != flow.StepMerged {
		e.t.Fatalf("item %+v, want it merged", item)
	}
}

// acceptAgain appends the acceptance the reader writes after a withdrawal.
func (e *reactEnv) acceptAgain(number int) {
	e.t.Helper()
	all, err := e.store.EventsAfter(e.ctx, ref(number), 0)
	if err != nil {
		e.t.Fatal(err)
	}
	var withdrawn int64
	for _, ev := range all {
		if ev.Type == events.ItemWithdrawn {
			withdrawn = ev.Position
		}
	}
	hash := "fake-" + strconv.Itoa(number)
	payload, _ := json.Marshal(events.Item{Number: number, BodySHA256: hash})
	item := ref(number)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.AcceptedAgainKey(repo, number, hash, withdrawn),
		Type: events.ItemAccepted, Item: &item, Payload: payload,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func TestAnItemTakenBackStartsAnewWithItsNextAcceptance(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	if err := e.tracker.AcceptTouching(e.ctx, ref(7), "internal/store", "docs/a.md"); err != nil {
		t.Fatal(err)
	}
	e.deliver(7, 12)
	if err := e.tracker.AcceptTouching(e.ctx, ref(8), "internal/store/items.go", "web"); err != nil {
		t.Fatal(err)
	}
	e.deliver(8, 13)

	merged, err := LastMerge(e.ctx, e.store, ref(7))
	if err != nil || merged.Pull != 12 || merged.Reverted != nil {
		t.Fatalf("LastMerge = %+v, %v", merged, err)
	}
	since, err := MergedSince(e.ctx, e.store, ref(7), merged)
	if err != nil || len(since) != 1 || since[0].Item != ref(8) || since[0].Pull != 13 ||
		!slices.Equal(since[0].Paths, []string{"internal/store"}) {
		t.Fatalf("MergedSince = %+v, %v", since, err)
	}
	later, err := LastMerge(e.ctx, e.store, ref(8))
	if err != nil {
		t.Fatal(err)
	}
	if since, err = MergedSince(e.ctx, e.store, ref(8), later); err != nil || len(since) != 0 {
		t.Fatalf("MergedSince of the last merge = %+v, %v", since, err)
	}

	if err := CanRevert(e.ctx, e.store, ref(7)); err != nil {
		t.Fatal(err)
	}
	reverted := events.Reverted{Pull: 12, Commit: headB, Revert: 20, Reason: "broken", By: "owner"}
	for range 2 {
		if err := RecordRevert(e.ctx, e.store, ref(7), reverted); err != nil {
			t.Fatal(err)
		}
	}
	e.react()
	e.none()
	all, err := e.store.EventsAfter(e.ctx, ref(7), 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(slices.DeleteFunc(types(all), func(t string) bool { return t != events.ItemReverted })); n != 1 {
		t.Errorf("%d item.reverted: %v", n, types(all))
	}
	item := e.itemState(7)
	if item.Step != flow.StepNew || item.SessionsUsed != 0 || len(item.Policy) != 0 {
		t.Errorf("item %+v, want it new without sessions and policy", item)
	}
	if merged, err = LastMerge(e.ctx, e.store, ref(7)); err != nil || merged.Pull != 0 || merged.Reverted == nil || *merged.Reverted != reverted {
		t.Fatalf("LastMerge = %+v, %v", merged, err)
	}

	e.acceptAgain(7)
	e.react()
	job := e.take()
	if item := e.itemState(7); job.Session.Role != flow.RoleImplement || item.Step != flow.StepImplement ||
		item.SessionsUsed != 1 || len(item.Policy) == 0 {
		t.Errorf("item %+v with a %s session, want a new start", item, job.Session.Role)
	}
	if err := CanRevert(e.ctx, e.store, ref(7)); err == nil {
		t.Error("CanRevert allows a revert while a session runs")
	}
}

// When the pull request of a revert is closed, the same merge is taken back
// again: what was merged since is still counted from that merge.
func TestATakenBackMergeKeepsItsPlace(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	for number, pull := range []int{13, 12, 14} {
		item := ref([]int{8, 7, 9}[number])
		if err := e.tracker.AcceptTouching(e.ctx, item, "internal/store"); err != nil {
			t.Fatal(err)
		}
		e.deliver(item.Number, pull)
	}
	if err := RecordRevert(e.ctx, e.store, ref(7), events.Reverted{Pull: 12, Commit: headB, Revert: 20}); err != nil {
		t.Fatal(err)
	}
	merged, err := LastMerge(e.ctx, e.store, ref(7))
	if err != nil {
		t.Fatal(err)
	}
	since, err := MergedSince(e.ctx, e.store, ref(7), merged)
	if err != nil || len(since) != 1 || since[0].Item != ref(9) {
		t.Fatalf("MergedSince = %+v, %v, want only item 9", since, err)
	}
}

func TestATakenBackItemIsNotClosedByAnOpenClose(t *testing.T) {
	t.Parallel()
	opts := repairOff()
	opts.CloseIssues = func(string) bool { return true }
	e := newReactEnv(t, opts)
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(job, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.finish(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
	e.tracker.Fail(errors.New("down"))
	e.react()
	e.react()
	if item := e.itemState(7); item.Step != flow.StepMerged {
		t.Fatalf("item %+v, want it merged", item)
	}
	if err := DropClose(e.ctx, e.store, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.tracker.Fail(nil)
	e.clock.Advance(2 * time.Hour)
	e.react()
	for _, w := range e.writes() {
		if w == "close #12" {
			t.Errorf("the issue was closed after all: %q", e.writes())
		}
	}
}
