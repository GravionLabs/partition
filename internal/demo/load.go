package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// lease is how long the leases of the demo hold: nobody sends a heartbeat, and
// a running session is to stay one.
const lease = 10 * 365 * 24 * time.Hour

// spread is the time before the start over which what was finished today lies,
// when the day is that long.
const spread = 4 * time.Hour

// How long the finished sessions of each role took.
const (
	waitedTook    = 6 * time.Minute
	implementTook = 18 * time.Minute
	reviewTook    = 7 * time.Minute
	fixTook       = 9 * time.Minute
	failedTook    = 11 * time.Minute
)

// The tag no invented worker has, so that one job waits for it.
const missingTag = "gpu"

type loader struct {
	pool    *pgxpool.Pool
	store   *store.Store
	reactor *dispatcher.Reactor
	tracker *fake.Tracker
	host    *fake.CodeHost
	opts    Options
	// clock is the time of the store, set for each step.
	clock time.Time
	pulls int
}

// worker is one invented worker.
type worker struct {
	id      int64
	name    string
	tags    []string
	slots   int
	version string
	// kept and keptBytes are its kept worktrees and their size.
	kept      int
	keptBytes int64
}

func newLoader(pool *pgxpool.Pool, settings *config.File, opts Options) (*loader, error) {
	d := &loader{pool: pool, opts: opts, clock: opts.Now, pulls: 200}
	now := func() time.Time { return d.clock }
	var err error
	if d.store, err = store.New(pool, store.Options{Now: now, LeaseDuration: lease}); err != nil {
		return nil, err
	}
	d.tracker, d.host = fake.NewTracker(d.store), fake.NewCodeHost(d.store)
	d.reactor, err = dispatcher.NewReactor(dispatcher.ReactorOptions{
		Store: d.store, Route: settings.Route, TaskPolicy: settings.TaskPolicy, Tracker: d.tracker, CodeHost: d.host, Now: now,
	}, dispatcher.RoutineOptions{})
	return d, err
}

// ago sets the clock to a time before the start of the demo.
func (d *loader) ago(before time.Duration) { d.clock = d.opts.Now.Add(-before) }

func (d *loader) pass(t time.Duration) { d.clock = d.clock.Add(t) }

// today scales a time before the start into the day of the person.
func (d *loader) today(before time.Duration) time.Duration {
	day := max(d.opts.SinceMidnight, 0)
	if day >= spread {
		return before
	}
	return time.Duration(float64(before) * float64(day) / float64(spread))
}

func (d *loader) react(ctx context.Context) error { return d.reactor.ProcessAll(ctx) }

