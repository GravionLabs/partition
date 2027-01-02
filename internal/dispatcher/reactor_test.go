package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	headA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// reactEnv is a store with a reaction loop, a fake tracker and code host and
// one registered worker.
type reactEnv struct {
	*env
	reactor *Reactor
	// routineOpts is what the routines of the reactor were given.
	routineOpts RoutineOptions
	tracker     *fake.Tracker
	host        *fake.CodeHost
	worker      int64
}

func newReactEnv(t *testing.T, opts ReactorOptions, tags ...string) *reactEnv {
	t.Helper()
	return newReactOn(t, newEnv(t, Options{}), opts, tags...)
}

// newRoutineEnv is newReactEnv with what the routines need.
func newRoutineEnv(t *testing.T, opts ReactorOptions, of RoutineOptions) *reactEnv {
	t.Helper()
	return newRoutinesOn(t, newEnv(t, Options{}), opts, of)
}

// newReactOn is a reaction loop on the store of a server.
func newReactOn(t *testing.T, e *env, opts ReactorOptions, tags ...string) *reactEnv {
	t.Helper()
	return newRoutinesOn(t, e, opts, RoutineOptions{}, tags...)
}

// newRoutinesOn is newReactOn with what the routines need.
func newRoutinesOn(t *testing.T, e *env, opts ReactorOptions, of RoutineOptions, tags ...string) *reactEnv {
	t.Helper()
	tracker := fake.NewTracker(e.store)
	opts.Store = e.store
	if opts.Route == nil {
		opts.Route = fixedRoute("default", flow.DefaultPolicy("owner", "main"))
	}
	if opts.Tracker == nil {
		opts.Tracker = tracker
	}
	host := fake.NewCodeHost(e.store)
	if opts.CodeHost == nil {
		opts.CodeHost = host
	}
	if opts.Gate == nil {
		opts.Gate = host
	}
	if opts.Sync == nil {
		opts.Sync = host
	}
	if of.Onboard == nil {
		of.Onboard = host
	}
	if opts.Now == nil {
		opts.Now = e.clock.Now
	}
	r, err := NewReactor(opts, of)
	if err != nil {
		t.Fatal(err)
	}
	token := e.token("owner", "mac", repo)
	id, err := e.store.Authenticate(e.ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, store.Registration{
		Tags: tags, Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return &reactEnv{env: e, reactor: r, routineOpts: of, tracker: tracker, host: host, worker: id.WorkerID}
}

// newRoutines makes the routines of the reactor anew, as after a restart.
func (e *reactEnv) newRoutines() {
	e.reactor.runner = newRunner(routines(e.reactor, e.routineOpts), e.reactor.now, e.reactor.sweep, e.reactor.log)
}

// fixedRoute routes every repository to one flow and policy.
func fixedRoute(name string, policy flow.Policy) func(string, []string) (string, int, flow.Policy, error) {
	return func(string, []string) (string, int, flow.Policy, error) { return name, 0, policy, nil }
}

// repairOff routes to the default flow with a policy whose prompt for a repair
// is blank, so that none starts.
func repairOff() ReactorOptions {
	policy := flow.DefaultPolicy("owner", "main")
	policy.Prompts = map[string]string{flow.RoleRepair: " "}
	return ReactorOptions{Route: fixedRoute("default", policy)}
}

func ref(number int) store.ItemRef { return store.ItemRef{Repo: repo, Number: number} }

func (e *reactEnv) react() {
	e.t.Helper()
	if err := e.reactor.ProcessAll(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

// take claims the next job; it must be there.
func (e *reactEnv) take() *store.ClaimedJob {
	e.t.Helper()
	job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1})
	if err != nil || job == nil {
		e.t.Fatalf("claim: %+v, %v", job, err)
	}
	return job
}

func (e *reactEnv) none() {
	e.t.Helper()
	if job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1}); err != nil || job != nil {
		e.t.Fatalf("claim: %+v, %v; want no job", job, err)
	}
}

func (e *reactEnv) finish(job *store.ClaimedJob, result string) {
	e.t.Helper()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(result), Summary: "done",
	}); err != nil {
		e.t.Fatal(err)
	}
}

// fail ends a session as failed.
func (e *reactEnv) fail(job *store.ClaimedJob, summary string) {
	e.t.Helper()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{Outcome: protocol.OutcomeFailed, Summary: summary}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) itemState(number int) store.Item {
	e.t.Helper()
	item, err := e.store.GetItem(e.ctx, ref(number))
	if err != nil {
		e.t.Fatal(err)
	}
	return item
}

