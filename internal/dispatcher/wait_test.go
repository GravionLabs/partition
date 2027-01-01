package dispatcher

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The case of apmw#108: a review says that its only finding ends by itself. The
// item waits without a session, the state shows what for, and a person ends the
// wait at once.
func TestAnItemThatWaitsForACauseShowsItAndIsGivenBackAtOnce(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.accept()
	e.react()
	implement := e.take()
	e.finish(implement, fmt.Sprintf(`{"number":12,"head_commit":"%s"}`, commitA))
	e.react()
	review := e.take()
	// The events of the test are of this day.
	until := time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
	e.finish(review, fmt.Sprintf(`{"verdict":"changes","commit":"%s","findings":[{"text":"acme-flow 2 is too young","until":"%s"}]}`,
		commitA, until.Format(time.RFC3339)))
	e.react()
	e.none()
	if step := e.step(); step != flow.StepWait || len(e.handovers()) != 0 {
		t.Fatalf("step %s, handovers %q, want a wait", step, e.handovers())
	}
	read, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, InWork())
	if err != nil {
		t.Fatal(err)
	}
	state := readState(read, time.Now())
	if w := state.Items[0].Wait; w == nil || !w.Until.Equal(until) || w.Cause != "acme-flow 2 is too young" {
		t.Errorf("wait %+v, want until %s", w, until)
	}
	// There is no handover to solve, and the refusal leaves the wait to be ended.
	var no *takeRefusal
	err = moveOn(e.ctx, e.store, flow.Builtin(), ref(7), taker{by: "owner"}, &flow.SolveRequested{Note: "update it"})
	if !errors.As(err, &no) || no.code != protocol.RefusedNotHandedOver {
		t.Errorf("Try to solve of an item that waits: %v, want %s", err, protocol.RefusedNotHandedOver)
	}
	if err := Resume(e.ctx, e.store, flow.Builtin(), ref(7), "owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if step := e.step(); step != flow.StepReview {
		t.Errorf("step %s, want %s", step, flow.StepReview)
	}
}
