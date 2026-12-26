package store

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// recordWaits judges the queue at the time of the clock.
func (e *env) recordWaits(s *Store) {
	e.t.Helper()
	if err := s.RecordWaits(e.ctx, InWork{}, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
}

// waits are the reasons recorded in the log, in order.
func (e *env) waits() []JobWaiting {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT payload FROM events WHERE type = $1 AND item_repo IS NULL ORDER BY position`, EventJobWaiting)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := []JobWaiting{}
	for rows.Next() {
		var payload []byte
		var w JobWaiting
		if err := rows.Scan(&payload); err != nil {
			e.t.Fatal(err)
		}
		if err := json.Unmarshal(payload, &w); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) recordedReasons() []string {
	e.t.Helper()
	out := []string{}
	for _, w := range e.waits() {
		out = append(out, w.Reason)
	}
	return out
}

func TestAReasonIsRecordedWhenFirstJudgedAndWhenItChanges(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "w", []string{"o/r"}, claude(1))
	e.enqueueFor("owner", "o/r", 1)
	check := func(want ...string) {
		t.Helper()
		if got := e.recordedReasons(); !reflect.DeepEqual(got, want) {
			t.Fatalf("recorded %q, want %q", got, want)
		}
		// The one GET /v1/state gives for the same moment.
		if got := e.state().WaitingJobs[0].Reason; got != want[len(want)-1] {
			t.Fatalf("the state says %q", got)
		}
	}
	e.recordWaits(e.store)
	check(protocol.WaitQueued)

	// Unchanged, also for a dispatcher that was restarted: no event.
	e.clock.Advance(WaitsEvery)
	e.exec(`UPDATE workers SET last_seen = $2 WHERE id = $1`, id.WorkerID, e.clock.Now())
	restarted, err := New(e.pool, Options{Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	e.recordWaits(restarted)
	check(protocol.WaitQueued)

	// The worker is silent. Within a minute of the judgment nothing is judged.
	e.exec(`UPDATE workers SET last_seen = $2 WHERE id = $1`, id.WorkerID, e.clock.Now().Add(-time.Hour))
	e.clock.Advance(WaitsEvery - time.Second)
	e.recordWaits(e.store)
	if got := e.recordedReasons(); len(got) != 1 {
		t.Fatalf("judged within a minute: %q", got)
	}
	e.clock.Advance(time.Second)
	e.recordWaits(e.store)
	check(protocol.WaitQueued, protocol.WaitNoWorkerSeen)

	got := e.waits()[1]
	if got.Repo != "o/r" || got.Number != 1 || got.Kind != KindIssue || got.Job == 0 || !got.At.Equal(e.clock.Now()) {
		t.Errorf("record %+v", got)
	}
}

func TestATimeWithoutJudgmentIsAGap(t *testing.T) {
	e := newEnv(t)
	gaps := func(now time.Time) []WaitGap {
		t.Helper()
		tx, err := e.pool.Begin(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(e.ctx) }()
		_, out, err := waitRecordsTx(e.ctx, tx, nil, now)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := gaps(e.clock.Now()); len(got) != 0 {
		t.Fatalf("gaps before the first judgment: %v", got)
	}
	start := e.clock.Now()
	e.recordWaits(e.store)
	e.clock.Advance(WaitsStoodStill)
	e.recordWaits(e.store)
	if got := gaps(e.clock.Now()); len(got) != 0 {
		t.Fatalf("gaps of judgments in time: %v", got)
	}
	last := e.clock.Now()
	e.clock.Advance(time.Hour)
	// Not judged any more: the gap is open.
	got := gaps(e.clock.Now())
	if len(got) != 1 || !got[0].Since.Equal(last) || !got[0].Until.Equal(e.clock.Now()) {
		t.Fatalf("open gap %v, since %v", got, start)
	}
	e.recordWaits(e.store)
	closed := e.clock.Now()
	got = gaps(closed)
	if len(got) != 1 || !got[0].Since.Equal(last) || !got[0].Until.Equal(closed) {
		t.Errorf("gap %v", got)
	}
}
