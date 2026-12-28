package dispatcher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The totals, the trends and the report answer for 90 days. The test names how
// long each read of such a log takes (go test -v).
func TestAPeriodOf90DaysIsAnswered(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	if err := e.store.CreateUser(e.ctx, "owner"); err != nil {
		t.Fatal(err)
	}
	const days, perDay = 90, 10
	for day := range days {
		for n := range perDay {
			ref := store.ItemRef{Repo: repo, Number: day*perDay + n + 1}
			if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
				return e.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: latestDefault, Step: flow.StepMerged})
			}); err != nil {
				t.Fatal(err)
			}
			e.mergedItem(ref)
		}
		e.clock.Advance(24*time.Hour - perDay*20*time.Minute)
	}
	token := e.readToken("owner", false)
	since := start
	until := since.Add(days * 24 * time.Hour)
	read := func(path string, out any) {
		t.Helper()
		began := time.Now()
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+path, token)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s %v", path, resp.StatusCode, body, err)
		}
		t.Logf("%s of %d days with %d merged items: %s", resp.Request.URL.Path, days, days*perDay, time.Since(began).Round(time.Millisecond))
		if err := json.Unmarshal(body, out); err != nil {
			t.Fatal(err)
		}
	}
	var totals protocol.ReadTotals
	read(totalsPath(since, until, ""), &totals)
	var trends protocol.ReadTrends
	read(trendsPath(since, until, "UTC", ""), &trends)
	var report protocol.ReadReport
	read(reportPath(since, until, ""), &report)
	if totals.Merged != days*perDay || report.Merged != days*perDay {
		t.Errorf("merged: totals %d, report %d, want %d", totals.Merged, report.Merged, days*perDay)
	}
	sum := 0
	for _, d := range trends.Days {
		sum += d.Merged
		if d.Merged > 0 && (d.P85LeadSeconds == nil || *d.P85LeadSeconds != 1200) {
			t.Fatalf("%s: 85th percentile %v", d.Day, d.P85LeadSeconds)
		}
	}
	// A period that does not begin at midnight touches one day more.
	if len(trends.Days) < days || len(trends.Days) > days+1 || sum != days*perDay {
		t.Errorf("trends: %d days with %d merged", len(trends.Days), sum)
	}
}
