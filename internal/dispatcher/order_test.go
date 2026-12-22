package dispatcher

import (
	"fmt"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Item 9 holds back most and starts before the older ones; its review still
// goes before every new item, and a session that runs again keeps the number.
func TestAnItemThatManyWaitForStartsFirst(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	for n, waiting := range map[int]int{8: 1, 9: 10} {
		if err := e.tracker.AcceptWaiting(e.ctx, ref(n), waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil { // without the number
		t.Fatal(err)
	}
	e.react()
	var got []string
	take := func() *store.ClaimedJob {
		job := e.take()
		got = append(got, fmt.Sprintf("%s #%d", job.Session.Role, job.Item.Number))
		return job
	}
	if err := e.store.Complete(e.ctx, e.worker, take().LeaseRef, store.Completion{
		Outcome: protocol.OutcomeCancelled, Summary: "The worker stopped the session.",
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.finish(take(), `{"number":12,"branch":"agent/9-delivery","head_commit":"`+headA+`"}`)
	e.react()
	if n := e.count(`SELECT count(*) FROM river_job WHERE args->'session'->>'role' = 'review' AND args ? 'waiting'`); n != 0 {
		t.Error("the review carries the number")
	}
	e.finish(take(), `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"x"}]}`)
	e.react()
	e.finish(take(), `{"branch":"agent/9-delivery","head_commit":"`+headB+`"}`)
	// The worker has one slot; the review of the fix is not enqueued yet.
	e.finish(take(), `{"number":13,"branch":"agent/8-delivery","head_commit":"`+headA+`"}`)
	take()
	want := []string{"implement #9", "implement #9", "review #9", "fix #9", "implement #8", "implement #7"}
	if !slices.Equal(got, want) {
		t.Errorf("sessions %v, want %v", got, want)
	}
}
