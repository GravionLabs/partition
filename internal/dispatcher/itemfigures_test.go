package dispatcher

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheFiguresOfTheItemsAReaderSees(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	w.scenario()
	// Closed before a session and accepted again: both waits count.
	again := store.ItemRef{Repo: repo, Number: 5}
	w.accept(again)
	w.add(&again, events.SourceGitHub, events.ItemClosed, `{"number":5}`)
	w.step(again, flow.StepClosed)
	w.accept(again)
	w.session("owner", again, flow.RoleImplement, 2, "")
	// Long after the 90 days a report reaches back.
	w.clock.Advance(200 * 24 * time.Hour)

	resp := get(t, w.ctx, w.http.Client(), w.http.URL+protocol.PathItemFigures, w.readToken("owner", false))
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	w.must(err)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	w.must(protocol.ValidateReadItemFigures(body))
	var got protocol.ReadItemFigures
	w.must(json.Unmarshal(body, &got))

	at := func(minutes int) *time.Time {
		v := start.Add(time.Duration(minutes) * time.Minute)
		return &v
	}
	cost := func(v float64) *float64 { return &v }
	// The later waits of the item partition still has grow until the read.
	open := int64(200 * 24 * 60 * 60)
	want := []protocol.ReadItemFigure{
		{
			Repo: repo, Number: 1, StartedAt: at(1), FinishedAt: at(5), WaitSeconds: 60, WorkedSeconds: 180,
			LaterWaitsSeconds: 60, ReviewRounds: 2, CostUSD: cost(1.5), SessionsWithoutCost: 1,
		},
		{Repo: repo, Number: 2, FinishedAt: at(7), WaitSeconds: 60},
		{
			Repo: repo, Number: 5, StartedAt: at(32), WaitSeconds: 180, WorkedSeconds: 60,
			LaterWaitsSeconds: open, CostUSD: cost(2),
		},
	}
	if !reflect.DeepEqual(got.Items, want) {
		data, _ := json.Marshal(got.Items)
		wanted, _ := json.Marshal(want)
		t.Errorf("items\n got %s\nwant %s", data, wanted)
	}

	refused := get(t, w.ctx, w.http.Client(), w.http.URL+protocol.PathItemFigures, "")
	_ = refused.Body.Close()
	if refused.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", refused.StatusCode)
	}
}
