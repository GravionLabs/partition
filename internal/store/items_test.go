package store

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store/storetest"
)

func (e *env) append(source, key, typ string, item *ItemRef) int64 {
	e.t.Helper()
	pos, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: source, Key: key, Type: typ, Item: item})
	if err != nil {
		e.t.Fatal(err)
	}
	return pos
}

func TestItemsBehindListsItemsWithUnprocessedEvents(t *testing.T) {
	e := newEnv(t)
	seven, eight := ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 8}
	e.append("github", "a", "item.accepted", &eight)
	first := e.append("github", "b", "item.accepted", &seven)
	e.append("github", "none", "repo.event", nil)
	got, err := e.store.ItemsBehind(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []ItemRef{eight, seven}) {
		t.Errorf("behind = %v, want 8 then 7 (oldest event first), no event without an item", got)
	}
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		if err := e.store.PutItem(ctx, tx, Item{Ref: seven, FlowName: "default", FlowVersion: 1, Step: "new"}); err != nil {
			return err
		}
		return e.store.MarkProcessed(ctx, tx, seven, first)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err = e.store.ItemsBehind(e.ctx); err != nil || !reflect.DeepEqual(got, []ItemRef{eight}) {
		t.Errorf("behind after 7 is processed = %v, %v", got, err)
	}
	e.append("github", "c", "checks.completed", &seven)
	if got, err = e.store.ItemsBehind(e.ctx); err != nil || !reflect.DeepEqual(got, []ItemRef{eight, seven}) {
		t.Errorf("behind after a new event of 7 = %v, %v", got, err)
	}
}

func TestNextEventTxReturnsTheFirstEventAfterAPosition(t *testing.T) {
	e := newEnv(t)
	seven, eight := ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 8}
	p1 := e.append("github", "a", "item.accepted", &seven)
	e.append("github", "b", "item.accepted", &eight)
	p3 := e.append("github", "c", "checks.completed", &seven)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		ev, err := e.store.NextEventTx(ctx, tx, seven, 0)
		if err != nil || ev == nil || ev.Position != p1 || ev.Type != "item.accepted" || *ev.Item != seven {
			t.Errorf("first = %+v, %v", ev, err)
		}
		ev, err = e.store.NextEventTx(ctx, tx, seven, p1)
		if err != nil || ev == nil || ev.Position != p3 || !ev.Time.Equal(start) || string(ev.Payload) != `{}` {
			t.Errorf("after %d = %+v, %v", p1, ev, err)
		}
		ev, err = e.store.NextEventTx(ctx, tx, seven, p3)
		if err != nil || ev != nil {
			t.Errorf("after the last = %+v, %v; want none", ev, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGetItemTxSeesTheCallersWrites(t *testing.T) {
	e := newEnv(t)
	ref := ItemRef{Repo: repo, Number: 7}
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		if _, err := e.store.GetItemTx(ctx, tx, ref); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown item: %v, want ErrNotFound", err)
		}
		if err := e.store.PutItem(ctx, tx, Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: "review",
			SessionsUsed: 2, State: json.RawMessage(`{"pull": 12}`)}); err != nil {
			return err
		}
		item, err := e.store.GetItemTx(ctx, tx, ref)
		if err != nil || item.Step != "review" || item.SessionsUsed != 2 || string(item.State) != `{"pull": 12}` {
			t.Errorf("item in the transaction = %+v, %v", item, err)
		}
		return errors.New("roll back")
	})
	if err == nil {
		t.Fatal("the transaction committed")
	}
	if _, err := e.store.GetItem(e.ctx, ref); !errors.Is(err, ErrNotFound) {
		t.Errorf("after the rollback: %v, want ErrNotFound", err)
	}
}

func TestLockItemHoldsOffASecondTransactionOfTheSameItem(t *testing.T) {
	e := newEnv(t)
	seven, eight := ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 8}
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			if err := e.store.LockItem(ctx, tx, seven); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	// Another item is not held off.
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error { return e.store.LockItem(ctx, tx, eight) }); err != nil {
		t.Fatalf("lock of another item: %v", err)
	}
	var second atomic.Bool
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			err := e.store.LockItem(ctx, tx, seven)
			second.Store(true)
			return err
		})
	}()
	time.Sleep(100 * time.Millisecond)
	if second.Load() {
		t.Fatal("a second transaction took the lock of a held item")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil || !second.Load() {
		t.Errorf("the second transaction after the release: %v", err)
	}
}