func (d *loader) load(ctx context.Context) error {
	if err := d.store.CreateUser(ctx, User); err != nil {
		return err
	}
	for _, repo := range []string{Shop, Mobile} {
		if err := d.store.GrantRepo(ctx, User, repo); err != nil {
			return err
		}
	}
	if err := Repositories(ctx, d.store); err != nil {
		return err
	}
	if err := Targets(ctx, d.store); err != nil {
		return err
	}
	if d.opts.Account != "" {
		if err := d.store.LinkAccount(ctx, User, d.opts.Account); err != nil {
			return err
		}
	}
	cometVersion := olderVersion
	if d.opts.SameVersions {
		cometVersion = Version
	}
	atlas, comet := worker{name: "atlas", tags: []string{"linux"}, slots: 3, version: Version, kept: 2, keptBytes: 1_400_000_000},
		worker{name: "comet", tags: []string{"macos"}, slots: 1, version: cometVersion}
	for _, w := range []*worker{&atlas, &comet} {
		if err := d.register(ctx, w); err != nil {
			return err
		}
	}
	// What is finished, then what runs, then what waits: a claim takes the
	// oldest job there is.
	for _, step := range []func() error{
		func() error { return d.merged(ctx, atlas, comet) },
		func() error { return d.handedOver(ctx, atlas, comet) },
		func() error { return d.mergedByPerson(ctx, atlas) },
		func() error { return d.refineRun(ctx, atlas) },
		func() error { return d.tasks(ctx, atlas) },
		func() error { return d.running(ctx, atlas, comet) },
		func() error { return d.waiting(ctx) },
		func() error { return d.blockedIssues(ctx) },
		func() error { return d.intake(ctx) },
		func() error { return d.releases(ctx) },
		func() error { return d.idleYesterday(ctx) },
		func() error { return d.redBase(ctx) },
		func() error { return d.updates(ctx, comet) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	if err := d.keep(ctx, atlas, store.ItemRef{Repo: Shop, Number: 101}, store.ItemRef{Repo: Shop, Number: 110}); err != nil {
		return err
	}
	d.ago(0)
	if err := d.store.TouchWorkers(ctx); err != nil {
		return err
	}
	// The mark comes last: a load that stops in between is not taken for a demo.
	return d.note(ctx, eventLoaded, keyLoaded, struct{}{})
}

// register makes a worker. Its token is thrown away, so nothing can ever sign
// in as it and take a job.
func (d *loader) register(ctx context.Context, w *worker) error {
	token, err := d.store.CreateToken(ctx, User, w.name)
	if err != nil {
		return err
	}
	identity, err := d.store.Authenticate(ctx, token)
	if err != nil {
		return err
	}
	w.id = identity.WorkerID
	return d.store.RegisterWorker(ctx, w.id, w.registration())
}

func (w *worker) registration() store.Registration {
	harness := protocol.Harness{Harness: "claude", Accounts: []string{"team"}}
	// One machine names its tiers and efforts, so that a page shows them.
	if w.name == "atlas" {
		harness.Tiers = []string{"fast", "standard", "strong"}
		harness.Efforts = []string{"low", "medium", "high", "xhigh", "max"}
	}
	follows := true
	return store.Registration{
		Version: w.version, FollowsVersion: &follows,
		Tags: w.tags, Harnesses: []protocol.Harness{harness}, Slots: w.slots,
		KeptWorktrees: &w.kept, KeptBytes: &w.keptBytes,
	}
}

// keep registers the worker again with a kept worktree of the first session it
// had of each item.
func (d *loader) keep(ctx context.Context, w worker, items ...store.ItemRef) error {
	reg := w.registration()
	for _, item := range items {
		var kept store.KeptLease
		if err := d.pool.QueryRow(ctx, `SELECT job_id, id FROM leases
			WHERE worker_id = $1 AND item_repo = $2 AND item_number = $3 AND item_kind = 'issue' ORDER BY id LIMIT 1`,
			w.id, item.Repo, item.Number).Scan(&kept.JobID, &kept.LeaseID); err != nil {
			return fmt.Errorf("demo: a lease of %s: %w", item, err)
		}
		reg.Kept = append(reg.Kept, kept)
	}
	return d.store.RegisterWorker(ctx, w.id, reg)
}

// accept accepts an invented issue and lets the flow start its first session.
func (d *loader) accept(ctx context.Context, item store.ItemRef, title string, tags ...string) error {
	if err := d.tracker.AcceptTitled(ctx, item, title, tags...); err != nil {
		return err
	}
	return d.react(ctx)
}

// claim takes the next job for the worker; it must be that of the item.
func (d *loader) claim(ctx context.Context, w worker, item store.ItemRef) (*store.ClaimedJob, error) {
	job, err := d.store.ClaimJob(ctx, w.id, store.Capabilities{FreeSlots: 1})
	if err != nil {
		return nil, err
	}
	if job == nil || job.Item != item {
		return nil, fmt.Errorf("demo: %s got no job of %s", w.name, item)
	}
	// Why it waited, as a dispatcher that judged the queue since before the job
	// would have recorded it.
	reasons := []string{protocol.WaitNoFreeSlot, protocol.WaitNoFreeSlot, protocol.WaitAccountsAtLimit, protocol.WaitQueued}
	if err := d.store.AppendWait(ctx, store.JobWaiting{
		Job: job.JobID, Repo: item.Repo, Number: item.Number, Kind: item.Kind,
		Reason: reasons[item.Number%len(reasons)], At: d.clock.Add(-24 * time.Hour),
	}); err != nil {
		return nil, err
	}
	return job, nil
}

// progress reports the steps of a running session, as a worker does.
func (d *loader) progress(ctx context.Context, w worker, job *store.ClaimedJob, tools ...string) error {
	for i, tool := range tools {
		d.pass(time.Minute)
		event, err := json.Marshal(map[string]any{
			"v": 1, "seq": i + 1, "ts": d.clock.UTC().Format(time.RFC3339), "run": fmt.Sprintf("demo-%d", job.LeaseRef.LeaseID),
			"type": "step.started", "tone": "info", "step": map[string]any{"name": tool, "n": i + 1},
		})
		if err != nil {
			return err
		}
		if _, err := d.store.AppendSessionEvents(ctx, w.id, job.LeaseRef,
			[]store.SessionEvent{{ID: fmt.Sprint(i + 1), Event: event}}); err != nil {
			return err
		}
	}
	return nil
}

// finish runs the job of the item on the worker for that long and ends it.
func (d *loader) finish(ctx context.Context, w worker, item store.ItemRef, took time.Duration,
	outcome protocol.Outcome, result any, summary string, cost float64) error {
	job, err := d.claim(ctx, w, item)
	if err != nil {
		return err
	}
	if err := d.progress(ctx, w, job, "Read", "Edit", "Bash"); err != nil {
		return err
	}
	d.pass(max(took-3*time.Minute, time.Minute))
	var data json.RawMessage
	if result != nil {
		if data, err = json.Marshal(result); err != nil {
			return err
		}
	}
	ms := took.Milliseconds()
	return d.store.Complete(ctx, w.id, job.LeaseRef, store.Completion{
		Outcome: outcome, Result: data, Summary: summary,
		Usage: &protocol.Usage{DurationMS: &ms, CostUSD: &cost},
	})
}

// head is the invented commit of a pull request after so many pushes.
func head(pull, push int) string { return fmt.Sprintf("%040x", pull*1000+push) }

func branch(item store.ItemRef) string { return fmt.Sprintf("agent/%d-delivery", item.Number) }

// implement ends the implement session with a new pull request.
func (d *loader) implement(ctx context.Context, w worker, item store.ItemRef, summary string) (pull int, err error) {
	d.pulls++
	pull = d.pulls
	if err := d.host.Push(ctx, item, pull, head(pull, 1), branch(item)); err != nil {
		return 0, err
	}
	err = d.finish(ctx, w, item, implementTook, protocol.OutcomeSucceeded,
		protocol.PullRequestResult{Number: pull, HeadCommit: head(pull, 1)}, summary, 1.42)
	if err != nil {
		return 0, err
	}
	return pull, d.react(ctx)
}

// review ends a review of the push: with findings it asks for changes, without
// it approves.
func (d *loader) review(ctx context.Context, w worker, item store.ItemRef, pull, push int, findings ...protocol.Finding) error {
	result := map[string]any{"verdict": "approve", "commit": head(pull, push), "findings": []any{},
		"evidence": []any{map[string]any{"criterion": "1", "met": true, "test": "TestAcceptance"}}}
	summary := "Approved: every acceptance criterion is met."
	if len(findings) > 0 {
		result = map[string]any{"verdict": "changes", "commit": head(pull, push), "findings": findings}
		summary = "Changes requested."
	}
	result["notes"] = protocol.Notes{{Text: "The helper could have a shorter name.", Path: "README.md"}}
	if err := d.finish(ctx, w, item, reviewTook, protocol.OutcomeSucceeded, result, summary, 0.64); err != nil {
		return err
	}
	return d.react(ctx)
}

func (d *loader) fix(ctx context.Context, w worker, item store.ItemRef, pull, push int) error {
	if err := d.host.Push(ctx, item, pull, head(pull, push), branch(item)); err != nil {
		return err
	}
	err := d.finish(ctx, w, item, fixTook, protocol.OutcomeSucceeded,
		map[string]any{"branch": branch(item), "head_commit": head(pull, push)}, "Addressed the findings.", 0.81)
	if err != nil {
		return err
	}
	return d.react(ctx)
}

func (d *loader) merged(ctx context.Context, atlas, comet worker) error {
	for _, m := range []struct {
		item    store.ItemRef
		title   string
		w       worker
		before  time.Duration
		finding protocol.Finding
	}{
		{store.ItemRef{Repo: Shop, Number: 101}, "Show the delivery date in the cart", atlas, 3*time.Hour + 30*time.Minute, protocol.Finding{}},
		{store.ItemRef{Repo: Mobile, Number: 41}, "Remember the chosen language", comet, 2 * time.Hour,
			protocol.Finding{Kind: protocol.KindTestMissing,
				Text: "The language is lost after an update of the app; add a test for that."}},
		{store.ItemRef{Repo: Shop, Number: 102}, "Round prices to the minor unit of the currency", atlas, 55 * time.Minute, protocol.Finding{}},
		{store.ItemRef{Repo: Shop, Number: 104}, "Link the invoice from the order page", atlas, 12 * time.Minute, protocol.Finding{}},
	} {
		// The sessions before the merge: implement and review, and with a finding
		// a fix and a second review.
		took := waitedTook + implementTook + reviewTook
		if m.finding.Text != "" {
			took += fixTook + reviewTook
		}
		d.ago(d.today(m.before) + took)
		if err := d.accept(ctx, m.item, m.title); err != nil {
			return err
		}
		// No worker takes it at once: the dashboard says why.
		d.pass(waitedTook)
		pull, err := d.implement(ctx, m.w, m.item, "Implemented with tests.")
		if err != nil {
			return err
		}
		push := 1
		if m.finding.Text != "" {
			if err := d.review(ctx, m.w, m.item, pull, push, m.finding); err != nil {
				return err
			}
			push++
			if err := d.fix(ctx, m.w, m.item, pull, push); err != nil {
				return err
			}
		}
		if err := d.host.Checks(ctx, m.item.Repo, pull, events.ConclusionSuccess); err != nil {
			return err
		}
		if err := d.react(ctx); err != nil {
			return err
		}
		if err := d.review(ctx, m.w, m.item, pull, push); err != nil {
			return err
		}
		// The review was the last session; the merge follows it at once.
		if err := d.reached(ctx, m.item, flow.StepMerged); err != nil {
			return err
		}
	}
	return nil
}

// reached says that the flow did what the demo expects of it.
func (d *loader) reached(ctx context.Context, item store.ItemRef, step string) error {
	state, err := d.store.GetItem(ctx, item)
	if err != nil {
		return fmt.Errorf("demo: %s: %w", item, err)
	}
	if state.Step != step {
		return fmt.Errorf("demo: %s is in step %s, not %s", item, state.Step, step)
	}
	return nil
}

func (d *loader) handedOver(ctx context.Context, atlas, comet worker) error {
	// Two failed sessions, and a repair session that leaves it to a person.
	failing := store.ItemRef{Repo: Shop, Number: 110}
	d.ago(d.today(90*time.Minute) + 3*failedTook)
	if err := d.accept(ctx, failing, "Send order mails from a queue"); err != nil {
		return err
	}
	for range 2 {
		if err := d.finish(ctx, atlas, failing, failedTook, protocol.OutcomeFailed, nil,
			"The mail server of the tests cannot be reached.", 0.52); err != nil {
			return err
		}
		if err := d.react(ctx); err != nil {
			return err
		}
	}
	if err := d.finish(ctx, atlas, failing, failedTook, protocol.OutcomeSucceeded, map[string]any{
		"verdict": "changes", "commit": strings.Repeat("0", 40),
		"findings": []protocol.Finding{{Text: "The mail server of the tests has to be started again."}},
	}, "The mail server of the tests is down.", 0.38); err != nil {
		return err
	}
	if err := d.react(ctx); err != nil {
		return err
	}
	if err := d.reached(ctx, failing, flow.StepHandover); err != nil {
		return err
	}

	// A merge only a person may do.
	_, err := d.workflowChange(ctx, comet, store.ItemRef{Repo: Mobile, Number: 44},
		40*time.Minute, "Build the app with the new pipeline", "Moved the build to the new pipeline.")
	return err
}

// workflowChange delivers an item whose pull request changes a workflow file, so
// it is handed over for a person to merge, its review that long before the
// start.
func (d *loader) workflowChange(ctx context.Context, w worker, item store.ItemRef, before time.Duration,
	title, summary string) (pull int, err error) {
	d.ago(d.today(before) + implementTook + reviewTook)
	if err := d.accept(ctx, item, title); err != nil {
		return 0, err
	}
	if pull, err = d.implement(ctx, w, item, summary); err != nil {
		return 0, err
	}
	if err := d.host.NeedPerson(item.Repo, pull, "the pull request changes a workflow file"); err != nil {
		return 0, err
	}
	if err := d.host.Checks(ctx, item.Repo, pull, events.ConclusionSuccess); err != nil {
		return 0, err
	}
	if err := d.react(ctx); err != nil {
		return 0, err
	}
	if err := d.review(ctx, w, item, pull, 1); err != nil {
		return 0, err
	}
	return pull, d.reached(ctx, item, flow.StepHandover)
}

// mergedByPerson leaves an item that was handed over for a workflow file and
// that a person then merged. It gets the events a real one gets from GitHub:
// the merge of the pull request and, as the merge closes the issue, the
// withdrawn acceptance and the closed issue.
func (d *loader) mergedByPerson(ctx context.Context, w worker) error {
	item := store.ItemRef{Repo: Shop, Number: 103}
	pull, err := d.workflowChange(ctx, w, item, 70*time.Minute,
		"Cache the dependencies of the build", "Added the cache to the build.")
	if err != nil {
		return err
	}
	d.pass(d.today(20 * time.Minute))
	// The fake code host merges for a person as for the dispatcher.
	if _, err := d.host.Merge(ctx, item.Repo, pull, head(pull, 1), "squash"); err != nil {
		return err
	}
	// A closed issue loses its acceptance; GitHub says that before the close.
	if err := d.tracker.Withdraw(ctx, item); err != nil {
		return err
	}
	closed, err := json.Marshal(events.Closed{Number: item.Number, Reason: "completed", ClosedAt: d.clock.UTC()})
	if err != nil {
		return err
	}
	if _, _, err := d.store.AppendEvent(ctx, store.NewEvent{Source: events.SourceGitHub, Type: events.ItemClosed,
		Key: events.IssueClosedKey(item.Repo, item.Number, d.clock), Item: &item, Payload: closed}); err != nil {
		return err
	}
	if err := d.react(ctx); err != nil {
		return err
	}
	return d.reached(ctx, item, flow.StepMerged)
}

// running leaves three sessions that fill every slot: one of each role.
func (d *loader) running(ctx context.Context, atlas, comet worker) error {
	start := func(w worker, item store.ItemRef, tools ...string) error {
		job, err := d.claim(ctx, w, item)
		if err != nil {
			return err
		}
		return d.progress(ctx, w, job, tools...)
	}

	implement := store.ItemRef{Repo: Shop, Number: 111}
	d.ago(9 * time.Minute)
	if err := d.accept(ctx, implement, "Let a customer save a second address"); err != nil {
		return err
	}
	if err := start(atlas, implement, "Read", "Grep", "Edit", "Bash"); err != nil {
		return err
	}

	review := store.ItemRef{Repo: Shop, Number: 112}
	d.ago(31 * time.Minute)
	if err := d.accept(ctx, review, "Sort search results by popularity"); err != nil {
		return err
	}
	if _, err := d.implement(ctx, atlas, review, "Implemented with tests."); err != nil {
		return err
	}
	d.ago(6 * time.Minute)
	if err := start(atlas, review, "Read", "Bash"); err != nil {
		return err
	}

	fix := store.ItemRef{Repo: Mobile, Number: 45}
	d.ago(52 * time.Minute)
	if err := d.accept(ctx, fix, "Show the offline state on every screen"); err != nil {
		return err
	}
	pull, err := d.implement(ctx, comet, fix, "Implemented with tests.")
	if err != nil {
		return err
	}
	if err := d.review(ctx, comet, fix, pull, 1,
		protocol.Finding{Kind: protocol.KindCriterionMissed, Text: "The settings screen still shows no offline state."}); err != nil {
		return err
	}
	d.ago(4 * time.Minute)
	return start(comet, fix, "Read", "Edit")
}

// tasks leaves a finished task that wrote an issue, a failed one and one that
// runs.
func (d *loader) tasks(ctx context.Context, w worker) error {
	start := func(kind, repo string) (store.ItemRef, error) {
		task, _, err := dispatcher.StartTask(ctx, d.store, flow.Builtin(), dispatcher.TaskRequest{
			Kind: kind, Repo: repo, Now: func() time.Time { return d.clock },
		})
		if err != nil {
			return task, err
		}
		return task, d.react(ctx)
	}
	end := func(task store.ItemRef, took time.Duration, outcome protocol.Outcome, result any, summary string) error {
		if err := d.finish(ctx, w, task, took, outcome, result, summary, 0.42); err != nil {
			return err
		}
		return d.react(ctx)
	}

	d.ago(d.today(3 * time.Hour))
	finished, err := start(flow.KindObserve, Shop)
	if err != nil {
		return err
	}
	if err := end(finished, d.today(12*time.Minute), protocol.OutcomeSucceeded,
		protocol.ReportResult{Entries: []protocol.ReportEntry{}}, "One thing cost more than it should."); err != nil {
		return err
	}
	// As the dispatcher records the issue of an entry of the report.
	entry := finished.Name() + "/1/1"
	payload, err := json.Marshal(map[string]any{"repo": Shop, "issue": 116, "entry": entry})
	if err != nil {
		return err
	}
	if _, _, err := d.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "proposal/" + Shop + "/" + entry, Type: events.ProposalWritten, Payload: payload,
	}); err != nil {
		return err
	}

	d.ago(d.today(2 * time.Hour))
	failed, err := start(flow.KindLearn, Mobile)
	if err != nil {
		return err
	}
	if err := end(failed, d.today(6*time.Minute), protocol.OutcomeFailed, nil, "The session reached its limit of turns."); err != nil {
		return err
	}

	d.ago(14 * time.Minute)
	running, err := start(flow.KindProjectReview, Mobile)
	if err != nil {
		return err
	}
	job, err := d.claim(ctx, w, running)
	if err != nil {
		return err
	}
	return d.progress(ctx, w, job, "Read", "Grep")
}