func (e *reactEnv) writes() []string {
	var out []string
	for _, w := range e.tracker.Writes() {
		out = append(out, w.Kind+" "+w.Text)
	}
	return out
}

// askWrite appends the request of a tracker write, as a decision does.
func (e *reactEnv) askWrite(number int, action string) {
	e.t.Helper()
	item := ref(number)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "write/asked", Type: events.TrackerWrite, Item: &item,
		Payload: json.RawMessage(`{"id":"write/asked","action":` + action + `}`),
	}); err != nil {
		e.t.Fatal(err)
	}
}

func TestTheReactionLoopDeliversAnItemWithoutGitHub(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{}, "gpu")
	if err := e.tracker.Accept(e.ctx, ref(7), "gpu"); err != nil {
		t.Fatal(err)
	}
	e.react()

	implement := e.take()
	s := implement.Session
	if s.Role != "implement" || s.Ref != "agent/7-delivery" || s.Base != "main" || s.Tier != "standard" ||
		s.ResultSchema != protocol.ResultPullRequest || implement.User != "owner" || !strings.Contains(s.Prompt, "issue #7") {
		t.Errorf("implement session %+v", s)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE args->'needs' = '["gpu"]'`); n != 1 {
		t.Errorf("the job does not need the item's required tag")
	}
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()

	review := e.take()
	if review.Session.Role != "review" || review.Session.Ref != headA || review.Session.Tier != "strong" ||
		review.Session.ResultSchema != protocol.ResultVerdict {
		t.Errorf("review session %+v", review.Session)
	}
	e.finish(review, `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"add a test"}]}`)
	e.react()

	fix := e.take()
	if fix.Session.Role != "fix" || fix.Session.Ref != "agent/7-delivery" || !strings.Contains(fix.Session.Prompt, "- add a test") {
		t.Errorf("fix session %+v", fix.Session)
	}
	if err := e.host.Push(e.ctx, ref(7), 12, headB, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(fix, `{"branch":"agent/7-delivery","head_commit":"`+headB+`"}`)
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.react()

	again := e.take()
	if again.Session.Role != "review" || again.Session.Ref != headB {
		t.Errorf("second review %+v", again.Session)
	}
	e.finish(again, `{"verdict":"approve","commit":"`+headB+`","findings":[],`+evidence+`}`)
	e.react()
	e.none()

	item := e.itemState(7)
	if item.Step != flow.StepMerged || item.SessionsUsed != 2 || item.FlowName != "default" || item.FlowVersion != 21 {
		t.Errorf("item %+v", item)
	}
	if got := e.host.Merges(); !reflect.DeepEqual(got, []fake.Merge{{Repo: repo, Pull: 12, Head: headB, Method: "squash"}}) {
		t.Errorf("merges %+v, want headB once with squash", got)
	}
	all := e.item(7)
	if last := all[len(all)-1].Position; item.ProcessedPosition != last {
		t.Errorf("processed %d, last event %d", item.ProcessedPosition, last)
	}
	var merge []store.Event
	for _, ev := range all {
		if ev.Type == EventMergeRequested {
			merge = append(merge, ev)
		}
	}
	if len(merge) != 1 || !strings.Contains(string(merge[0].Payload), headB) || !strings.Contains(string(merge[0].Payload), "checks-green") {
		t.Errorf("merge requests %+v", merge)
	}
	if got := e.writes(); len(got) != 0 {
		t.Errorf("tracker writes %q, want none", got)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventStepChanged); n != 6 {
		t.Errorf("%d step changes, want 6", n)
	}
	// The merge answer and the merged event of GitHub are both in the log;
	// the later of the two changes nothing.
	if n := e.count(`SELECT count(*) FROM events WHERE type IN ($1, $2)`, flow.EventMergeDone, events.PullMerged); n != 2 {
		t.Errorf("%d merge answers and merged events, want 2", n)
	}
}

func TestLostLeasesCountAndTheSixthSessionIsNeverStarted(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	var tiers []string
	for range 5 {
		job := e.take()
		tiers = append(tiers, job.Session.Tier)
		e.clock.Advance(2 * time.Minute)
		if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	e.none()
	if want := []string{"standard", "standard", "standard", "strong", "strong"}; !slices.Equal(tiers, want) {
		t.Errorf("tiers %v, want %v", tiers, want)
	}
	if n := e.count(`SELECT count(*) FROM river_job`); n != 5 {
		t.Errorf("%d jobs, want 5", n)
	}
	item := e.itemState(7)
	if item.Step != "handover" || item.SessionsUsed != 5 {
		t.Errorf("item %+v", item)
	}
	if got := e.tracker.Labels(ref(7)); !slices.Equal(got, []string{"agent:handover"}) {
		t.Errorf("labels %v", got)
	}
	var handovers []string
	for _, w := range e.tracker.Writes() {
		if w.Kind == fake.WriteHandover {
			handovers = append(handovers, w.Text)
		}
	}
	if len(handovers) != 1 || !strings.Contains(handovers[0], "budget of 5") {
		t.Errorf("handovers %q, want one with the reason", handovers)
	}
}

// A worker that is stopped twice while it runs the session of an item costs
// the item nothing: another worker may take the session, and it goes on.
func TestASessionItsWorkerStoppedRunsAgainWithoutCounting(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	for range flow.MaxCancelled - 1 {
		job := e.take()
		if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
			Outcome: protocol.OutcomeCancelled, Summary: "The worker stopped the session.",
		}); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	if item := e.itemState(7); item.Step != flow.StepImplement || item.SessionsUsed != 1 || item.FlowVersion != 21 {
		t.Errorf("item after two cancelled sessions: %+v", item)
	}
	e.finish(e.take(), `{"number":12,"branch":"agent/7-delivery","head_commit":"`+headA+`"}`)
	e.react()
	if item := e.itemState(7); item.Step != flow.StepReview || item.SessionsUsed != 1 {
		t.Errorf("item after the session succeeded: %+v", item)
	}
	if got := e.take(); got.Session.Role != flow.RoleReview {
		t.Errorf("next session %q, want the review", got.Session.Role)
	}
	e.none()
}

// What has begun is finished before another item is started, although the
// other items waited longer.
func TestAFailedSessionRunsOnceMoreAndCounts(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	first := e.take()
	e.fail(first, "No result file.")
	e.react()
	second := e.take()
	if !reflect.DeepEqual(first.Session, second.Session) {
		t.Errorf("the second try is %+v, want %+v", second.Session, first.Session)
	}
	if item := e.itemState(7); item.Step != flow.StepImplement || item.SessionsUsed != 2 {
		t.Errorf("item %+v, want two sessions used", item)
	}
	e.fail(second, "No worktree.")
	e.react()
	e.none()
	if got := e.handovers(); e.itemState(7).Step != flow.StepHandover || len(got) != 1 ||
		!strings.Contains(got[0], "No result file.") || !strings.Contains(got[0], "No worktree.") {
		t.Errorf("item %+v, handovers %q, want one with both reasons", e.itemState(7), got)
	}
}

func TestReviewsAndFixesRunBeforeNewItems(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	for _, n := range []int{7, 8, 9} {
		if err := e.tracker.Accept(e.ctx, ref(n)); err != nil {
			t.Fatal(err)
		}
	}
	e.react()
	var got []string
	take := func() *store.ClaimedJob {
		job := e.take()
		got = append(got, fmt.Sprintf("%s #%d", job.Session.Role, job.Item.Number))
		return job
	}
	e.finish(take(), `{"number":12,"branch":"agent/7-delivery","head_commit":"`+headA+`"}`)
	e.react()
	e.finish(take(), `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"a test is missing"}]}`)
	e.react()
	e.finish(take(), `{"branch":"agent/7-delivery","head_commit":"`+headB+`"}`)
	e.react()
	e.finish(take(), `{"verdict":"approve","commit":"`+headB+`",`+evidence+`}`)
	e.react()
	take()
	want := []string{"implement #7", "review #7", "fix #7", "review #7", "implement #8"}
	if !slices.Equal(got, want) {
		t.Errorf("sessions %v, want %v", got, want)
	}
}

func TestAFailedDecisionEnqueuesNothingAndTheEventIsHandledAgain(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.reactor.fault = func(context.Context, store.Tx) error { return errors.New("injected") }
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	if err := e.reactor.ProcessAll(e.ctx); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("ProcessAll = %v, want the injected error", err)
	}
	if n := e.count(`SELECT count(*) FROM river_job`); n != 0 {
		t.Errorf("%d jobs after the failed decision", n)
	}
	if n := e.count(`SELECT count(*) FROM items`); n != 0 {
		t.Errorf("the item was stored")
	}
	if got := types(e.item(7)); !slices.Equal(got, []string{events.ItemAccepted}) {
		t.Errorf("events %v, want the acceptance alone", got)
	}
	if len(e.tracker.Writes()) != 0 {
		t.Errorf("tracker writes %v", e.tracker.Writes())
	}

	e.reactor.fault = nil
	e.react()
	if n := e.count(`SELECT count(*) FROM river_job`); n != 1 {
		t.Errorf("%d jobs after the retry, want 1", n)
	}
	if item := e.itemState(7); item.Step != "implement" || item.SessionsUsed != 1 {
		t.Errorf("item %+v", item)
	}
}

func TestAFailedTrackerWriteIsRecordedAndTriedAgainOnTheNextEvent(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.tracker.Fail(errors.New("GitHub is down"))
	e.askWrite(7, `{"kind":"handover","reason":"red"}`)
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'error' = 'GitHub is down'`, events.TrackerWriteFailed); n != 1 {
		t.Errorf("%d recorded failures, want 1", n)
	}
	e.tracker.Fail(nil)
	e.react()
	if got := e.writes(); len(got) != 0 {
		t.Errorf("a write without a new event: %v", got)
	}
	e.take() // job.leased is the next event of the item
	e.react()
	if got := e.writes(); !slices.Equal(got, []string{"handover red"}) {
		t.Errorf("writes %q, want the handover once", got)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.TrackerWriteDone); n != 1 {
		t.Errorf("%d done events, want 1", n)
	}
	e.react()
	if got := e.writes(); len(got) != 1 {
		t.Errorf("writes %q after another pass, want no repeat", got)
	}
}

