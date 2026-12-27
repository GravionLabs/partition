package store

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

// The pull request of a handover is that of its state, else that of its last
// pull_request event. Items in other steps and without one are left out.
func TestHandoverPulls(t *testing.T) {
	e := newEnv(t)
	ref := func(n int) ItemRef { return ItemRef{Repo: "acme/shop", Number: n} }
	put := func(n int, step, state string) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			return e.store.PutItem(ctx, tx, Item{Ref: ref(n), FlowName: "default", FlowVersion: 1, Step: step,
				State: json.RawMessage(state)})
		}); err != nil {
			t.Fatal(err)
		}
	}
	event := func(n int, key, typ, payload string) {
		t.Helper()
		item := ref(n)
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{
			Source: SourceGitHub, Key: key, Type: typ, Item: &item, Payload: json.RawMessage(payload),
		}); err != nil {
			t.Fatal(err)
		}
	}
	put(1, "handover", `{"pull":11}`)
	put(2, "handover", `{}`)
	event(2, "a", "pull_request.opened", `{"pull":20}`)
	event(2, "b", "pull_request.head_changed", `{"pull":21}`)
	event(2, "c", "checks.completed", `{"pull":22}`)
	put(3, "handover", `{}`)
	put(4, "review", `{"pull":14}`)
	put(5, "merged", `{"pull":15}`)

	got, err := e.store.HandoverPulls(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []ItemPull{{Repo: "acme/shop", Pull: 11}, {Repo: "acme/shop", Pull: 21}}; !slices.Equal(got, want) {
		t.Errorf("pulls %+v, want %+v", got, want)
	}
}