// waiting leaves three jobs no worker has taken. The store's queue has a clock
// of its own, so they wait since the start of the demo.
func (d *loader) waiting(ctx context.Context) error {
	for _, w := range []struct {
		item  store.ItemRef
		title string
		tags  []string
	}{
		{store.ItemRef{Repo: Shop, Number: 113}, "Export orders as CSV", nil},
		{store.ItemRef{Repo: Shop, Number: 114}, "Suggest products from their pictures", []string{missingTag}},
		{store.ItemRef{Repo: Mobile, Number: 46}, "Ask for a rating after the third order", nil},
	} {
		d.ago(2 * time.Minute)
		if err := d.accept(ctx, w.item, w.title, w.tags...); err != nil {
			return err
		}
	}
	return nil
}

func (d *loader) blockedIssues(ctx context.Context) error {
	d.ago(0)
	for _, b := range []blocked{
		{Shop, 115, "Share a saved address between accounts", []string{Shop + "#111"}},
		{Mobile, 47, "Queue changes made while offline", []string{Mobile + "#45", Shop + "#113"}},
		// A chain: it waits for #115, which is blocked itself.
		{Shop, 120, "Show who shares an address", []string{Shop + "#115"}},
	} {
		if err := d.note(ctx, eventBlocked, fmt.Sprintf("blocked/%s#%d", b.Repo, b.Number), b); err != nil {
			return err
		}
	}
	return nil
}

