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
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

const repo = "GravionLabs/sandbox"

var day = time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)

// minute is a time of the test day, in minutes after ten.
func minute(n int) time.Time { return day.Add(time.Duration(n) * time.Minute) }

// world is what a test says happened: its events, sessions and jobs, with a
// clock it sets and one worker. newWorld keeps them in memory, newStoreWorld in
// a database.
type world struct {
	t    *testing.T
	ctx  context.Context
	now  time.Time
	keys int
	ledger
	// store and worker are those of newStoreWorld only.
	store  *store.Store
	worker int64
}

// ledger is where a world keeps what happened, each at the time of its clock.
type ledger interface {
	appendEvent(at time.Time, ev store.NewEvent) (position int64, err error)
	putItem(item store.Item) error
	enqueue(at time.Time, spec store.JobSpec) error
	claim(at time.Time) (*store.ClaimedJob, error)
	heartbeat(at time.Time, ref store.LeaseRef) error
	complete(at time.Time, ref store.LeaseRef, c store.Completion) error
	expire(at time.Time) error
	dropJob(at time.Time, item store.ItemRef) error
	appendWait(wait store.JobWaiting) error
	// lastJob is the id of the job that was added last.
	lastJob() (int64, error)
	read(since, until time.Time, repo string) (Report, error)
	compared(since, until, otherSince, otherUntil time.Time) (Comparison, error)
	effectOf(q EffectQuery) (Effect, error)
	// complexity adds the figures of complexity to a report, comparedComplexity
	// to a comparison.
	complexity(r *Report) error
	comparedComplexity(c *Comparison) error
	totals(reader store.Reader, since, until time.Time, repo string) (Totals, error)
	trendsOf(reader store.Reader, since, until, now time.Time, location *time.Location, repo string) (Trends, error)
	startReplay(run store.ReplayRun, items []store.ReplayItem) error
	stopReplay(name, reason string) error
	finishReplay(name string) error
	replaysAt(now time.Time, name, other, by string) (ReplayComparison, error)
}

// newStoreWorld is a world in a migrated database, for what only the store
// decides.
func newStoreWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, ctx: context.Background(), now: day}
	pool, err := store.Connect(w.ctx, storetest.NewMigratedDatabase(t, store.Migrate))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if w.store, err = store.New(pool, store.Options{Now: func() time.Time { return w.now }}); err != nil {
		t.Fatal(err)
	}
	w.must(w.store.CreateUser(w.ctx, "owner"))
	w.must(w.store.GrantRepo(w.ctx, "owner", repo))
	w.must(w.store.GrantRepo(w.ctx, "owner", "GravionLabs/other"))
	token, err := w.store.CreateToken(w.ctx, "owner", "mac")
	w.must(err)
	id, err := w.store.Authenticate(w.ctx, token)
	w.must(err)
	w.worker = id.WorkerID
	w.must(w.store.RegisterWorker(w.ctx, w.worker, store.Registration{
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 2,
	}))
	w.ledger = &database{w}
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// log appends an event at a time and returns its position. An event without a
// key gets one of its own.
func (w *world) log(at time.Time, ev store.NewEvent) int64 {
	w.t.Helper()
	w.now = at
	if ev.Key == "" {
		w.keys++
		ev.Key = fmt.Sprintf("k/%d", w.keys)
	}
	position, err := w.appendEvent(at, ev)
	w.must(err)
	return position
}

// at appends an event of an item at a minute.
func (w *world) at(m int, item store.ItemRef, source, typ, payload string) {
	w.t.Helper()
	w.log(minute(m), store.NewEvent{Source: source, Type: typ, Item: &item, Payload: []byte(payload)})
}

func (w *world) accept(m int, item store.ItemRef) {
	w.t.Helper()
	w.at(m, item, events.SourceGitHub, events.ItemAccepted, `{"number":1}`)
	w.step(m, item, flow.StepImplement)
}

func (w *world) step(m int, item store.ItemRef, to string) {
	w.t.Helper()
	w.at(m, item, store.SourceDispatcher, flow.EventStepChanged, `{"to":"`+to+`"}`)
}

// put keeps an item with its flow, as the dispatcher does.
func (w *world) put(item store.Item) {
	w.t.Helper()
	w.must(w.putItem(item))
}