// slowTracker takes longer than the query timeout for a handover, then hands
// it to the fake or fails it.
type slowTracker struct {
	*fake.Tracker
	delay time.Duration
	fail  error
}

func (s slowTracker) Handover(ctx context.Context, item store.ItemRef, reason string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(s.delay):
	}
	if s.fail != nil {
		return s.fail
	}
	return s.Tracker.Handover(ctx, item, reason)
}

// slowEnv is a reaction loop on a store with a query timeout of 250 ms and a
// tracker that takes 750 ms for a handover. It runs an item to its handover.
func slowEnv(t *testing.T, fail error) *reactEnv {
	t.Helper()
	e := newReactEnv(t, ReactorOptions{})
	fast, err := store.New(e.pool, store.Options{Now: e.clock.Now, QueryTimeout: 250 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	e.reactor.store = fast
	e.reactor.tracker = slowTracker{Tracker: e.tracker, delay: 750 * time.Millisecond, fail: fail}
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	for range 5 {
		e.take()
		e.clock.Advance(2 * time.Minute)
		if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	if item := e.itemState(7); item.Step != "handover" {
		t.Fatalf("item %+v, want the handover", item)
	}
	return e
}

func TestATrackerSlowerThanTheQueryTimeoutHandsOverOnce(t *testing.T) {
	t.Parallel()
	e := slowEnv(t, nil)
	// More events of the item: a recorded handover is never written again.
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.react()
	var handovers int
	for _, w := range e.tracker.Writes() {
		if w.Kind == fake.WriteHandover {
			handovers++
		}
	}
	if handovers != 1 {
		t.Errorf("%d handover writes, want 1", handovers)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kind' = $2`, events.TrackerWriteDone, flow.ActionHandover); n != 1 {
		t.Errorf("%d recorded handovers, want 1", n)
	}
}

func TestATrackerFailureAfterTheQueryTimeoutIsRecorded(t *testing.T) {
	t.Parallel()
	e := slowEnv(t, errors.New("GitHub is slow and down"))
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'error' = 'GitHub is slow and down'`, events.TrackerWriteFailed); n != 1 {
		t.Errorf("%d recorded failures, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kind' = $2`, events.TrackerWriteDone, flow.ActionHandover); n != 0 {
		t.Errorf("%d recorded handovers, want none", n)
	}
}

func TestWithoutATrackerEveryWriteIsRecordedAsFailed(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.reactor.tracker = nil
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.askWrite(7, `{"kind":"handover","reason":"red"}`)
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'error' = $2`,
		events.TrackerWriteFailed, errNoTracker.Error()); n != 1 {
		t.Errorf("%d recorded failures, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM river_job`); n != 1 {
		t.Errorf("the job depends on the tracker: %d jobs", n)
	}
}

// recorder is a flow that records the position of every event it decides.
type recorder struct {
	version int
	mu      *sync.Mutex
	seen    *[]int64
}

func (recorder) Name() string         { return "default" }
func (r recorder) Version() int       { return r.version }
func (recorder) Roles() []string      { return nil }
func (recorder) Subscribes() []string { return []string{"tick", events.ItemAccepted} }
func (r recorder) Decide(item flow.Item, ev flow.Event, _ flow.Policy) flow.Decision {
	r.mu.Lock()
	defer r.mu.Unlock()
	*r.seen = append(*r.seen, ev.Position)
	return flow.Decision{Step: "v" + string(rune('0'+r.version))}
}

func TestOneItemIsDecidedByOneGoroutineAtATime(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var seen []int64
	flows, err := flow.NewRegistry(recorder{version: 1, mu: &mu, seen: &seen})
	if err != nil {
		t.Fatal(err)
	}
	e := newReactEnv(t, ReactorOptions{Flows: flows})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	// A pool with one connection per goroutine: while one holds the item for
	// its writes, the others wait in LockItem on the rest of the pool, so the
	// holder must not need a second connection.
	const goroutines = 4
	u, err := url.Parse(e.url)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("pool_max_conns", strconv.Itoa(goroutines))
	u.RawQuery = q.Encode()
	pool, err := store.Connect(e.ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	small, err := store.New(pool, store.Options{Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	e.reactor.store = small
	want := []int64{e.item(7)[0].Position}
	for i := range 40 {
		pos, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
			Source: "test", Key: "tick/" + string(rune('A'+i)), Type: "tick", Item: new(ref(7)),
		})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, pos)
	}
	var wg sync.WaitGroup
	for range goroutines {
		wg.Go(func() {
			if err := e.reactor.ProcessItem(e.ctx, ref(7)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if !slices.Equal(seen, want) {
		t.Errorf("decided %v, want each event once and in order %v", seen, want)
	}
}

func TestAnItemFinishesOnTheFlowVersionItStartedWith(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var seen []int64
	flows, err := flow.NewRegistry(recorder{version: 1, mu: &mu, seen: &seen}, recorder{version: 2, mu: &mu, seen: &seen})
	if err != nil {
		t.Fatal(err)
	}
	e := newReactEnv(t, ReactorOptions{Flows: flows})
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{Ref: ref(7), FlowName: "default", FlowVersion: 1, Step: flow.StepNew})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{7, 8} {
		if err := e.tracker.Accept(e.ctx, ref(n)); err != nil {
			t.Fatal(err)
		}
	}
	e.react()
	if got := e.itemState(7); got.FlowVersion != 1 || got.Step != "v1" {
		t.Errorf("the item that started on v1: %+v", got)
	}
	if got := e.itemState(8); got.FlowVersion != 2 || got.Step != "v2" {
		t.Errorf("a new item: %+v", got)
	}

	err = e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{Ref: ref(9), FlowName: "default", FlowVersion: 3, Step: flow.StepNew})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.tracker.Accept(e.ctx, ref(9)); err != nil {
		t.Fatal(err)
	}
	if err := e.reactor.ProcessAll(e.ctx); err == nil || !strings.Contains(err.Error(), "v3, which is not registered") {
		t.Errorf("ProcessAll = %v, want the unregistered version refused", err)
	}
	if got := e.itemState(9); got.ProcessedPosition != 0 {
		t.Errorf("the item on an unknown version advanced: %+v", got)
	}
}

func TestRunReactsToANotificationWithoutPolling(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{Sweep: time.Hour})
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.reactor.Run(ctx)
	}()
	defer func() { cancel(); <-done }()
	// Give the listener its connection; an earlier event would be found by
	// the first wake anyway.
	time.Sleep(200 * time.Millisecond)
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for e.count(`SELECT count(*) FROM river_job`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no job 10 s after the acceptance, with a sweep of an hour")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestNewReactorNeedsAStoreAndARoute(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	if _, err := NewReactor(ReactorOptions{Store: e.store}, RoutineOptions{}); err == nil {
		t.Error("a reactor without a route is accepted")
	}
	if _, err := NewReactor(ReactorOptions{Route: fixedRoute("default", flow.DefaultPolicy("owner", "main"))}, RoutineOptions{}); err == nil {
		t.Error("a reactor without a store is accepted")
	}
}

func TestAnUnknownFlowOrAnInvalidPolicyDecidesNothing(t *testing.T) {
	t.Parallel()
	for name, route := range map[string]func(string, []string) (string, int, flow.Policy, error){
		"unknown flow":   fixedRoute("waterfall", flow.DefaultPolicy("owner", "main")),
		"invalid policy": fixedRoute("default", flow.Policy{}),
		"no route": func(string, []string) (string, int, flow.Policy, error) {
			return "", 0, flow.Policy{}, errors.New("not listed")
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{Route: route})
			if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
				t.Fatal(err)
			}
			if err := e.reactor.ProcessAll(e.ctx); err == nil {
				t.Error("the item was decided")
			}
			if n := e.count(`SELECT count(*) FROM items`); n != 0 {
				t.Errorf("%d items stored", n)
			}
		})
	}
}

