package store

import (
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestAnUpdateOfPartitionHasOneStartAndOneEnd(t *testing.T) {
	e := newEnv(t)
	if u, err := e.store.PartitionUpdate(e.ctx); err != nil || u.ID != 0 || u.Open() {
		t.Fatalf("before the first: %+v, %v", u, err)
	}
	var wg sync.WaitGroup
	started := make(chan PartitionUpdate, 5)
	for range 5 {
		wg.Go(func() {
			u, ok, err := e.store.StartPartitionUpdate(e.ctx, "1.1.0", "1.0.0", "alice", ViaWeb)
			if err != nil || u.Version != "1.1.0" {
				t.Errorf("%+v, %v", u, err)
			}
			if ok {
				started <- u
			}
		})
	}
	wg.Wait()
	if len(started) != 1 {
		t.Fatalf("%d starts, want 1", len(started))
	}
	first := <-started
	began := e.clock.Now()
	if u, err := e.store.PartitionUpdate(e.ctx); err != nil || !u.Open() || u.ID != first.ID || u.From != "1.0.0" || u.By != "alice" || !u.Since.Equal(began) {
		t.Errorf("goes on: %+v, %v", u, err)
	}

	e.clock.Advance(time.Minute)
	if ended, err := e.store.EndPartitionUpdate(e.ctx, first.ID, "it did not come up"); err != nil || !ended {
		t.Fatalf("end: %v, %v", ended, err)
	}
	// A later word changes nothing.
	if ended, err := e.store.EndPartitionUpdate(e.ctx, first.ID, ""); err != nil || ended {
		t.Errorf("a second end: %v, %v", ended, err)
	}
	if u, err := e.store.PartitionUpdate(e.ctx); err != nil || u.Result != protocol.UpdateFailed || u.Reason != "it did not come up" || !u.Ended.Equal(began.Add(time.Minute)) {
		t.Errorf("ended: %+v, %v", u, err)
	}

	second, ok, err := e.store.StartPartitionUpdate(e.ctx, "1.1.0", "1.0.0", "bob", ViaWeb)
	if err != nil || !ok || second.ID == first.ID {
		t.Fatalf("after the end: %+v, %v, %v", second, ok, err)
	}
	if ended, err := e.store.EndPartitionUpdate(e.ctx, first.ID, "late"); err != nil || ended {
		t.Errorf("the end of the one before ends this one: %v, %v", ended, err)
	}
	if _, err := e.store.EndPartitionUpdate(e.ctx, second.ID, ""); err != nil {
		t.Fatal(err)
	}
	if u, err := e.store.PartitionUpdate(e.ctx); err != nil || u.Result != protocol.UpdateDone || u.Reason != "" || u.By != "bob" {
		t.Errorf("done: %+v, %v", u, err)
	}
}

func TestAnUpdateTheDispatcherStartedIsNamedSoAndKnownByItsVersion(t *testing.T) {
	e := newEnv(t)
	u, _, err := e.store.StartPartitionUpdate(e.ctx, "1.1.0", "1.0.0", ByDispatcher, ViaDispatcher)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.store.PartitionUpdate(e.ctx); err != nil || got.Via != ViaDispatcher || got.By != ByDispatcher {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := e.store.EndPartitionUpdate(e.ctx, u.ID, "it did not come up"); err != nil {
		t.Fatal(err)
	}
	var by, via string
	if err := e.pool.QueryRow(e.ctx, `SELECT payload->>'by', payload->>'via' FROM events WHERE type = 'update.ended'`).
		Scan(&by, &via); err != nil || by != ByDispatcher || via != "dispatcher" {
		t.Errorf("end by %q via %q, %v", by, via, err)
	}
	for version, want := range map[string]bool{"1.1.0": true, "1.2.0": false} {
		if got, err := e.store.PartitionUpdateStarted(e.ctx, version); err != nil || got != want {
			t.Errorf("%s: %v, %v", version, got, err)
		}
	}
}
