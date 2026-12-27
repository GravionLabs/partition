package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// log appends an event at a time and returns its position.
func (w *world) log(at time.Time, ev store.NewEvent) int64 {
	w.t.Helper()
	w.now = at
	if ev.Key == "" {
		w.keys++
		ev.Key = fmt.Sprintf("k/%d", w.keys)
	}
	position, _, err := w.store.AppendEvent(w.ctx, ev)
	w.must(err)
	return position
}

func (w *world) quota(at time.Time, core, limit int, reset time.Time) {
	w.log(at, store.NewEvent{Source: "worker:owner/mac", Type: store.EventQuota,
		Payload: []byte(fmt.Sprintf(`{"partition":{"core":{"used":%d,"limit":%d,"reset":%d}}}`, core, limit, reset.Unix()))})
}

func TestWhatAPeriodWithoutDataShowsIsMissing(t *testing.T) {
	w := newWorld(t)
	// Setting up the world, at minute 0, writes the events of its user.
	r := w.report(1, 60, "")
	data, err := json.Marshal(r)
	w.must(err)
	for _, want := range []string{
		`"events":null`, `"refused_results_of_lost_leases":null`,
		`"github_event_to_lease":{"sessions":0,"median_seconds":null,"max_seconds":null}`,
		`"dispatcher_calls":null`, `"quota":{"core":null,"graphql":null}`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
	var b bytes.Buffer
	w.must(r.Markdown(&b))
	for _, want := range []string{
		"| Refused results of lost leases | missing |",
		"| From a GitHub event as read to the lease, median | missing |",
		"### Events\n\nmissing", "### Calls of the dispatcher to GitHub\n\nmissing",
		"| core | missing | missing | missing | |", "not when GitHub changed",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in\n%s", want, b.String())
		}
	}
}

func TestEventsRefusedResultsAndTheWaitFromGitHub(t *testing.T) {
	w := newWorld(t)
	item := store.ItemRef{Repo: repo, Number: 1}
	other := store.ItemRef{Repo: "GravionLabs/other", Number: 2}
	cause := w.log(minute(1), store.NewEvent{Source: events.SourceGitHub, Type: events.ChecksCompleted, Item: &item})
	// The flow asked to read the pull request; the answer brought the job.
	read := fmt.Sprintf("read/%s/%d", item, cause)
	w.log(minute(2), store.NewEvent{Source: store.SourceDispatcher, Key: read, Type: "item.pull_read_requested", Item: &item})
	answer := w.log(minute(3), store.NewEvent{Source: store.SourceDispatcher, Key: "answer/" + read, Type: "item.pull_read", Item: &item})
	second := w.log(minute(4), store.NewEvent{Source: events.SourceGitHub, Type: events.ItemAccepted, Item: &other})
	step := w.log(minute(4), store.NewEvent{Source: store.SourceDispatcher,
		Key: fmt.Sprintf("flow/%s/%d/step_changed", other, second), Type: "item.step_changed", Item: &other})
	timer := w.log(minute(5), store.NewEvent{Source: store.SourceDispatcher, Key: "fired/x", Type: "timer.fired", Item: &item})

	enqueue := func(m int, item store.ItemRef, cause int64) *store.ClaimedJob {
		w.now = minute(m)
		w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
			_, err := w.store.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: item, Cause: cause, Session: protocol.Session{
				Role: "writer", Tier: "standard", Harness: "claude", Prompt: "p", Base: "main", Ref: "main",
			}})
			return err
		}))
		job, err := w.store.ClaimJob(w.ctx, w.worker, store.Capabilities{FreeSlots: 2})
		w.must(err)
		return job
	}
	lost := enqueue(11, item, answer) // ten minutes after minute 1
	enqueue(24, other, step)          // twenty minutes after minute 4
	_, err := w.store.ExpireLeases(w.ctx, minute(40))
	w.must(err)
	w.now = minute(41)
	done := store.Completion{Outcome: protocol.OutcomeFailed, Summary: "late"}
	if err := w.store.Complete(w.ctx, w.worker, lost.LeaseRef, done); err == nil {
		t.Fatal("a result of a lost lease was taken")
	}
	// A timer is waited for, and a job without a cause has none to trace.
	enqueue(42, item, timer)
	enqueue(43, other, 0)

	got := w.report(0, 60, "")
	median, longest := minutes(15), minutes(20)
	if want := (Wait{Sessions: 2, Median: &median, Max: &longest}); !reflect.DeepEqual(got.EventToLease, want) {
		t.Errorf("wait %+v", got.EventToLease)
	}
	if got.RefusedLost == nil || *got.RefusedLost != 1 {
		t.Errorf("refused %v", got.RefusedLost)
	}
	found := map[string]int{}
	for _, c := range got.Events {
		found[c.Source+" "+c.Type] = c.Count
	}
	if found["github checks.completed"] != 1 || found["github item.accepted"] != 1 || found["dispatcher job.leased"] != 4 {
		t.Errorf("events %v", found)
	}
	one := w.report(0, 60, repo)
	if one.EventToLease.Sessions != 1 || *one.EventToLease.Max != minutes(10) || *one.RefusedLost != 1 {
		t.Errorf("one repository: %+v, refused %d", one.EventToLease, *one.RefusedLost)
	}
	if r := w.report(0, 60, "GravionLabs/other"); r.RefusedLost == nil || *r.RefusedLost != 0 {
		t.Errorf("no lost lease of the other repository is a zero: %v", r.RefusedLost)
	}
}