// A route by label applies to the item whose acceptance carries the label; the
// others get the default route.
func TestARouteByLabelAppliesAtAcceptance(t *testing.T) {
	t.Parallel()
	route := func(_ string, labels []string) (string, int, flow.Policy, error) {
		p := flow.DefaultPolicy("owner", "main")
		if slices.Contains(labels, "bug") {
			p.Base = "release/next"
		}
		return "default", 0, p, nil
	}
	for name, tc := range map[string]struct {
		labels []string
		base   string
	}{
		"labelled":   {labels: []string{"ready", "bug"}, base: "release/next"},
		"unlabelled": {labels: []string{"ready"}, base: "main"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{Route: route})
			if err := e.tracker.AcceptLabeled(e.ctx, ref(7), tc.labels); err != nil {
				t.Fatal(err)
			}
			e.react()
			if job := e.take(); job.Session.Base != tc.base {
				t.Errorf("base %q, want %q", job.Session.Base, tc.base)
			}
		})
	}
}

// Two items of one repository run on two flows, chosen by label; the worker
// delivers both with the same calls and does not know the flow.
func TestTwoFlowsOfOneRepositoryAreDeliveredByTheSameWorkerCalls(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{Route: func(_ string, labels []string) (string, int, flow.Policy, error) {
		name := "default"
		if slices.Contains(labels, "draft") {
			name = "draft"
		}
		return name, 0, flow.DefaultPolicy("owner", "main"), nil
	}})
	if err := e.tracker.AcceptLabeled(e.ctx, ref(7), []string{"ready"}); err != nil {
		t.Fatal(err)
	}
	if err := e.tracker.AcceptLabeled(e.ctx, ref(8), []string{"ready", "draft"}); err != nil {
		t.Fatal(err)
	}
	e.react()

	worker := e.env.worker("owner", "server", 1, repo)
	sessions := map[int][]string{}
	for range 3 {
		job := e.pull(worker, 1)
		if job == nil {
			t.Fatalf("no job after %v", sessions)
		}
		number, err := strconv.Atoi(job.Session.Item[strings.LastIndex(job.Session.Item, "#")+1:])
		if err != nil {
			t.Fatal(err)
		}
		sessions[number] = append(sessions[number], job.Session.Role)
		pull := number + 100
		result := fmt.Sprintf(`{"number":%d,"head_commit":"%s"}`, pull, headA)
		if job.Session.Role == flow.RoleReview {
			result = `{"verdict":"approve","commit":"` + headA + `","findings":[],` + evidence + `}`
		} else {
			if err := e.host.Push(e.ctx, ref(number), pull, headA, job.Session.Ref); err != nil {
				t.Fatal(err)
			}
			if err := e.host.Checks(e.ctx, repo, pull, events.ConclusionSuccess); err != nil {
				t.Fatal(err)
			}
		}
		var resp protocol.ResultResponse
		if status := e.call(protocol.PathResult, worker, protocol.ResultRequest{
			Header: header, Lease: leaseOf(job), Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(result), Summary: "done",
		}, &resp); status != http.StatusOK {
			t.Fatalf("result of #%d: %d %+v", number, status, resp)
		}
		e.react()
	}
	if job := e.pull(worker, 1); job != nil {
		t.Errorf("another job: %+v", job)
	}

	if want := map[int][]string{7: {"implement", "review"}, 8: {"implement"}}; !reflect.DeepEqual(sessions, want) {
		t.Errorf("sessions %v, want %v", sessions, want)
	}
	if item := e.itemState(7); item.FlowName != "default" || item.Step != flow.StepMerged {
		t.Errorf("item 7: %+v", item)
	}
	if item := e.itemState(8); item.FlowName != "draft" || item.FlowVersion != 2 || item.Step != flow.StepHandover || item.SessionsUsed != 1 {
		t.Errorf("item 8: %+v", item)
	}
	if got := e.host.Merges(); len(got) != 1 || got[0].Pull != 107 {
		t.Errorf("merges %+v, want only #107", got)
	}
	if got := e.tracker.Labels(ref(8)); !slices.Equal(got, []string{"agent:handover"}) {
		t.Errorf("labels of the draft item: %v", got)
	}
}