// queue asks for a session of an item at a minute, which no worker takes yet.
func (w *world) queue(m int, item store.ItemRef, role string) {
	w.t.Helper()
	w.now = minute(m)
	w.must(w.enqueue(w.now, jobSpec(item, role)))
}

func jobSpec(item store.ItemRef, role string) store.JobSpec {
	return store.JobSpec{User: "owner", Item: item, Session: protocol.Session{
		Role: role, Tier: "standard", Harness: "claude", Prompt: "p", Base: "main", Ref: "main",
	}}
}

// take lets the worker take the job that waits.
func (w *world) take() *store.ClaimedJob {
	w.t.Helper()
	job, err := w.claim(w.now)
	w.must(err)
	if job == nil {
		w.t.Fatal("no job")
	}
	return job
}

// start leases a session of an item at a minute.
func (w *world) start(m int, item store.ItemRef, role string) *store.ClaimedJob {
	w.t.Helper()
	w.queue(m, item, role)
	return w.take()
}

// keepAlive renews the lease of a session each minute to shortly before a
// minute, and sets the clock to it.
func (w *world) keepAlive(m int, job *store.ClaimedJob) {
	w.t.Helper()
	for w.now.Before(minute(m).Add(-time.Minute)) {
		w.now = w.now.Add(time.Minute)
		w.must(w.heartbeat(w.now, job.LeaseRef))
	}
	w.now = minute(m)
}

// end completes a session at a minute. A negative cost is not known.
func (w *world) end(m int, job *store.ClaimedJob, outcome protocol.Outcome, cost float64) {
	w.t.Helper()
	w.keepAlive(m, job)
	c := store.Completion{Outcome: outcome, Summary: "s"}
	if cost >= 0 {
		c.Usage = &protocol.Usage{CostUSD: &cost}
	}
	w.done(job, c)
}

// done completes a session now.
func (w *world) done(job *store.ClaimedJob, c store.Completion) {
	w.t.Helper()
	w.must(w.complete(w.now, job.LeaseRef, c))
}

func (w *world) report(from, to int, repo string) Report {
	w.t.Helper()
	r, err := w.read(minute(from), minute(to), repo)
	w.must(err)
	return r
}

func (r Report) item(t *testing.T, number int) Item {
	t.Helper()
	for _, i := range r.Items {
		if i.Number == number {
			return i
		}
	}
	t.Fatalf("no item %d in %+v", number, r.Items)
	return Item{}
}

func minutes(n int) Seconds { return Seconds(time.Duration(n) * time.Minute) }

func ref(n int) store.ItemRef { return store.ItemRef{Repo: repo, Number: n} }

