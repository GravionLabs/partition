package store

import (
	"context"
	"testing"
)

// stream reads all events after a position, as a reader that may read all.
func (e *env) stream(after int64, limit int) (keys []string, next int64) {
	e.t.Helper()
	list, next, err := e.store.ReadStream(e.ctx, Reader{All: true}, nil, after, limit)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, ev := range list {
		keys = append(keys, ev.Key)
	}
	return keys, next
}

func TestAReaderGetsEveryEventOnceWhenCommitsAreOutOfOrder(t *testing.T) {
	e := newEnv(t)
	begin := func(key string) (Tx, int64) {
		tx, err := e.pool.Begin(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		position, _, err := e.store.AppendEventTx(e.ctx, tx, NewEvent{Source: "s", Key: key, Type: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return tx, position
	}
	first, firstPosition := begin("first")
	second, secondPosition := begin("second")
	if firstPosition >= secondPosition {
		t.Fatalf("log positions %d and %d", firstPosition, secondPosition)
	}
	if err := second.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	keys, next := e.stream(0, 10)
	if len(keys) != 1 || keys[0] != "second" {
		t.Fatalf("before the first commit: %v", keys)
	}
	if err := first.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	keys, next = e.stream(next, 10)
	if len(keys) != 1 || keys[0] != "first" {
		t.Fatalf("after the first commit: %v", keys)
	}
	if keys, _ = e.stream(next, 10); len(keys) != 0 {
		t.Errorf("again: %v", keys)
	}
	if keys, next = e.stream(0, 1); len(keys) != 1 || keys[0] != "second" {
		t.Errorf("a full batch: %v, next %d", keys, next)
	}
}

func TestTheReadMigrationKeepsWorkerTokensAndNumbersTheLog(t *testing.T) {
	e := newEnv(t)
	// The database as it was before migration 4.
	if _, err := e.pool.Exec(e.ctx, `
		DROP TRIGGER events_stream_position ON events;
		DROP FUNCTION events_stream_position;
		DROP TABLE event_stream, read_tokens;
		ALTER TABLE workers DROP COLUMN accounts_at_limit;
		DELETE FROM partition_migrations WHERE version = 4`); err != nil {
		t.Fatal(err)
	}
	// Put in by hand, so the log holds only the events below.
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO users (name, created_at) VALUES ('owner', now())`); err != nil {
		t.Fatal(err)
	}
	token, err := e.store.CreateToken(e.ctx, "owner", "mac")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a", "b", "c"} {
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: "s", Key: key, Type: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	applied, err := Migrate(e.ctx, e.pool)
	if err != nil || len(applied) != 1 || applied[0] != 4 {
		t.Fatalf("applied %v, %v", applied, err)
	}
	if _, err := e.store.Authenticate(e.ctx, token); err != nil {
		t.Errorf("the worker token: %v", err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: "s", Key: "d", Type: "x"}); err != nil {
		t.Fatal(err)
	}
	if keys, _ := e.stream(0, 10); len(keys) != 4 || keys[0] != "a" || keys[2] != "c" || keys[3] != "d" {
		t.Errorf("stream %v", keys)
	}
}

func TestTheStateTakesTheCodeOfAHandoverWithItsReason(t *testing.T) {
	e := newEnv(t)
	put := func(number int) ItemRef {
		t.Helper()
		ref := ItemRef{Repo: "o/r", Number: number}
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			return e.store.PutItem(ctx, tx, Item{Ref: ref, FlowName: "default", FlowVersion: 2, Step: "handover"})
		}); err != nil {
			t.Fatal(err)
		}
		return ref
	}
	handOver := func(ref ItemRef, key, action string) {
		t.Helper()
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceDispatcher, Key: key, Type: "tracker.write", Item: &ref,
			Payload: []byte(`{"id":"` + key + `","action":` + action + `}`)}); err != nil {
			t.Fatal(err)
		}
	}
	// A later handover says the reason and the code, also when it has none.
	handOver(put(1), "a", `{"kind":"handover","reason":"old","code":"base_red"}`)
	handOver(ItemRef{Repo: "o/r", Number: 1}, "b", `{"kind":"handover","reason":"new","code":"checks_timeout"}`)
	handOver(put(2), "c", `{"kind":"handover","reason":"old","code":"base_red"}`)
	handOver(ItemRef{Repo: "o/r", Number: 2}, "d", `{"kind":"handover","reason":"before there were codes"}`)
	put(3)

	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{{"new", "checks_timeout"}, {"before there were codes", ""}, {"", ""}}
	if len(state.Items) != len(want) {
		t.Fatalf("items %+v", state.Items)
	}
	for i, item := range state.Items {
		if got := [2]string{item.HandoverReason, item.HandoverCode}; got != want[i] {
			t.Errorf("item %d: reason and code %q, want %q", item.Ref.Number, got, want[i])
		}
		if (item.HandoverSince != nil) != (i < 2) {
			t.Errorf("item %d: since %v", item.Ref.Number, item.HandoverSince)
		}
	}
}