// intake leaves what waits before it can be an item: the proposal of the
// finished task, an issue without a ready mark and the blocked issues.
func (d *loader) intake(ctx context.Context) error {
	d.ago(0)
	for _, i := range []struct {
		repo   string
		number int
		title  string
		code   string
		age    time.Duration
	}{
		{Shop, 115, "Share a saved address between accounts", store.IntakeBlocked, 5 * 24 * time.Hour},
		{Shop, 116, "Cache the product list between builds", store.IntakeProposal, 3 * time.Hour},
		{Shop, 117, "Let a customer change the delivery date", store.IntakeNoMark, 26 * time.Hour},
		{Mobile, 47, "Queue changes made while offline", store.IntakeBlocked, 2 * 24 * time.Hour},
		{Shop, 120, "Show who shares an address", store.IntakeBlocked, 4 * 24 * time.Hour},
	} {
		if err := d.note(ctx, eventIntake, fmt.Sprintf("intake/%s#%d", i.repo, i.number), intake{
			Repo: i.repo, Number: i.number, Title: i.title, Code: i.code, Created: d.clock.Add(-i.age).UTC(),
		}); err != nil {
			return err
		}
	}
	return d.openIssues(ctx)
}

// openIssues leaves the open issues a person can hand over: those of the intake
// with a text, and some that partition does not have yet.
func (d *loader) openIssues(ctx context.Context) error {
	for _, i := range []struct {
		repo   string
		number int
		title  string
		labels []string
		age    time.Duration
	}{
		{Shop, 116, "Cache the product list between builds", []string{"partition:proposal"}, 3 * time.Hour},
		{Shop, 117, "Let a customer change the delivery date", []string{"ready"}, 26 * time.Hour},
		{Shop, 118, "Show how many items are left in stock", []string{"enhancement"}, 6 * time.Hour},
		{Shop, 119, "The basket forgets the discount code", []string{"bug"}, 3 * 24 * time.Hour},
		{Mobile, 48, "Open the order from the notification", []string{"enhancement"}, 9 * 24 * time.Hour},
		{Shop, refinedNumber, refinedTitle, []string{"pbi"}, 2 * 24 * time.Hour},
	} {
		body := "## Desired behavior\n\n" + i.title + ".\n\n## Acceptance criteria\n\n1. It works as the title says (test)."
		if i.number == refinedNumber {
			body = refinedBody
		}
		if err := d.note(ctx, eventOpen, fmt.Sprintf("open/%s#%d", i.repo, i.number), openIssue{
			Repo: i.repo, Number: i.number, Title: i.title, Body: body, Labels: i.labels,
			Created: d.clock.Add(-i.age).UTC(),
		}); err != nil {
			return err
		}
	}
	return d.refinedIssue(ctx)
}