// delivered lets partition deliver an item: 20 minutes, 12 of them working.
func delivered(w *world) {
	w.accept(0, ref(1))
	w.end(7, w.start(2, ref(1), flow.RoleImplement), protocol.OutcomeSucceeded, 1.25)
	w.step(7, ref(1), flow.StepReview)
	w.at(8, ref(1), store.SourceDispatcher, flow.EventPullRead, `{"conflict":true}`)
	w.step(8, ref(1), flow.StepFix)
	fix := w.start(9, ref(1), flow.RoleFix)
	w.periodEndsHere(10)
	w.end(12, fix, protocol.OutcomeSucceeded, 0.5)
	w.step(12, ref(1), flow.StepReview)
	w.end(17, w.start(13, ref(1), flow.RoleReview), protocol.OutcomeSucceeded, -1)
	w.step(17, ref(1), flow.StepMerge)
	w.at(18, ref(1), store.SourceDispatcher, flow.EventMergeRefused, `{"reason":"checks_pending"}`)
	w.at(20, ref(1), store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(20, ref(1), flow.StepMerged)
	w.at(21, ref(1), events.SourceGitHub, events.PullMerged, `{"pull":9}`)
}

func TestTheReportOfADeliveredItem(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	r := w.report(0, 60, "")
	i := r.item(t, 1)
	if i.Outcome != Merged || i.Lead == nil || *i.Lead != minutes(20) || i.Working != minutes(12) || i.Waiting != minutes(8) {
		t.Errorf("item %+v", i)
	}
	if !reflect.DeepEqual(i.Sessions, map[string]int{"implement": 1, "fix": 1, "review": 1}) || i.ReviewRounds != 1 || i.Conflicts != 1 {
		t.Errorf("sessions %v, %d rounds, %d conflicts", i.Sessions, i.ReviewRounds, i.Conflicts)
	}
	if i.Cost.USD == nil || *i.Cost.USD != 1.75 || i.Cost.Unknown != 1 {
		t.Errorf("cost %s, want the unknown one named", i.Cost)
	}
	if per := r.Totals.ConflictsPerMerged; per == nil || *per != 1 {
		t.Errorf("conflicts per merged item %v, want 1", per)
	}
	var md bytes.Buffer
	if err := r.Markdown(&md); err != nil || !strings.Contains(md.String(), "| Conflicts per merged item | 1.00 |") {
		t.Errorf("markdown %v: %s", err, md.String())
	}
	if before := w.report(0, 10, "").Totals.ConflictsPerMerged; before != nil {
		t.Errorf("conflicts per merged item %v with none merged", *before)
	}
	if r.Totals.Merged != 1 || r.Totals.MergedByHand != 0 || *r.Totals.MedianLead != minutes(20) || r.Totals.DoubleTakes != 0 {
		t.Errorf("totals %+v", r.Totals)
	}
	want := Worker{Worker: "owner/mac", Sessions: 3, Slots: 2, Active: minutes(15), Busy: minutes(12), Average: 0.8, Peak: 1}
	if len(r.Workers) != 1 || r.Workers[0] != want {
		t.Errorf("workers %+v, want %+v", r.Workers, want)
	}
}

// Times are cut to the period, and a session counts where it started, so the
// figures of two periods in a row add up.
func TestAPeriodCutsTimesAndCountsASessionOnce(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	first, second := w.report(0, 10, "").item(t, 1), w.report(10, 60, "").item(t, 1)
	if first.Outcome != Open || first.Step != flow.StepFix || first.MergedAt != nil {
		t.Errorf("at minute 10 the item is %+v", first)
	}
	if first.Working+second.Working != minutes(12) || first.Waiting+second.Waiting != minutes(8) {
		t.Errorf("working %v and %v, waiting %v and %v", first.Working, second.Working, first.Waiting, second.Waiting)
	}
	if first.Sessions["fix"] != 1 || second.Sessions["fix"] != 0 || second.Sessions["review"] != 1 {
		t.Errorf("sessions %v, then %v", first.Sessions, second.Sessions)
	}
	// The fix still ran at minute 10, so its cost is not missing there.
	if first.Cost.USD == nil || *first.Cost.USD != 1.25 || first.Cost.Unknown != 0 {
		t.Errorf("cost at minute 10: %s", first.Cost)
	}
	if late := w.report(21, 60, ""); late.Totals.Merged != 0 {
		t.Errorf("the merge of the period before counts again: %+v", late.Totals)
	}
}

func TestAHandoverAndWhatAPersonMadeOfIt(t *testing.T) {
	w := newWorld(t)
	handOver := func(m, n int) {
		w.end(m, w.start(m-3, ref(n), flow.RoleImplement), protocol.OutcomeCancelled, -1)
		w.step(m, ref(n), flow.StepHandover)
		w.at(m, ref(n), store.SourceDispatcher, trackerWrite, `{"id":"x","action":{"kind":"handover","reason":"the budget | is\nused","code":"budget_used"}}`)
	}
	for n := range 3 {
		w.accept(n, ref(n+1))
		handOver(10+4*n, n+1)
	}
	// 1 stays with the person; 2 is merged by hand on v1, without a step
	// change; 3 is given back and merged by partition.
	w.at(40, ref(2), events.SourceGitHub, events.PullMerged, `{"pull":9}`)
	w.step(50, ref(3), flow.StepReview)
	w.at(55, ref(3), store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(55, ref(3), flow.StepMerged)

	r := w.report(0, 60, "")
	for n, want := range []string{HandedOver, MergedByHand, Merged} {
		if i := r.item(t, n+1); i.Outcome != want {
			t.Errorf("item %d: %s, want %s", n+1, i.Outcome, want)
		}
	}
	// Accepted at 2, with a person from 18 to 50, merged at 55.
	if i := r.item(t, 3); *i.Lead != minutes(53) || i.Working+i.Waiting != minutes(21) {
		t.Errorf("item given back: lead %v, working %v, waiting %v", *i.Lead, i.Working, i.Waiting)
	}
	got := r.Totals
	if got.Handovers != 3 || got.HandedOver != 1 || got.MergedByHand != 1 || got.Merged != 1 || got.Stopped != 3 {
		t.Errorf("totals %+v", got)
	}
	if got.Cost.USD != nil || got.Cost.Unknown != 3 || got.Cost.String() != "unknown" {
		t.Errorf("cost %+v, want it unknown and not free", got.Cost)
	}
	var b bytes.Buffer
	w.must(r.Markdown(&b))
	if !strings.Contains(b.String(), `| GravionLabs/sandbox#1 | the budget \| is used |`) {
		t.Errorf("no reason in\n%s", b.String())
	}
}

func TestAnAnsweredReportIsClosedAndStops(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.step(1, ref(1), flow.StepPublish)
	w.step(11, ref(1), flow.StepDone)
	i := w.report(0, 60, "").item(t, 1)
	if i.Outcome != Closed || i.Working+i.Waiting != minutes(11) {
		t.Errorf("%s, working %v, waiting %v", i.Outcome, i.Working, i.Waiting)
	}
}

func TestALostLeaseCountsAndItsLateUsageToo(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	lost := w.start(1, ref(1), flow.RoleImplement)
	w.now = minute(20)
	w.must(w.expire(w.now))
	if got := w.report(0, 30, "").Totals; got.LeaseLosses != 1 || got.Cost.Unknown != 1 {
		t.Errorf("totals %+v", got)
	}
	cost := 2.0
	if err := w.complete(w.now, lost.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Usage: &protocol.Usage{CostUSD: &cost},
	}); err == nil {
		t.Fatal("the result of a lost lease was taken")
	}
	if got := w.report(0, 30, "").Totals.Cost.String(); got != "$2.00" {
		t.Errorf("cost %s, want that of the refused result", got)
	}
}

func TestRepairSessionsAreCountedWithWhatTheyGaveBack(t *testing.T) {
	w := newWorld(t)
	repair := func(from, n int, to string, cost float64) {
		w.at(from, ref(n), store.SourceDispatcher, flow.EventStepChanged, `{"from":"merge","to":"repair"}`)
		w.end(from+2, w.start(from, ref(n), flow.RoleRepair), protocol.OutcomeSucceeded, cost)
		w.at(from+2, ref(n), store.SourceDispatcher, flow.EventStepChanged, `{"from":"repair","to":"`+to+`"}`)
	}
	for n := 1; n <= 3; n++ {
		w.accept(0, ref(n))
	}
	repair(10, 1, flow.StepMerge, 0.5)
	repair(20, 2, flow.StepHandover, 0.25)
	repair(30, 3, flow.StepReview, -1)
	r := w.report(0, 60, "")
	if got := r.Totals.Repairs; got.Sessions != 3 || got.GaveBack != 2 || got.Cost.String() != "$0.75 and 1 unknown" {
		t.Errorf("repairs %+v", got)
	}
	if got := w.report(15, 60, "").Totals.Repairs; got.Sessions != 2 || got.GaveBack != 1 {
		t.Errorf("repairs of a later period %+v", got)
	}
	var b bytes.Buffer
	w.must(r.Markdown(&b))
	if want := "| Repair sessions | 3, 2 gave the item back, cost $0.75 and 1 unknown |"; !strings.Contains(b.String(), want) {
		t.Errorf("no %q in\n%s", want, b.String())
	}
}

func TestTheRepositoryFiltersEverything(t *testing.T) {
	w := newStoreWorld(t)
	delivered(w)
	other := store.ItemRef{Repo: "GravionLabs/other", Number: 1}
	w.accept(22, other)
	w.end(26, w.start(23, other, flow.RoleImplement), protocol.OutcomeSucceeded, 4)
	if all := w.report(0, 60, ""); len(all.Items) != 2 || all.Workers[0].Sessions != 4 {
		t.Errorf("every repository: %+v", all)
	}
	r := w.report(0, 60, other.Repo)
	if len(r.Items) != 1 || r.Items[0].Repo != other.Repo || r.Workers[0].Sessions != 1 || r.Totals.Cost.String() != "$4.00" {
		t.Errorf("one repository: %+v", r)
	}
	if _, err := Read(w.ctx, w.store, minute(5), minute(5), ""); err == nil {
		t.Error("an empty period is accepted")
	}
}

// The store refuses two live leases of an item, so the check of the report is
// tested without it.
func TestOverlappingLeasesAreDoubleTakes(t *testing.T) {
	end := func(n int) *time.Time { at := minute(n); return &at }
	sessions := []store.SessionRecord{
		{Lease: 1, Item: ref(1), Worker: "owner/mac", LeasedAt: minute(0), ReleasedAt: end(10)},
		{Lease: 2, Item: ref(1), Worker: "owner/server", LeasedAt: minute(9), ReleasedAt: end(12)},
		{Lease: 3, Item: ref(1), Worker: "owner/mac", LeasedAt: minute(12)},
	}
	item := ref(1)
	r, err := build(store.Records{Sessions: sessions, Events: []store.Event{
		{Position: 1, Type: events.ItemAccepted, Item: &item, Time: minute(0), Payload: []byte(`{}`)},
	}}, minute(0), minute(20), "")
	if err != nil {
		t.Fatal(err)
	}
	// Two sessions at the same time are one time of working.
	if r.Totals.DoubleTakes != 1 || r.Items[0].Working != minutes(20) {
		t.Errorf("double takes %d, working %v", r.Totals.DoubleTakes, r.Items[0].Working)
	}
}

func TestTheFormats(t *testing.T) {
	usd := 1.5
	lead := Seconds(65*time.Minute + 29*time.Second)
	at := minute(3)
	r := Report{
		Since: minute(0), Until: minute(90), Repo: repo,
		Totals: Totals{Merged: 1, MedianLead: &lead, Sessions: map[string]int{"fix": 1, "implement": 2, "audit": 1}, Cost: Cost{USD: &usd, Unknown: 2}},
		Items: []Item{
			{Repo: repo, Number: 7, Outcome: Merged, AcceptedAt: &at, MergedAt: &at, Lead: &lead, Working: Seconds(61 * time.Second), Sessions: map[string]int{"implement": 2}, Cost: Cost{USD: &usd}},
			{Repo: repo, Number: 8, Outcome: Open, Step: flow.StepReview, Sessions: map[string]int{}},
		},
		Workers: []Worker{{Worker: "owner/mac", Sessions: 3, Slots: 4, Busy: minutes(30), Active: minutes(20), Average: 1.5, Peak: 2}},
	}
	var b bytes.Buffer
	if err := r.Markdown(&b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Period: 2030-01-02 10:00 to 2030-01-02 11:30 UTC, GravionLabs/sandbox\n",
		"| Median time from accepted to merged | 1h05m |",
		"| Sessions | 2 implement, 1 fix, 1 audit |",
		"| Cost | $1.50 and 2 unknown |",
		"| owner/mac | 3 | 30m00s | 20m00s | 1.5 | 2 | 4 |",
		"| GravionLabs/sandbox#7 | merged | 1h05m | 1m01s | 0m00s | 2 implement | 0 | 0 | $1.50 |",
		"| GravionLabs/sandbox#8 | open: review | - | 0m00s | 0m00s | 0 | 0 | 0 | - |",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "Reason") {
		t.Error("a table of handovers without one")
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"lead_seconds":3929`, `"lead_seconds":null`, `"cost":{"usd":null,"sessions_without_cost":0}`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
}

func TestHowOftenAndHowLongABaseWasRed(t *testing.T) {
	w := newWorld(t)
	base := func(m int, name, typ string) {
		w.log(minute(m), store.NewEvent{Source: events.SourceGitHub, Type: typ, Payload: []byte(`{"repo":"` + name + `"}`)})
		w.inRepoEvents()
	}
	const other = "GravionLabs/other"
	base(0, repo, events.BaseRed)
	base(10, repo, events.BaseGreen)
	base(20, other, events.BaseRed)
	base(30, repo, events.BaseRed)
	base(35, repo, events.BaseGreen)
	base(70, repo, events.BaseRed)

	// The first red began before the period, the last after it.
	got := w.report(5, 60, "").Bases
	want := []Base{
		{Repo: other, Times: 1, Red: minutes(40), RedAtEnd: true},
		{Repo: repo, Times: 2, Red: minutes(10)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("bases %+v, want %+v", got, want)
	}
	var b bytes.Buffer
	w.must(w.report(5, 60, "").Markdown(&b))
	for _, row := range []string{"| GravionLabs/other | 1 | 40m00s | red |", "| GravionLabs/sandbox | 2 | 10m00s | green |"} {
		if !strings.Contains(b.String(), row) {
			t.Errorf("no %q in\n%s", row, b.String())
		}
	}
}

// Only the conflicts of merged items count, over the number of merged items.
func TestConflictsPerMergedItemLeaveOutOpenItems(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	w.accept(30, ref(2))
	w.step(31, ref(2), flow.StepMerged)
	w.accept(32, ref(3))
	w.at(33, ref(3), store.SourceDispatcher, flow.EventPullRead, `{"conflict":true}`)
	r := w.report(0, 60, "")
	if per := r.Totals.ConflictsPerMerged; r.Totals.Conflicts != 2 || per == nil || *per != 0.5 {
		t.Errorf("%d conflicts, %v per merged item; want 2 and 0.5", r.Totals.Conflicts, per)
	}
}

func TestFlakyChecksWithTheFixSessionsOfAHeadThatPassedUnchanged(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.end(4, w.start(1, ref(1), flow.RoleFix), protocol.OutcomeSucceeded, 1)
	w.end(9, w.start(6, ref(1), flow.RoleFix), protocol.OutcomeSucceeded, 1)
	w.end(19, w.start(16, ref(1), flow.RoleFix), protocol.OutcomeSucceeded, 1)
	flaky := func(m int, check, commit string, failed time.Time) {
		w.now = minute(m)
		data, err := json.Marshal(events.FlakyCheck{Repo: repo, Check: check, Commit: commit, Pull: 9, Item: 1, FailedAt: failed})
		w.must(err)
		w.log(w.now, store.NewEvent{Source: events.SourceGitHub, Key: events.FlakyKey(repo, commit, check), Type: events.CheckFlaky, Payload: data})
		w.inRepoEvents()
	}
	flaky(12, "test", "a", minute(5))
	flaky(30, "test", "b", minute(25))

	r := w.report(0, 60, "")
	want := []Flaky{{Repo: repo, Check: "test", Commits: []string{"a", "b"}, FixSessions: 1}}
	if !reflect.DeepEqual(r.Flaky, want) {
		t.Errorf("flaky %+v, want %+v", r.Flaky, want)
	}
	var md bytes.Buffer
	if err := r.Markdown(&md); err != nil || !strings.Contains(md.String(), "| `test` | "+repo+" | 2 | 1 |") {
		t.Errorf("markdown %v: %s", err, md.String())
	}
	if after := w.report(40, 60, "").Flaky; len(after) != 0 {
		t.Errorf("flaky of another period %+v", after)
	}
}

func TestTheTotalsAreOfTheVisibleItems(t *testing.T) {
	w := newStoreWorld(t)
	delivered(w)
	whole := w.report(0, 60, "").Totals
	totals := func(reader store.Reader) Totals {
		t.Helper()
		got, err := ReadTotals(w.ctx, w.store, reader, map[string]string{repo: "owner"}, minute(0), minute(60), "")
		w.must(err)
		return got
	}
	// No item is stored yet, so nobody sees one.
	if got := totals(store.Reader{All: true}); got.Merged != 0 || got.MedianLead != nil || got.Cost.USD != nil {
		t.Errorf("without a stored item: %+v", got)
	}
	w.put(store.Item{Ref: ref(1), FlowName: "default", FlowVersion: 1, Step: flow.StepMerged})
	got := totals(store.Reader{User: "owner"})
	if !reflect.DeepEqual(got, whole) || got.Cost.Known() != 2 || got.Cost.Unknown != 1 {
		t.Errorf("owner: %+v, want %+v", got, whole)
	}
	if got := totals(store.Reader{User: "guest"}); got.Merged != 0 || got.Cost.Known()+got.Cost.Unknown != 0 {
		t.Errorf("another user: %+v", got)
	}
}

func TestAMergeThatWasTakenBackCountsApart(t *testing.T) {
	w := newWorld(t)
	for n := 1; n <= 3; n++ {
		w.accept(n, ref(n))
		w.step(n+1, ref(n), flow.StepImplement)
		w.at(10, ref(n), store.SourceDispatcher, flow.EventMergeDone, `{}`)
		w.step(10, ref(n), flow.StepMerged)
	}
	w.periodEndsHere(15)
	reverted := `{"pull":1,"revert_pull":2}`
	w.at(20, ref(1), store.SourceDispatcher, events.ItemReverted, reverted)
	w.at(20, ref(2), store.SourceDispatcher, events.ItemReverted, reverted)
	w.accept(30, ref(2))
	w.step(31, ref(2), flow.StepImplement)

	r := w.report(0, 60, repo)
	if r.Totals.Merged != 1 || r.Totals.Reverted != 2 || r.Totals.Open != 1 {
		t.Errorf("totals %+v, want 1 merged, 2 taken back and 1 open", r.Totals)
	}
	if i := r.item(t, 1); i.Outcome != Reverted || i.Lead != nil {
		t.Errorf("item 1 %+v", i)
	}
	if i := r.item(t, 2); i.Outcome != Open || i.MergedAt != nil || !i.AcceptedAt.Equal(minute(30)) {
		t.Errorf("item 2 %+v, want it open since it was accepted again", i)
	}
	if r.Defects.MergedItems != 2 {
		t.Errorf("merged items of the faults %d, want the merged one and the one taken back", r.Defects.MergedItems)
	}
	var b bytes.Buffer
	w.must(r.Markdown(&b))
	if !strings.Contains(b.String(), "| Taken back in the period | 2 |") {
		t.Errorf("markdown:\n%s", b.String())
	}
	// Before the revert it was merged.
	if before := w.report(0, 15, repo); before.Totals.Merged != 3 || before.Totals.Reverted != 0 {
		t.Errorf("totals %+v", before.Totals)
	}
}

func TestSelfReleasedRepairsOfARedBaseAreCounted(t *testing.T) {
	at := func(m int, typ, key, payload string) store.Event {
		return store.Event{Type: typ, Key: key, Time: minute(m), Payload: []byte(payload)}
	}
	merged, taken := minute(50), true
	out := Report{Items: []Item{
		{Repo: repo, Number: 1, Outcome: Merged, MergedAt: &merged, inPeriod: true},
		{Repo: repo, Number: 2, Outcome: Reverted, takenBack: taken},
	}}
	base := `{"repo":"` + repo + `"}`
	repair := func(phase string, issue int, extra string) string {
		return fmt.Sprintf(`{"repo":%q,"phase":%q,"issue":%d%s}`, repo, phase, issue, extra)
	}
	err := selfRepairs(&out, store.Records{RepoEvents: []store.Event{
		at(10, events.BaseRed, "red1", base), at(11, events.RedRepairReleased, "r1", repair("red1", 1, "")),
		at(40, events.BaseGreen, "green1", base),
		at(60, events.BaseRed, "red2", base), at(61, events.RedRepairReleased, "r2", repair("red2", 2, "")),
		at(70, events.BaseGreen, "green2", base),
		// Neither a proposal nor a withdrawn one is a repair.
		at(80, events.RedRepairReleased, "r3", repair("red3", 3, `,"proposed":true`)),
		at(90, events.RedRepairReleased, "r4", repair("red4", 4, "")),
		at(91, events.RedRepairWithdrawn, "w4", repair("red4", 4, "")),
	}}, span{minute(0), minute(100)})
	if err != nil {
		t.Fatal(err)
	}
	got := out.Totals
	if got.SelfRepairs != 2 || got.SelfRepairsMerged != 1 || got.SelfRepairsTakenBack != 1 || got.SelfRepairRed != minutes(40) {
		t.Errorf("totals %+v", got)
	}
}
