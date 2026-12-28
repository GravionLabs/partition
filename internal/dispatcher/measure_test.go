package dispatcher

import (
	"net/http"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestOnlyASessionAnEventOfGitHubCausedHasAWait(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	_, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.AcceptedKey(repo, 1, "h"), Type: events.ItemAccepted,
		Item: &store.ItemRef{Repo: repo, Number: 1}, Payload: []byte(`{"number":1,"body_sha256":"h"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(time.Minute)
	e.react()
	e.clock.Advance(2 * time.Minute)
	first := e.take()
	e.clock.Advance(time.Minute)
	// The session fails: the one that runs again follows from its result.
	e.fail(first, "broke")
	e.react()
	e.take()

	records, err := e.store.Records(e.ctx, start, e.clock.Now().Add(time.Hour), "", nil, events.SourceGitHub, nil, nil, store.ReviewQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(records.Sessions) != 2 || len(records.Waits) != 1 || records.Waits[0] != 3*time.Minute {
		t.Errorf("%d sessions, waits %v, want 2 and [3m]", len(records.Sessions), records.Waits)
	}
}

func TestAReadingOfTheQuotaWakesNobody(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.worker("owner", "mac", 1, repo)
	e.enqueue(7)
	job := e.pull(token, 1)
	if job == nil {
		t.Fatal("no job")
	}
	// The lease made events of the item; take them as processed.
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO items (repo, number, flow_name, flow_version, step, processed_position)
		SELECT $1, 7, 'default', 1, 'new', max(position) FROM events`, repo); err != nil {
		t.Fatal(err)
	}
	woken := make(chan struct{}, 8)
	go func() { _ = e.store.Listen(t.Context(), func() { woken <- struct{}{} }) }()
	<-woken // it listens

	var resp protocol.EventsResponse
	if status := e.call(protocol.PathEvents, token, protocol.EventsRequest{
		Header: header, Lease: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken},
		Events: []protocol.EventEntry{{ID: "1", Event: []byte(`{"v":1,"seq":1,"ts":"2030-01-02T10:00:00Z",` +
			`"run":"01920000-0000-7000-8000-000000000000","type":"partition.quota","tone":"neutral",` +
			`"partition":{"core":{"used":1,"limit":5000,"reset":1900000000}}}`)}},
	}, &resp); status != http.StatusOK || resp.Status != protocol.StatusOK {
		t.Fatalf("events: %d %+v", status, resp)
	}
	behind, err := e.store.ItemsBehind(e.ctx)
	if err != nil || len(behind) != 0 {
		t.Errorf("behind %v, %v", behind, err)
	}
	select {
	case <-woken:
		t.Error("a notification")
	case <-time.After(300 * time.Millisecond):
	}
}
