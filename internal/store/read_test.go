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
	if err := e.store.CreateUser(e.ctx, "owner"); err != nil {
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
