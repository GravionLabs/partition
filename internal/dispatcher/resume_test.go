package dispatcher

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *reactEnv) resume(user string) error {
	return Resume(e.ctx, e.store, flow.Builtin(), ref(7), user)
}

// handOver brings item 7 to a handover after two failed sessions of the role.
func (e *reactEnv) handOver(role string) {
	e.t.Helper()
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	job := e.take()
	if role == flow.RoleReview {
		if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
			e.t.Fatal(err)
		}
		e.finish(job, `{"number":12,"head_commit":"`+headA+`"}`)
		e.react()
		job = e.take()
	}
	if job.Session.Role != role {
		e.t.Fatalf("session %s, want %s", job.Session.Role, role)
	}
	e.fail(job, "No.")
	e.react()
	e.fail(e.take(), "No.")
	e.react()
	if item := e.itemState(7); item.Step != flow.StepHandover {
		e.t.Fatalf("item %+v, want a handover", item)
	}
}

func (e *reactEnv) refused(user, want string) {
	e.t.Helper()
	before := e.count(`SELECT count(*) FROM events`)
	if err := e.resume(user); err == nil || !strings.Contains(err.Error(), want) {
		e.t.Errorf("Resume = %v, want %q", err, want)
	}
	if after := e.count(`SELECT count(*) FROM events`); after != before {
		e.t.Errorf("a refused resume wrote %d events", after-before)
	}
}

func TestAnItemGivenBackIsReviewedAndMerged(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.handOver(flow.RoleReview)
	e.none()
	// The person repairs the branch, then gives the item back.
	if err := e.host.Push(e.ctx, ref(7), 12, headB, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.none()
	if err := e.resume("owner"); err != nil {
		t.Fatal(err)
	}
	e.refused("owner", "given back already")
	e.react()
	if got := e.tracker.Labels(ref(7)); len(got) != 0 {
		t.Errorf("labels %v, want none", got)
	}
	review := e.take()
	if review.Session.Role != flow.RoleReview || review.Session.Ref != headB {
		t.Fatalf("session %+v, want a review of the pushed head", review.Session)
	}
	if item := e.itemState(7); item.Step != flow.StepReview || item.SessionsUsed != 0 {
		t.Errorf("item %+v, want a review with a new budget", item)
	}
	e.finish(review, `{"verdict":"approve","commit":"`+headB+`","findings":[],`+evidence+`}`)
	e.react()
	if item := e.itemState(7); item.Step != flow.StepMerged {
		t.Errorf("item %+v, want it merged", item)
	}
	if got := e.host.Merges(); len(got) != 1 || got[0].Head != headB {
		t.Errorf("merges %+v", got)
	}
	e.refused("owner", "its step is merged")

	// The log says who gave it back, and keeps what was before.
	all, err := e.store.EventsAfter(e.ctx, ref(7), 0)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(ev store.Event) bool { return ev.Type == flow.EventItemResumed })
	if i < 0 || !strings.Contains(string(all[i].Payload), `"owner"`) {
		t.Errorf("no item.resumed with the user: %v", types(all))
	}
	var kinds []string
	for _, w := range e.tracker.Writes() {
		if w.Kind != fake.WriteMirror {
			kinds = append(kinds, w.Kind)
		}
	}
	if want := []string{fake.WriteHandover, fake.WriteResume}; !reflect.DeepEqual(kinds, want) {
		t.Errorf("tracker writes %v, want %v", kinds, want)
	}
}

func TestTheStateSaysSinceWhenAnItemIsHandedOver(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	read := func() protocol.ReadItem {
		t.Helper()
		state, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, InWork())
		if err != nil {
			t.Fatal(err)
		}
		return readState(state, e.clock.Now()).Items[0]
	}
	// written is the time of the last handover the log has.
	written := func() time.Time {
		t.Helper()
		all, err := e.store.EventsAfter(e.ctx, ref(7), 0)
		if err != nil {
			t.Fatal(err)
		}
		var at time.Time
		for _, ev := range all {
			if ev.Type == events.TrackerWrite && strings.Contains(string(ev.Payload), `"handover"`) {
				at = ev.Time
			}
		}
		return at
	}
	e.handOver(flow.RoleImplement)
	first := read().HandoverSince
	if first == nil || !first.Equal(written()) {
		t.Fatalf("handover_since %v, want %v", first, written())
	}

	e.clock.Advance(time.Hour)
	if err := e.resume("owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if since := read().HandoverSince; since != nil {
		t.Errorf("handover_since %v of an item that is not handed over", since)
	}

	e.clock.Advance(time.Hour)
	e.fail(e.take(), "No.")
	e.react()
	e.fail(e.take(), "No.")
	e.react()
	second := read().HandoverSince
	if second == nil || !second.Equal(written()) || second.Sub(*first) < 2*time.Hour {
		t.Errorf("handover_since %v after %v, want the second handover at %v", second, first, written())
	}
}

func TestAnItemWithoutAPullRequestStartsAgain(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.handOver(flow.RoleImplement)
	if err := e.resume("owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if job := e.take(); job.Session.Role != flow.RoleImplement {
		t.Errorf("session %+v, want implement", job.Session)
	}
	if item := e.itemState(7); item.SessionsUsed != 1 {
		t.Errorf("item %+v, want one session used", item)
	}
}

func TestAPullRequestAPersonMergesEndsTheItem(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.handOver(flow.RoleReview)
	if _, err := e.host.Merge(e.ctx, repo, 12, headA, "squash"); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.none()
	if item := e.itemState(7); item.Step != flow.StepMerged {
		t.Errorf("item %+v, want it merged", item)
	}
}

func TestAResumeIsRefusedWithAReason(t *testing.T) {
	t.Parallel()
	t.Run("no grant", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.handOver(flow.RoleImplement)
		e.token("guest", "laptop", "guest/own")
		e.refused("guest", "is not granted to user")
		e.refused("nobody", "is not granted to user")
	})
	t.Run("not handed over", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.refused("owner", "not found")
		if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.refused("owner", "its step is implement")
	})
	t.Run("withdrawn", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.handOver(flow.RoleImplement)
		e.withdraw()
		e.refused("owner", "is withdrawn")
	})
	t.Run("a session still runs", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
			t.Fatal(err)
		}
		e.react()
		if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
			t.Fatal(err)
		}
		e.finish(e.take(), `{"number":12,"head_commit":"`+headA+`"}`)
		e.react()
		e.take()
		if err := e.host.Close(e.ctx, repo, 12); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.refused("owner", "still runs")
	})
	t.Run("a flow whose handover is final", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{Route: fixedRoute("draft", flow.DefaultPolicy("owner", "main"))})
		if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.finish(e.take(), `{"number":12,"head_commit":"`+headA+`"}`)
		e.react()
		e.refused("owner", "a handover is final on flow draft v2")
	})
}