func TestTheCallsOfTheDispatcher(t *testing.T) {
	w := newWorld(t)
	record := func(from, to int, calls string) {
		w.log(minute(to), store.NewEvent{Source: store.SourceDispatcher, Type: store.EventGitHubCalls,
			Payload: []byte(fmt.Sprintf(`{"since":%q,"calls":[%s]}`, minute(from).Format(time.RFC3339), calls))})
	}
	const issues = `{"route":"GET /issues","token":"installation:o/r","calls":5,"not_modified":4}`
	record(-120, -60, issues) // before the period
	record(-30, 30, issues)
	record(30, 90, issues+`,{"route":"GET /a","token":"app","calls":1,"not_modified":0}`)
	record(90, 100, issues) // after it

	got := w.report(0, 60, "").Calls
	want := &Calls{From: minute(-30), To: minute(90), Counted: minutes(120), Routes: []events.Call{
		{Route: "GET /a", Token: "app", Calls: 1},
		{Route: "GET /issues", Token: "installation:o/r", Calls: 10, NotModified: 8},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("calls %+v, want %+v", got, want)
	}
}

func TestTheGreatestUseOfTheQuotaPerWindow(t *testing.T) {
	w := newWorld(t)
	// The day begins at 10:00. The window to 11:00 is read to its end, that to
	// 12:00 only early, that to 13:00 reaches out of the period.
	w.quota(minute(1), 100, 5000, minute(60))
	w.quota(minute(57), 2500, 5000, minute(60))
	w.quota(minute(58), 2400, 5000, minute(60))
	w.quota(minute(70), 2499, 5000, minute(120))
	w.quota(minute(125), 7, 5000, minute(180))
	// Nothing used: no window has begun.
	w.quota(minute(126), 0, 5000, minute(186))

	r := w.report(0, 150, repo)
	want := []Window{
		{Reset: minute(60), Used: 2500, Limit: 5000, High: true},
		{Reset: minute(120), Used: 2499, Limit: 5000, Partial: true},
		{Reset: minute(180), Used: 7, Limit: 5000, Partial: true},
	}
	if !reflect.DeepEqual(r.Quota.Core, want) || r.Quota.GraphQL != nil {
		t.Errorf("quota %+v", r.Quota)
	}
	var b bytes.Buffer
	w.must(r.Markdown(&b))
	for _, row := range []string{
		"| core | 2030-01-02 11:00 | 2500 | 5000 | **2,500 or more** |",
		"| core | 2030-01-02 12:00 | 2499 | 5000 | seen in part |",
		"also what is not of partition", "| graphql | missing |",
	} {
		if !strings.Contains(b.String(), row) {
			t.Errorf("no %q in\n%s", row, b.String())
		}
	}
}

func TestAReportOverThousandsOfEventsAnswersInSeconds(t *testing.T) {
	w := newWorld(t)
	// A full day: 200 items with a session each, and 50,000 other events.
	for n := range 200 {
		item := store.ItemRef{Repo: repo, Number: n + 1}
		w.accept(n, item)
		job := w.start(n, item, "implement")
		w.must(w.store.Complete(w.ctx, w.worker, job.LeaseRef, store.Completion{Outcome: protocol.OutcomeSucceeded, Summary: "s"}))
	}
	// In several transactions: each has 10 seconds, too few for all on a loaded machine.
	const others, batch = 50000, 1000
	for first := 1; first <= others; first += batch {
		w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO events (source, key, type, item_repo, item_number, payload, created_at)
				SELECT 'worker:owner/mac', 'bulk/' || n, 'step.started', $1, 1 + n % 200, '{"step":{"name":"Bash"}}', $2::timestamptz + n * interval '1 second'
				FROM generate_series($3::int, $4::int) n`, repo, day, first, first+batch-1)
			return err
		}))
	}
	w.now = day.Add(24 * time.Hour)
	began := time.Now()
	r, err := Read(w.ctx, w.store, day, day.Add(24*time.Hour), "")
	took := time.Since(began)
	w.must(err)
	t.Logf("report over %d items and 50,000 events more: %s", len(r.Items), took)
	if len(r.Items) != 200 || took > 5*time.Second {
		t.Errorf("%d items in %s", len(r.Items), took)
	}
}
