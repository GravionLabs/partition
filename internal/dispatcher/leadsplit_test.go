package dispatcher

import (
	"context"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheTotalsAndTrendsSplitTheLeadTimeAtTheFirstSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	mac := e.worker("owner", "mac", 1, repo)
	ref := store.ItemRef{Repo: repo, Number: 1}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerged})
	}); err != nil {
		t.Fatal(err)
	}
	add := func(source, key, typ, payload string) {
		t.Helper()
		if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
			Source: source, Key: key, Type: typ, Item: &ref, Payload: []byte(payload),
		}); err != nil {
			t.Fatal(err)
		}
	}
	add(events.SourceGitHub, "accepted", events.ItemAccepted, `{"number":1}`)
	e.clock.Advance(5 * time.Minute)
	e.enqueue(1)
	if e.pull(mac, 1) == nil {
		t.Fatal("no job")
	}
	e.clock.Advance(15 * time.Minute)
	add(store.SourceDispatcher, "done", flow.EventMergeDone, `{}`)
	add(store.SourceDispatcher, "merged", flow.EventStepChanged, `{"from":"merge","to":"merged"}`)

	token := e.readToken("owner", false)
	since, until := start.Add(-time.Hour), start.Add(23*time.Hour)
	want := func(name string, lead, wait, delivery *int64) {
		t.Helper()
		if lead == nil || wait == nil || delivery == nil || *lead != 1200 || *wait != 300 || *delivery != 900 {
			t.Errorf("%s: lead %v, waited %v, delivered %v", name, lead, wait, delivery)
		}
	}
	totals := decodeTotals(t, get(t, e.ctx, e.http.Client(), e.http.URL+totalsPath(since, until, ""), token))
	want("totals", totals.MedianLeadSeconds, totals.MedianWaitedForStartSeconds, totals.MedianStartToMergedSeconds)
	trends := decodeTrends(t, get(t, e.ctx, e.http.Client(), e.http.URL+trendsPath(since, until, "UTC", ""), token))
	if len(trends.Days) != 1 || len(trends.Repos) != 1 {
		t.Fatalf("trends %+v", trends)
	}
	day, of := trends.Days[0], trends.Repos[0]
	want("day", day.MedianLeadSeconds, day.MedianWaitedForStartSeconds, day.MedianStartToMergedSeconds)
	want("repository", of.MedianLeadSeconds, of.MedianWaitedForStartSeconds, of.MedianStartToMergedSeconds)
}
