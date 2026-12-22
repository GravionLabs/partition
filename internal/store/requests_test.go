package store

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func (e *env) appendPayload(source, key, typ string, item *ItemRef, payload string) {
	e.t.Helper()
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: source, Key: key, Type: typ, Item: item, Payload: json.RawMessage(payload)}); err != nil {
		e.t.Fatal(err)
	}
}

func TestDueTimersAreThoseWhoseTimeHasPassedAndThatHaveNotFired(t *testing.T) {
	e := newEnv(t)
	seven, eight := ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 8}
	e.appendPayload(SourceDispatcher, "timer/7/a", EventTimerSet, &seven, `{"at":"2030-01-02T10:30:00Z","fired_key":"fired/7/a"}`)
	e.appendPayload(SourceDispatcher, "timer/8/b", EventTimerSet, &eight, `{"at":"2030-01-02T11:00:00Z","fired_key":"fired/8/b"}`)
	e.appendPayload(SourceDispatcher, "timer/7/c", EventTimerSet, &seven, `{"at":"2030-01-02T10:00:00Z","fired_key":"fired/7/c"}`)
	// Another source cannot set a timer.
	e.appendPayload("github", "timer/7/d", EventTimerSet, &seven, `{"at":"2030-01-02T09:00:00Z","fired_key":"fired/7/d"}`)

	keys := func(now time.Time) []string {
		t.Helper()
		due, err := e.store.DueTimers(e.ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, ev := range due {
			out = append(out, ev.Key)
		}
		return out
	}
	if got := keys(start.Add(-time.Second)); len(got) != 0 {
		t.Errorf("before every time: %q", got)
	}
	if got := keys(start.Add(30 * time.Minute)); !reflect.DeepEqual(got, []string{"timer/7/a", "timer/7/c"}) {
		t.Errorf("at 10:30: %q", got)
	}
	e.appendPayload(SourceDispatcher, "fired/7/a", EventTimerFired, &seven, `{}`)
	if got := keys(start.Add(time.Hour)); !reflect.DeepEqual(got, []string{"timer/8/b", "timer/7/c"}) {
		t.Errorf("at 11:00 after one fired: %q", got)
	}
}

func TestOpenRequestsAreTheItemsWithARequestWithoutAnOutcome(t *testing.T) {
	e := newEnv(t)
	seven, eight, nine := ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 8}, ItemRef{Repo: repo, Number: 9}
	e.append(SourceDispatcher, "merge/7/1", "item.merge_requested", &seven)
	e.append(SourceDispatcher, "merge/7/2", "item.merge_requested", &seven)
	e.append(SourceDispatcher, "merge/8/1", "item.merge_requested", &eight)
	e.append(SourceDispatcher, "merge/9/1", "item.merge_requested", &nine)
	e.append(SourceDispatcher, "refused/merge/7/1", "item.merge_refused", &seven)
	e.append(SourceDispatcher, "failed/merge/8/1", "item.merge_failed", &eight)
	// An outcome from another source is none.
	e.append("github", "merged/merge/9/1", "item.merge_done", &nine)

	open, err := e.store.OpenRequests(e.ctx, "item.merge_requested", "merged/", "refused/", "failed/")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(open, []ItemRef{seven, nine}) {
		t.Errorf("open %v, want 7 and 9", open)
	}
	e.append(SourceDispatcher, "merged/merge/7/2", "item.merge_done", &seven)
	e.append(SourceDispatcher, "merged/merge/9/1", "item.merge_done", &nine)
	open, err = e.store.OpenRequests(e.ctx, "item.merge_requested", "merged/", "refused/", "failed/")
	if err != nil || len(open) != 0 {
		t.Errorf("open %v, %v; want none", open, err)
	}
}

func TestOpenWritesAreTheItemsWithAWriteOfTheKindThatIsNotDone(t *testing.T) {
	e := newEnv(t)
	seven, eight, nine := ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 8}, ItemRef{Repo: repo, Number: 9}
	e.appendPayload(SourceDispatcher, "write/7", "tracker.write", &seven, `{"id":"write/7","action":{"kind":"close"}}`)
	e.appendPayload(SourceDispatcher, "write/8", "tracker.write", &eight, `{"id":"write/8","action":{"kind":"handover"}}`)
	e.appendPayload(SourceDispatcher, "write/9", "tracker.write", &nine, `{"id":"write/9","action":{"kind":"close"}}`)
	e.append(SourceDispatcher, "failed/write/7/0", "tracker.write_failed", &seven)
	e.append(SourceDispatcher, "done/write/9", "tracker.write_done", &nine)
	open, err := e.store.OpenWrites(e.ctx, "tracker.write", "close", "done/")
	if err != nil || !reflect.DeepEqual(open, []ItemRef{seven}) {
		t.Errorf("open %v, %v; want 7", open, err)
	}
}
