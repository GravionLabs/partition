package dispatcher

import (
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// The case of partition#1092: something the issue needs is missing outside of the
// repository, and another session would find the same.
func TestASessionThatCannotDeliverHandsTheItemOver(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.AcceptTouching(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	implement := e.take()
	result := `{"blocked":"helix-flow 2 is not on npm.\nTouches: a.go"}`
	if err := protocol.ValidateResult(implement.Session.ResultSchema, []byte(result)); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, result)
	e.react()
	e.none()
	got := e.handovers()
	if want := "the implement session cannot deliver: `helix-flow 2 is not on npm. Touches: a.go`"; e.step() != flow.StepHandover ||
		len(got) != 1 || got[0] != want || !e.labeled() {
		t.Fatalf("step %s, handovers %q, want one with %q", e.step(), got, want)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'tracker.write' AND payload->'action'->>'code' = $1`, flow.CodeBlocked); n != 1 {
		t.Errorf("%d writes with the code %s, want 1", n, flow.CodeBlocked)
	}
}
