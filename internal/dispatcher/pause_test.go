package dispatcher

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *reactEnv) pause(repo string) {
	e.t.Helper()
	if _, _, err := e.store.Pause(e.ctx, repo, "update", "alice"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) unpause(repo string) {
	e.t.Helper()
	if _, _, err := e.store.Unpause(e.ctx, repo, "alice"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) events(typ string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1`, typ)
}

func TestAnIssueAcceptedDuringAPauseIsWorkedOffAfterIt(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.pause("")
	e.accept()
	e.react()
	e.none()
	e.clock.Advance(3 * time.Hour)
	e.react()
	if e.step() != flow.StepImplement || len(e.handovers()) != 0 {
		t.Fatalf("step %s, handovers %q", e.step(), e.handovers())
	}
	e.unpause("")
	if job := e.take(); job.Session.Role != flow.RoleImplement {
		t.Errorf("session %+v", job.Session)
	}
}

func TestARunningSessionEndsDuringAPauseAndTheNextOneWaits(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.accept()
	e.react()
	implement := e.take()
	e.pause(repo)
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	e.none()
	if e.step() != flow.StepReview {
		t.Fatalf("step %s", e.step())
	}
	e.unpause(repo)
	if job := e.take(); job.Session.Role != flow.RoleReview {
		t.Errorf("session %+v", job.Session)
	}
}

func TestAnApprovedItemWaitsForTheEndOfThePause(t *testing.T) {
	t.Parallel()
	for name, scope := range map[string]string{"instance": "", "repository": repo} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{})
			review := e.toReview()
			e.pause(scope)
			e.approve(review, headA)
			e.checks(events.ConclusionSuccess)
			e.clock.Advance(3 * time.Hour)
			e.restart()
			e.react()
			if asked := e.events(EventMergeRequested); asked != 0 || len(e.host.Merges()) != 0 {
				t.Fatalf("%d merges asked for and %d done during the pause", asked, len(e.host.Merges()))
			}
			if e.step() != flow.StepMerge || e.events(EventMergeHeld) == 0 || len(e.handovers()) != 0 {
				t.Fatalf("step %s, handovers %q", e.step(), e.handovers())
			}
			state, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, InWork())
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(readState(state, e.clock.Now()))
			if err != nil {
				t.Fatal(err)
			}
			if err := protocol.ValidateReadState(body); err != nil || !strings.Contains(string(body), `"reason":"update","by":"alice"`) {
				t.Errorf("state %s: %v", body, err)
			}
			e.unpause(scope)
			e.react()
			e.react()
			if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 || len(e.handovers()) != 0 {
				t.Errorf("step %s, merges %+v, handovers %q", e.step(), e.host.Merges(), e.handovers())
			}
		})
	}
}

func TestAPauseStopsAMergeThatWasAskedForBefore(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	e.checks(events.ConclusionSuccess)
	// The pause comes between the request and the merge call.
	h := e.hook()
	h.read = func() { e.pause("") }
	e.approve(review, headA)
	e.react()
	if e.events(EventMergeRequested) != 1 || len(e.host.Merges()) != 0 || e.events(flow.EventMergeFailed) != 0 {
		t.Fatalf("%d requests, merges %+v", e.events(EventMergeRequested), e.host.Merges())
	}
	e.unpause("")
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

func TestNoTimerHandsAnItemOverDuringAPause(t *testing.T) {
	t.Parallel()
	policy := flow.DefaultPolicy("owner", "main")
	policy.StepsOff = []string{flow.StepReview}
	e := newReactEnv(t, ReactorOptions{Route: fixedRoute("default", policy)})
	e.accept()
	e.react()
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	if e.step() != flow.StepChecks {
		t.Fatalf("step %s", e.step())
	}
	e.pause("")
	e.clock.Advance(3 * time.Hour)
	e.react()
	if e.step() != flow.StepChecks || e.events(store.EventTimerFired) != 0 || len(e.handovers()) != 0 {
		t.Fatalf("step %s, handovers %q", e.step(), e.handovers())
	}
	// The timer that was due fires, and the wait goes on for what was left of it.
	e.unpause("")
	e.react()
	e.react()
	if e.events(store.EventTimerFired) != 1 || e.step() != flow.StepChecks || len(e.handovers()) != 0 {
		t.Fatalf("step %s, %d timers fired, handovers %q", e.step(), e.events(store.EventTimerFired), e.handovers())
	}
	e.clock.Advance(time.Duration(flow.DefaultChecksTimeoutMinutes) * time.Minute)
	e.react()
	if e.events(store.EventTimerFired) != 2 || e.step() != flow.StepHandover {
		t.Errorf("step %s, %d timers fired", e.step(), e.events(store.EventTimerFired))
	}
}

func TestAPauseDoesNotUseUpTheWaitForARedBase(t *testing.T) {
	t.Parallel()
	for name, scope := range map[string]string{"instance": "", "repository": repo} {
		t.Run(name, func(t *testing.T) {
			e := twoWaiting(t)
			e.checksOf(12, events.ConclusionFailure)
			e.checksOf(13, events.ConclusionFailure)
			e.react()
			want := [2]string{flow.StepRepair, flow.StepMerge}
			if got := e.steps(); got != want {
				t.Fatalf("steps %q", got)
			}
			e.pause(scope)
			e.clock.Advance(3 * time.Hour)
			e.react()
			e.unpause(scope)
			e.react()
			e.react()
			if got := e.steps(); got != want || len(e.handovers()) != 0 {
				t.Fatalf("steps %q, handovers %q", got, e.handovers())
			}
			// The rest of the wait still ends.
			e.clock.Advance(time.Duration(flow.DefaultBaseTimeoutMinutes) * time.Minute)
			e.react()
			e.react()
			if got := e.itemState(8).Step; got != flow.StepHandover {
				t.Errorf("step %s, handovers %q", got, e.handovers())
			}
		})
	}
}

func TestAnApprovedItemIsMergedDuringAPauseOfNewItems(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	if _, _, err := e.store.PauseNewItems(e.ctx, "", "drain", "alice"); err != nil {
		t.Fatal(err)
	}
	e.approve(review, headA)
	e.checks(events.ConclusionSuccess)
	e.react()
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 || e.events(EventMergeHeld) != 0 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}