// The open issue of the demo that a refinement has written.
const (
	refinedNumber = 121
	refinedTitle  = "Send the receipt of an order by mail"
	refinedBody   = "## Desired behavior\n\nA customer gets the receipt by mail once the order is paid.\n\n" +
		"## Acceptance criteria\n\n1. The mail holds the items and the total (test)."
)

// refinedIssue records the direct write of the refined issue, as the
// dispatcher does.
func (d *loader) refinedIssue(ctx context.Context) error {
	before := map[string]string{"title": "Receipts by mail", "body": "Customers want a receipt."}
	after := map[string]string{"title": refinedTitle, "body": refinedBody}
	now := d.clock
	defer func() { d.clock = now }()
	d.ago(5 * time.Hour)
	record := map[string]any{"repo": Shop, "run": 1, "issue": refinedNumber, "version": 1}
	plan := maps.Clone(record)
	plan["before"], plan["after"] = before, after
	plan["after_sha256"] = protocol.TextSHA256(refinedTitle, refinedBody)
	for _, e := range []struct {
		typ     string
		payload map[string]any
	}{{dispatcher.EventRefineWritePlanned, plan}, {dispatcher.EventRefineWritten, record}} {
		data, err := json.Marshal(e.payload)
		if err != nil {
			return err
		}
		if _, _, err := d.store.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Type: e.typ, Key: "demo/" + e.typ, Payload: data,
		}); err != nil {
			return err
		}
	}
	return nil
}

