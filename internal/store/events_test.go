package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestMigrateCreatesTheTablesOnce(t *testing.T) {
	e := newEnv(t) // migrated once already
	applied, err := Migrate(e.ctx, e.pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 0 {
		t.Errorf("second Migrate applied %v, want nothing", applied)
	}
	for _, table := range []string{"users", "user_repos", "workers", "events", "items", "leases", "river_job"} {
		if n := e.count(`SELECT count(*) FROM information_schema.tables WHERE table_name = $1`, table); n != 1 {
			t.Errorf("table %s: %d, want 1", table, n)
		}
	}
}

func TestAppendEventStoresAKeyOnce(t *testing.T) {
	e := newEnv(t)
	item := &ItemRef{Repo: "GravionLabs/partition", Number: 43}
	first, dup, err := e.store.AppendEvent(e.ctx, NewEvent{Source: "github", Key: "pr/7@abc", Type: "pull_request.opened", Item: item, Payload: json.RawMessage(`{"n":1}`)})
	if err != nil || dup {
		t.Fatalf("first append: position %d, duplicate %v, %v", first, dup, err)
	}
	again, dup, err := e.store.AppendEvent(e.ctx, NewEvent{Source: "github", Key: "pr/7@abc", Type: "pull_request.opened", Item: item, Payload: json.RawMessage(`{"n":2}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !dup || again != first {
		t.Errorf("second append: position %d, duplicate %v; want %d, true", again, dup, first)
	}
	other, dup, err := e.store.AppendEvent(e.ctx, NewEvent{Source: "reader", Key: "pr/7@abc", Type: "pull_request.opened", Item: item})
	if err != nil || dup || other <= first {
		t.Errorf("same key of another source: position %d, duplicate %v, %v; want a new position after %d", other, dup, err, first)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE source = 'github'`); n != 1 {
		t.Errorf("events of github = %d, want 1", n)
	}
	events, err := e.store.EventsAfter(e.ctx, *item, 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(events[0].Payload) != `{"n": 1}` {
		t.Errorf("payload = %s, want the first one", events[0].Payload)
	}
}

func TestLatestPerSubject(t *testing.T) {
	e := newEnv(t)
	for _, ev := range []NewEvent{
		{Source: "github", Key: "o/r#1/ready/a", Type: "item.accepted", Payload: json.RawMessage(`{"body_sha256":"a"}`)},
		{Source: "github", Key: "o/r#1/withdrawn/a", Type: "item.withdrawn"},
		{Source: "github", Key: "o/r#12/ready/b", Type: "item.accepted", Item: &ItemRef{Repo: "o/r", Number: 12}},
		{Source: "github", Key: "o/r#12/head/c", Type: "pull_request.opened"},
		{Source: "github", Key: "o/r2#3/ready/d", Type: "item.accepted"},
		{Source: "other", Key: "o/r#4/ready/e", Type: "item.accepted"},
		{Source: "github", Key: "o/r#x/ready/f", Type: "item.accepted"},
	} {
		if _, _, err := e.store.AppendEvent(e.ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := e.store.LatestPerSubject(e.ctx, "github", "o/r", "item.accepted", "item.withdrawn")
	if err != nil {
		t.Fatal(err)
	}
	if len(latest) != 2 || latest[1].Type != "item.withdrawn" || latest[12].Key != "o/r#12/ready/b" || latest[12].Item.Number != 12 {
		t.Errorf("latest = %+v", latest)
	}
}

func TestAppendEventRefusesAnIncompleteEvent(t *testing.T) {
	e := newEnv(t)
	for _, ev := range []NewEvent{
		{Key: "k", Type: "t"},
		{Source: "s", Type: "t"},
		{Source: "s", Key: "k"},
		{Source: "s", Key: "k", Type: "t", Payload: json.RawMessage(`{`)},
	} {
		if _, _, err := e.store.AppendEvent(e.ctx, ev); err == nil {
			t.Errorf("AppendEvent(%+v) succeeded, want an error", ev)
		}
	}
}

func TestAppendEventNotifiesThePositionAfterTheCommit(t *testing.T) {
	e := newEnv(t)
	conn, err := e.pool.Acquire(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(e.ctx, "LISTEN "+NotifyChannel); err != nil {
		t.Fatal(err)
	}

	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	position, _, err := e.store.AppendEventTx(e.ctx, tx, NewEvent{Source: "s", Key: "k", Type: "t"})
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel := context.WithTimeout(e.ctx, 300*time.Millisecond)
	_, err = conn.Conn().WaitForNotification(waitCtx)
	cancel()
	if err == nil {
		t.Fatal("a notification arrived before the commit")
	}
	if err := tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel = context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()
	n, err := conn.Conn().WaitForNotification(waitCtx)
	if err != nil {
		t.Fatalf("no notification after the commit: %v", err)
	}
	if n.Channel != NotifyChannel || n.Payload != strconv.FormatInt(position, 10) {
		t.Errorf("notification %s %q, want %s %q", n.Channel, n.Payload, NotifyChannel, strconv.FormatInt(position, 10))
	}

	// A duplicate stores nothing and notifies nothing.
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: "s", Key: "k", Type: "t"}); err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel = context.WithTimeout(e.ctx, 300*time.Millisecond)
	defer cancel()
	if n, err := conn.Conn().WaitForNotification(waitCtx); err == nil {
		t.Errorf("a duplicate notified %q", n.Payload)
	}
}

func TestEventsAfterReturnsTheEventsOfOneItemInOrder(t *testing.T) {
	e := newEnv(t)
	a := ItemRef{Repo: "o/r", Number: 1}
	b := ItemRef{Repo: "o/r", Number: 2}
	var positions []int64
	for i, ev := range []NewEvent{
		{Source: "s", Key: "1", Type: "a.first", Item: &a},
		{Source: "s", Key: "2", Type: "b.first", Item: &b},
		{Source: "s", Key: "3", Type: "none"},
		{Source: "s", Key: "4", Type: "a.second", Item: &a},
		{Source: "s", Key: "5", Type: "a.third", Item: &a},
	} {
		p, _, err := e.store.AppendEvent(e.ctx, ev)
		if err != nil {
			t.Fatalf("event %d: %v", i, err)
		}
		positions = append(positions, p)
	}

	all, err := e.store.EventsAfter(e.ctx, a, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := types(all); !reflect.DeepEqual(got, []string{"a.first", "a.second", "a.third"}) {
		t.Errorf("EventsAfter(a, 0) = %v", got)
	}
	if all[0].Item == nil || *all[0].Item != a || !all[0].Time.Equal(start) {
		t.Errorf("first event: item %v, time %v", all[0].Item, all[0].Time)
	}
	later, err := e.store.EventsAfter(e.ctx, a, positions[3])
	if err != nil {
		t.Fatal(err)
	}
	if got := types(later); !reflect.DeepEqual(got, []string{"a.third"}) {
		t.Errorf("EventsAfter(a, %d) = %v", positions[3], got)
	}
	none, err := e.store.EventsAfter(e.ctx, ItemRef{Repo: "o/r", Number: 3}, 0)
	if err != nil || len(none) != 0 {
		t.Errorf("EventsAfter of an item without events = %v, %v", none, err)
	}
}

func types(events []Event) []string {
	var out []string
	for _, ev := range events {
		out = append(out, ev.Type)
	}
	return out
}

func TestTheEventLogIsAppendOnly(t *testing.T) {
	// The store API offers no way to change or remove an event.
	typ := reflect.TypeFor[*Store]()
	for i := range typ.NumMethod() {
		name := typ.Method(i).Name
		if !strings.Contains(name, "Event") {
			continue
		}
		if !strings.HasPrefix(name, "Append") && name != "EventsAfter" && name != "EventsAfterTx" && name != "NextEventTx" &&
			name != "EventByKey" && name != "RepoEventsSince" && name != "ViewerEvents" && name != "ReadItemEvents" && name != "IssueEvents" &&
			name != "TaskEventsSince" && name != "IssueEventsSince" && name != "RefineRunEvents" {
			t.Errorf("method %s touches events and neither appends nor reads", name)
		}
	}

	// The database refuses it too.
	e := newEnv(t)
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: "s", Key: "k", Type: "t"}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`UPDATE events SET type = 'changed'`,
		`DELETE FROM events`,
		`TRUNCATE events`,
	} {
		if _, err := e.pool.Exec(e.ctx, stmt); err == nil {
			t.Errorf("%s succeeded", stmt)
		}
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 't'`); n != 1 {
		t.Errorf("events = %d, want the one unchanged", n)
	}
}

func TestMarkProcessedAdvancesWithTheCallersTransaction(t *testing.T) {
	e := newEnv(t)
	ref := ItemRef{Repo: "o/r", Number: 5}
	item := Item{Ref: ref, Owner: "owner", FlowName: "deliver", FlowVersion: 1, Step: "implement", State: json.RawMessage(`{"a":1}`)}
	if err := e.store.CreateUser(e.ctx, "owner", OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error { return e.store.PutItem(ctx, tx, item) }); err != nil {
		t.Fatal(err)
	}

	// The decision fails: the position stays where it was.
	failed := errors.New("decision failed")
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		if err := e.store.MarkProcessed(ctx, tx, ref, 7); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("InTx = %v, want the decision's error", err)
	}
	got, err := e.store.GetItem(e.ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProcessedPosition != 0 {
		t.Errorf("position after a rollback = %d, want 0", got.ProcessedPosition)
	}

	// The decision commits: the step and the position move together.
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		item.Step = "review"
		if err := e.store.PutItem(ctx, tx, item); err != nil {
			return err
		}
		return e.store.MarkProcessed(ctx, tx, ref, 7)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err = e.store.GetItem(e.ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProcessedPosition != 7 || got.Step != "review" || got.Owner != "owner" || got.FlowName != "deliver" || got.FlowVersion != 1 {
		t.Errorf("item = %+v", got)
	}

	err = e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error { return e.store.MarkProcessed(ctx, tx, ref, 6) })
	if !errors.Is(err, ErrPositionBehind) {
		t.Errorf("MarkProcessed behind = %v, want ErrPositionBehind", err)
	}
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		return e.store.MarkProcessed(ctx, tx, ItemRef{Repo: "o/r", Number: 99}, 1)
	})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("MarkProcessed of an unknown item = %v, want ErrNotFound", err)
	}
	if _, err := e.store.GetItem(e.ctx, ItemRef{Repo: "o/r", Number: 99}); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetItem of an unknown item = %v, want ErrNotFound", err)
	}
}

func TestEveryTransactionHasATimeout(t *testing.T) {
	e := newEnv(t)
	s, err := New(e.pool, Options{QueryTimeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	err = s.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_sleep(5)`)
		return err
	})
	if err == nil {
		t.Fatal("a statement of 5 s ended without an error")
	}
	if elapsed := time.Since(began); elapsed > 3*time.Second {
		t.Errorf("the timeout took %v", elapsed)
	}
	// A call in the caller's transaction is bounded as well.
	err = pgx.BeginFunc(e.ctx, e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(e.ctx, `LOCK TABLE items IN ACCESS EXCLUSIVE MODE`); err != nil {
			return err
		}
		return s.InTx(e.ctx, func(ctx context.Context, other Tx) error {
			return s.MarkProcessed(ctx, other, ItemRef{Repo: "o/r", Number: 1}, 1)
		})
	})
	if err == nil {
		t.Error("MarkProcessed on a locked table ended without an error")
	}
}

func TestRefineRunEventsReturnsThoseOfOneRunInOrder(t *testing.T) {
	e := newEnv(t)
	for i, ev := range []struct{ typ, payload string }{
		{"refine.version", `{"repo":"O/R","run":1}`},
		{"refine.version", `{"repo":"o/r","run":2}`},
		{"refine.version", `{"repo":"o/other","run":1}`},
		{"refine.ended", `{"repo":"o/r","run":1}`},
		{"refine.shown", `{"repo":"o/r","run":1}`},
	} {
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceDispatcher, Key: fmt.Sprint("k", i),
			Type: ev.typ, Payload: []byte(ev.payload)}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := e.store.RefineRunEvents(e.ctx, SourceDispatcher, "o/r", 1, "refine.version", "refine.shown")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, ev := range all {
		keys = append(keys, ev.Key)
	}
	if !slices.Equal(keys, []string{"k0", "k4"}) {
		t.Errorf("%q", keys)
	}
}