func TestHoldItemHoldsOffLockItemBeyondTheQueryTimeout(t *testing.T) {
	e := newEnv(t)
	s, err := New(e.pool, Options{QueryTimeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	seven := ItemRef{Repo: repo, Number: 7}
	var second atomic.Bool
	secondDone := make(chan error, 1)
	err = s.HoldItem(e.ctx, seven, func(ctx context.Context, held Held) error {
		go func() {
			// The default store waits longer than the fast one holds.
			secondDone <- e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
				err := e.store.LockItem(ctx, tx, seven)
				second.Store(true)
				return err
			})
		}()
		// Three query timeouts: the hold and the call in it go on.
		time.Sleep(300 * time.Millisecond)
		if second.Load() {
			t.Error("a transaction took the lock of a held item")
		}
		// The call may record in a transaction of its own meanwhile.
		return held.InTx(ctx, func(ctx context.Context, tx Tx) error {
			_, _, err := s.AppendEventTx(ctx, tx, NewEvent{Source: SourceDispatcher, Key: "held", Type: "t", Item: &seven})
			return err
		})
	})
	if err != nil {
		t.Fatalf("HoldItem = %v", err)
	}
	if err := <-secondDone; err != nil || !second.Load() {
		t.Errorf("the transaction after the release: %v", err)
	}
	if err := s.HoldItem(e.ctx, seven, func(context.Context, Held) error { return errors.New("fn failed") }); err == nil || err.Error() != "fn failed" {
		t.Errorf("HoldItem = %v, want the error of fn", err)
	}
	// A failed fn released the lock too.
	if err := s.InTx(e.ctx, func(ctx context.Context, tx Tx) error { return s.LockItem(ctx, tx, seven) }); err != nil {
		t.Errorf("lock after a failed hold: %v", err)
	}
}

func TestHoldItemNeedsNoSecondConnection(t *testing.T) {
	u, err := url.Parse(storetest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("pool_max_conns", "1")
	u.RawQuery = q.Encode()
	ctx := context.Background()
	pool, err := Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s, err := New(pool, Options{QueryTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	seven := ItemRef{Repo: repo, Number: 7}
	var found []Event
	err = s.HoldItem(ctx, seven, func(ctx context.Context, held Held) error {
		// The pool's only connection holds the lock: fn reads and records on it.
		if err := held.InTx(ctx, func(ctx context.Context, tx Tx) error {
			_, _, err := s.AppendEventTx(ctx, tx, NewEvent{Source: SourceDispatcher, Key: "held", Type: "t", Item: &seven})
			return err
		}); err != nil {
			return err
		}
		return held.InTx(ctx, func(ctx context.Context, tx Tx) error {
			var err error
			found, err = s.EventsAfterTx(ctx, tx, seven, 0)
			return err
		})
	})
	if err != nil {
		t.Fatalf("HoldItem = %v", err)
	}
	if len(found) != 1 || found[0].Key != "held" {
		t.Errorf("events %+v, want the one recorded under the hold", found)
	}
}

func TestListenWakesOnEveryNewEvent(t *testing.T) {
	e := newEnv(t)
	wakes := make(chan struct{}, 10)
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan error, 1)
	go func() { done <- e.store.Listen(ctx, func() { wakes <- struct{}{} }) }()
	wait := func(what string) {
		t.Helper()
		select {
		case <-wakes:
		case <-time.After(5 * time.Second):
			t.Fatalf("no wake %s", what)
		}
	}
	wait("once listening")
	seven := ItemRef{Repo: repo, Number: 7}
	e.append("github", "a", "item.accepted", &seven)
	wait("after an event")
	e.append("github", "a", "item.accepted", &seven) // a duplicate notifies nothing
	e.append("github", "b", "checks.completed", &seven)
	wait("after a second event")
	select {
	case <-wakes:
		t.Error("a duplicate woke the listener")
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Listen after the end of its context = %v", err)
	}
}

func TestPutItemKeepsTheStoredPolicyAndUserExists(t *testing.T) {
	e := newEnv(t)
	ref := ItemRef{Repo: repo, Number: 7}
	put := func(policy string) Item {
		t.Helper()
		item := Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: "new"}
		if policy != "" {
			item.Policy = json.RawMessage(policy)
		}
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error { return e.store.PutItem(ctx, tx, item) }); err != nil {
			t.Fatal(err)
		}
		got, err := e.store.GetItem(e.ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	base := func(want string) {
		t.Helper()
		if got, err := e.store.ItemBase(e.ctx, ref); err != nil || got != want {
			t.Errorf("base %q, %v; want %q", got, err, want)
		}
	}
	base("")
	if got := put(""); got.Policy != nil {
		t.Errorf("policy %s of an item without one", got.Policy)
	}
	base("")
	put(`{"base":"main"}`)
	base("main")
	if got := put(""); !strings.Contains(string(got.Policy), "main") {
		t.Errorf("policy %s, want the stored one kept", got.Policy)
	}
	if ok, err := e.store.UserExists(e.ctx, "nobody"); err != nil || ok {
		t.Errorf("nobody exists: %v, %v", ok, err)
	}
	if err := e.store.CreateUser(e.ctx, "somebody"); err != nil {
		t.Fatal(err)
	}
	if ok, err := e.store.UserExists(e.ctx, "somebody"); err != nil || !ok {
		t.Errorf("somebody does not exist: %v, %v", ok, err)
	}
}
