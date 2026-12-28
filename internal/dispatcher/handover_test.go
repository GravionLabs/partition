package dispatcher

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// The event of a handover holds its code; the comment on the issue and the
// reason of the read side stay the sentence alone.
func TestTheRecordedHandoverHoldsTheCode(t *testing.T) {
	t.Parallel()
	e := slowEnv(t, nil)
	var payload []byte
	if err := e.pool.QueryRow(e.ctx, `SELECT payload FROM events WHERE type = $1 AND payload->'action'->>'kind' = $2`,
		events.TrackerWrite, flow.ActionHandover).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var w write
	if err := json.Unmarshal(payload, &w); err != nil {
		t.Fatal(err)
	}
	if w.Action.Code != flow.CodeBudgetUsed || w.Action.Reason == "" {
		t.Errorf("recorded %+v, want the code %s", w.Action, flow.CodeBudgetUsed)
	}
	if !slices.Contains(e.writes(), "handover "+w.Action.Reason) {
		t.Errorf("writes %q, want the handover with the reason alone", e.writes())
	}
}

// A handover recorded before there were codes is still written to the tracker.
func TestAHandoverWithoutACodeIsStillRead(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	item := ref(7)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "write/old", Type: events.TrackerWrite, Item: &item,
		Payload: json.RawMessage(`{"id":"write/old","action":{"kind":"handover","reason":"the checks failed"}}`),
	}); err != nil {
		t.Fatal(err)
	}
	e.take()
	e.react()
	if !slices.Contains(e.writes(), "handover the checks failed") {
		t.Errorf("writes %q, want the old handover", e.writes())
	}
}

// The fingerprints of proposals come from the text of a handover, with a code
// or without.
func TestTheCodeChangesNoFingerprint(t *testing.T) {
	t.Parallel()
	evidence := func(action flow.Action) grounds {
		t.Helper()
		data, err := json.Marshal(write{ID: "w", Action: action})
		if err != nil {
			t.Fatal(err)
		}
		g, err := readEvidence([]store.Evidence{{
			Position: 1, Source: store.SourceDispatcher, Type: events.TrackerWrite, Payload: data,
		}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	action := flow.Action{Kind: flow.ActionHandover, Reason: "the budget of 5 worker sessions is used"}
	old := evidence(action)
	action.Code = flow.CodeBudgetUsed
	coded := evidence(action)
	if old.class != classHandover || coded.class != old.class || !slices.Equal(coded.fingerprints(), old.fingerprints()) {
		t.Errorf("fingerprints %v with the code, %v without", coded.fingerprints(), old.fingerprints())
	}
}