// An item keeps the policy of its acceptance; a later change of the file, here
// a new reactor with another route, affects only new items.
func TestAnItemKeepsThePolicyItWasAcceptedWith(t *testing.T) {
	t.Parallel()
	old := flow.DefaultPolicy("owner", "main")
	old.Roles = map[string]flow.RoleOverride{flow.RoleReview: {Tier: "careful", Model: "old-model"}}
	e := newReactEnv(t, ReactorOptions{Route: fixedRoute("default", old)})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	implement := e.take()

	changed := flow.DefaultPolicy("owner", "release/next")
	changed.Tier = "cheap"
	changed.Roles = map[string]flow.RoleOverride{
		flow.RoleImplement: {Model: "new-model"}, flow.RoleReview: {Model: "new-model"},
	}
	r, err := NewReactor(ReactorOptions{
		Store: e.store, Route: fixedRoute("default", changed), Tracker: e.tracker, CodeHost: e.host, Now: e.clock.Now,
	}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = r
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	review := e.take()
	if review.Session.Base != "main" || review.Session.Tier != "careful" || review.Session.Model != "old-model" {
		t.Errorf("review of the accepted item %+v, want the policy of its acceptance", review.Session)
	}
	e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)

	if err := e.tracker.Accept(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.react()
	if s := e.take().Session; s.Base != "release/next" || s.Tier != "cheap" || s.Model != "new-model" {
		t.Errorf("session of a new item %+v, want the new policy", s)
	}
	var stored flow.Policy
	if err := json.Unmarshal(e.itemState(7).Policy, &stored); err != nil || stored.Base != "main" {
		t.Errorf("stored policy %+v, %v", stored, err)
	}
	if owner := e.itemState(8).Owner; owner != "owner" {
		t.Errorf("owner %q", owner)
	}
}

// The events of an item that was never accepted create no row and advance
// nothing; once it is accepted it starts in new and handles them all.
func TestAnItemRowExistsOnlyOnceTheItemIsAccepted(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	for _, typ := range []string{events.PullOpened, events.ChecksCompleted, events.PullMerged} {
		if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
			Source: events.SourceGitHub, Key: typ, Type: typ, Item: new(ref(7)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	e.react()
	if n := e.count(`SELECT count(*) FROM items`); n != 0 {
		t.Errorf("%d items before the acceptance", n)
	}
	e.none()

	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	item := e.itemState(7)
	all := e.item(7)
	if last := all[len(all)-1].Position; item.Step != "implement" || item.ProcessedPosition != last {
		t.Errorf("step %s processed %d, last event %d", item.Step, item.ProcessedPosition, last)
	}
	if s := e.take().Session; s.Role != "implement" {
		t.Errorf("session %+v", s)
	}
}

// The policy is stored at the acceptance, not at an earlier event of the item.
func TestThePolicyIsResolvedAtTheAcceptance(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: "test", Key: "early", Type: "pull_request.head_changed", Item: new(ref(7)),
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.reactor.route = fixedRoute("default", flow.DefaultPolicy("owner", "release/next"))
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	if s := e.take().Session; s.Base != "release/next" {
		t.Errorf("session %+v, want the policy of the acceptance", s)
	}
}

// The issues of GitHub and the fake are trackers of the reaction loop.
var (
	_ Tracker = (*github.Issues)(nil)
	_ Tracker = (*fake.Tracker)(nil)
)