// idleYesterday leaves an idle time of an hour that ended two hours before the
// day of the person began, so that the course of yesterday shows one. Nothing
// of the demo runs then.
func (d *loader) idleYesterday(ctx context.Context) error {
	midnight := max(d.opts.SinceMidnight, 0)
	d.ago(midnight + 3*time.Hour)
	since := d.clock
	// The dispatcher records an idle time a quarter of an hour after it began.
	d.pass(15 * time.Minute)
	if err := d.store.StartIdle(ctx, store.Idle{Since: since, Repo: Shop, Number: 110}); err != nil {
		return err
	}
	d.ago(midnight + 2*time.Hour)
	return d.store.EndIdle(ctx, since)
}

// redBase makes the base of one repository red, so that the demo shows it. It
// comes last: no merge of the demo waits for it.
func (d *loader) redBase(ctx context.Context) error {
	if d.opts.NoRedBase {
		return nil
	}
	d.ago(7 * time.Minute)
	commit := strings.Repeat("9c4e1f7a", 5)
	data, err := json.Marshal(events.RedBase{Repo: Mobile, Branch: "main", Commit: commit, GreenUnknown: true,
		Failed: []events.FailedCheck{{Name: "build", URL: "https://github.com/" + Mobile + "/actions"}},
		Merges: []events.BaseMerge{{Commit: commit}}})
	if err != nil {
		return err
	}
	_, _, err = d.store.AppendEvent(ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.BaseKey(Mobile, events.BaseRed, commit, 0), Type: events.BaseRed, Payload: data,
	})
	return err
}

// note appends an event only the demo writes; it is of no item.
func (d *loader) note(ctx context.Context, typ, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, duplicate, err := d.store.AppendEvent(ctx, store.NewEvent{Source: source, Key: key, Type: typ, Payload: data})
	if err == nil && duplicate {
		err = errors.New("demo: " + key + " was loaded before")
	}
	return err
}
