package store

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestAnItemReferenceIsWrittenAndReadBack(t *testing.T) {
	for _, tc := range []struct {
		ref  ItemRef
		text string
	}{
		{ItemRef{Repo: repo, Number: 7}, repo + "#7"},
		{ItemRef{Repo: repo, Number: 7, Kind: KindTask}, repo + "#task-7"},
	} {
		if got := tc.ref.String(); got != tc.text {
			t.Errorf("String() = %q, want %q", got, tc.text)
		}
		got, err := ParseItemRef(tc.text)
		if err != nil || got != tc.ref {
			t.Errorf("ParseItemRef(%q) = %+v, %v; want %+v", tc.text, got, err, tc.ref)
		}
	}
	if (ItemRef{}).Kind != KindIssue {
		t.Error("the zero value of the kind is not issue")
	}
	for _, text := range []string{repo + "#task-", repo + "#task-0", repo + "#issue-7", repo + "#tasks-7", "task-7"} {
		if ref, err := ParseItemRef(text); err == nil {
			t.Errorf("ParseItemRef(%q) = %+v, want an error", text, ref)
		}
	}
}

// pair is an issue and a task with the same number in one repository.
func pair() (issue, task ItemRef) {
	return ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 7, Kind: KindTask}
}

func (e *env) enqueueRef(ref ItemRef) int64 {
	e.t.Helper()
	var id int64
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		var err error
		id, err = e.store.EnqueueJob(ctx, tx, JobSpec{User: "owner", Item: ref, Session: protocol.Session{
			Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
			Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest,
		}})
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) put(item Item) {
	e.t.Helper()
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		return e.store.PutItem(ctx, tx, item)
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) event(key string, ref ItemRef) {
	e.t.Helper()
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceDispatcher, Key: key, Type: "test.event", Item: &ref}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) eventRefs(ref ItemRef) []string {
	e.t.Helper()
	events, err := e.store.EventsAfter(e.ctx, ref, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	var keys []string
	for _, ev := range events {
		if *ev.Item != ref {
			e.t.Errorf("event of %s in those of %s", ev.Item, ref)
		}
		keys = append(keys, ev.Key)
	}
	return keys
}

func TestAnIssueAndATaskOfOneNumberKeepTheirStateAndEventsApart(t *testing.T) {
	e := newEnv(t)
	issue, task := pair()
	e.put(Item{Ref: issue, FlowName: "default", FlowVersion: 1, Step: "new"})
	e.put(Item{Ref: task, FlowName: "answer", FlowVersion: 1, Step: "running"})
	e.put(Item{Ref: issue, FlowName: "default", FlowVersion: 1, Step: "review"})
	e.event("for-issue", issue)
	e.event("for-task", task)

	for ref, step := range map[ItemRef]string{issue: "review", task: "running"} {
		item, err := e.store.GetItem(e.ctx, ref)
		if err != nil || item.Step != step || item.Ref != ref {
			t.Errorf("GetItem(%s) = %+v, %v; want step %s", ref, item, err, step)
		}
	}
	if keys := e.eventRefs(issue); !slices.Equal(keys, []string{"for-issue"}) {
		t.Errorf("events of the issue: %v", keys)
	}
	if keys := e.eventRefs(task); !slices.Equal(keys, []string{"for-task"}) {
		t.Errorf("events of the task: %v", keys)
	}

	behind, err := e.store.ItemsBehind(e.ctx)
	if err != nil || !slices.Equal(behind, []ItemRef{issue, task}) {
		t.Errorf("behind %v, %v", behind, err)
	}
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		next, err := e.store.NextEventTx(ctx, tx, task, 0)
		if err != nil || next == nil || next.Key != "for-task" {
			t.Errorf("next of the task %+v, %v", next, err)
			return err
		}
		if after, err := e.store.EventsAfterTx(ctx, tx, issue, 0); err != nil || len(after) != 1 {
			t.Errorf("events of the issue in a transaction: %v, %v", after, err)
		}
		if item, err := e.store.GetItemTx(ctx, tx, task); err != nil || item.Step != "running" {
			t.Errorf("GetItemTx of the task = %+v, %v", item, err)
		}
		return e.store.MarkProcessed(ctx, tx, task, next.Position)
	})
	if err != nil {
		t.Fatal(err)
	}
	if behind, err = e.store.ItemsBehind(e.ctx); err != nil || !slices.Equal(behind, []ItemRef{issue}) {
		t.Errorf("behind after the task was processed: %v, %v", behind, err)
	}
	if item, err := e.store.GetItem(e.ctx, issue); err != nil || item.ProcessedPosition != 0 {
		t.Errorf("the issue was advanced: %+v, %v", item, err)
	}
}

func TestTheLockOfAnIssueDoesNotHoldItsTaskOfTheSameNumber(t *testing.T) {
	e := newEnv(t)
	issue, task := pair()
	ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()
	err := e.store.HoldItem(ctx, issue, func(ctx context.Context, _ Held) error {
		if err := e.store.InTx(ctx, func(ctx context.Context, tx Tx) error {
			return e.store.LockItem(ctx, tx, task)
		}); err != nil {
			return err
		}
		return e.store.HoldItem(ctx, task, func(context.Context, Held) error { return nil })
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAnIssueAndATaskOfOneNumberBothHoldALease(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	issue, task := pair()
	issueJob, taskJob := e.enqueueRef(issue), e.enqueueRef(task)

	first, second := e.claim(w, free(4)), e.claim(w, free(3))
	if first == nil || second == nil {
		t.Fatalf("claimed %v and %v, want both", first, second)
	}
	if first.Item != issue || first.Session.Item != "7" || first.JobID != issueJob {
		t.Errorf("first claim %+v", first)
	}
	if second.Item != task || second.Session.Item != "task-7" || second.JobID != taskJob {
		t.Errorf("second claim %+v", second)
	}
	info, err := e.store.Lease(e.ctx, w.WorkerID, second.LeaseRef.LeaseID)
	if err != nil || info.Item != task {
		t.Errorf("Lease = %+v, %v", info, err)
	}
	if _, err := e.store.AppendSessionEvents(e.ctx, w.WorkerID, second.LeaseRef, []SessionEvent{
		{ID: "1", Event: json.RawMessage(`{"type":"run.started"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Complete(e.ctx, w.WorkerID, second.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Complete(e.ctx, w.WorkerID, second.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("second result: %v", err)
	}
	// The lease of the issue still holds, and is the one that expires.
	e.clock.Advance(time.Hour)
	if jobs, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil || !slices.Equal(jobs, []int64{issueJob}) {
		t.Fatalf("expired %v, %v", jobs, err)
	}
	expired, err := e.store.ExpiredLease(e.ctx, issueJob)
	if err != nil || expired.Item != issue {
		t.Errorf("ExpiredLease = %+v, %v", expired, err)
	}
	if n := len(e.eventRefs(issue)); n != 2 { // leased, lost
		t.Errorf("%d events of the issue, want 2", n)
	}
	if n := len(e.eventRefs(task)); n != 4 { // leased, session, result, refused
		t.Errorf("%d events of the task, want 4", n)
	}
}

func TestOpenJobsAreThoseOfTheKind(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	issue, task := pair()
	open := func(ref ItemRef) (is bool) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			var err error
			is, err = e.store.HasOpenJobTx(ctx, tx, ref)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return is
	}
	drop := func(ref ItemRef) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			return e.store.DropJobTx(ctx, tx, ref)
		}); err != nil {
			t.Fatal(err)
		}
	}
	taskJob := e.enqueueRef(task)
	if open(issue) || !open(task) {
		t.Errorf("open: issue %v, task %v", open(issue), open(task))
	}
	issueJob := e.enqueueRef(issue)
	drop(task)
	if open(task) || !open(issue) || e.jobState(taskJob) != "cancelled" || e.jobState(issueJob) != "available" {
		t.Errorf("after the drop of the task: %s, %s", e.jobState(taskJob), e.jobState(issueJob))
	}
	if len(e.eventRefs(issue)) != 0 || len(e.eventRefs(task)) != 1 {
		t.Error("job.dropped is not the event of the task alone")
	}
}

func TestAJobWithoutAKindIsAJobOfAnIssue(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	issue, task := pair()
	id := e.enqueueRef(issue)
	if n := e.count(`SELECT count(*) FROM river_job WHERE id = $1 AND NOT args ? 'item_kind'`, id); n != 1 {
		t.Fatal("the job of an issue names a kind")
	}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		if open, err := e.store.HasOpenJobTx(ctx, tx, task); err != nil || open {
			t.Errorf("a job of the task: %v, %v", open, err)
		}
		return e.store.DropJobTx(ctx, tx, task)
	}); err != nil {
		t.Fatal(err)
	}
	job := e.claim(w, free(1))
	if job == nil || job.Item != issue {
		t.Fatalf("claimed %+v", job)
	}
}

func TestTwoLeasesOfOneTaskAreRefused(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	_, task := pair()
	e.enqueueRef(task)
	second := e.enqueueRef(task)
	if e.claim(w, free(4)) == nil {
		t.Fatal("no job")
	}
	if job := e.claim(w, free(3)); job != nil {
		t.Fatalf("claimed %+v while the task is leased", job)
	}
	// The index refuses it too.
	_, err := e.pool.Exec(e.ctx, `
		INSERT INTO leases (job_id, worker_id, item_repo, item_number, item_kind, leased_at, expires_at)
		VALUES ($1, $2, $3, $4, 'task', now(), now())`, second, w.WorkerID, task.Repo, task.Number)
	if !isUniqueViolation(err) {
		t.Fatalf("a second live lease of the task: %v", err)
	}
}

func TestTheReadSideListsNoTask(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	issue, task := pair()
	e.put(Item{Ref: issue, Owner: "owner", FlowName: "default", FlowVersion: 1, Step: "review"})
	e.put(Item{Ref: task, Owner: "owner", FlowName: "answer", FlowVersion: 1, Step: "running"})
	e.event("for-issue", issue)
	e.event("for-task", task)
	e.enqueueRef(task)
	if job := e.claim(w, free(4)); job == nil || job.Item != task {
		t.Fatalf("claimed %+v", job)
	}
	e.enqueueRef(task) // waits
	e.enqueueRef(issue)

	reader := Reader{User: "owner", UserID: w.UserID, All: true}
	state, err := e.store.ReadState(e.ctx, reader, nil, InWork{})
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != 1 || state.Items[0].Ref != issue || state.Items[0].Step != "review" {
		t.Errorf("items %+v", state.Items)
	}
	if len(state.WaitingJobs) != 1 || state.WaitingJobs[0].Item != issue {
		t.Errorf("waiting jobs %+v", state.WaitingJobs)
	}
	if len(state.Leases) != 0 {
		t.Errorf("leases %+v", state.Leases)
	}
	// The task takes its slot all the same.
	if len(state.Workers) != 1 || state.Workers[0].Used != 1 {
		t.Errorf("workers %+v", state.Workers)
	}
	visible, err := e.store.VisibleItems(e.ctx, reader, nil)
	if err != nil || len(visible) != 1 || !visible[issue] {
		t.Errorf("visible %v, %v", visible, err)
	}
	stream, _, err := e.store.ReadStream(e.ctx, reader, nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range stream {
		if ev.Item != nil && *ev.Item != issue {
			t.Errorf("the stream has %s of %s", ev.Type, ev.Item)
		}
	}
	end, err := e.store.StreamEnd(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []ItemRef{issue, task} {
		if err := e.store.ItemVisible(e.ctx, reader, nil, ref); err != nil {
			t.Errorf("ItemVisible(%s): %v", ref, err)
		}
		events, _, err := e.store.ReadItemEvents(e.ctx, reader, nil, ref, 0, end, 100)
		if err != nil || len(events) == 0 {
			t.Fatalf("ReadItemEvents(%s): %v, %v", ref, events, err)
		}
		for _, ev := range events {
			if *ev.Item != ref {
				t.Errorf("events of %s have one of %s", ref, ev.Item)
			}
		}
	}
}

func TestItemVisibleIsThatOfTheKind(t *testing.T) {
	e := newEnv(t)
	onlyIssue, onlyTask := ItemRef{Repo: repo, Number: 7}, ItemRef{Repo: repo, Number: 8, Kind: KindTask}
	e.put(Item{Ref: onlyIssue, FlowName: "default", FlowVersion: 1, Step: "review"})
	e.put(Item{Ref: onlyTask, FlowName: "answer", FlowVersion: 1, Step: "running"})

	reader := Reader{All: true}
	for _, ref := range []ItemRef{onlyIssue, onlyTask} {
		if err := e.store.ItemVisible(e.ctx, reader, nil, ref); err != nil {
			t.Errorf("ItemVisible(%s): %v", ref, err)
		}
		other := ref
		if ref.Kind == KindTask {
			other.Kind = KindIssue
		} else {
			other.Kind = KindTask
		}
		if err := e.store.ItemVisible(e.ctx, reader, nil, other); !errors.Is(err, ErrNotFound) {
			t.Errorf("ItemVisible(%s) = %v, want ErrNotFound", other, err)
		}
	}
}

func TestOpenRequestsAndWritesKeepTheKind(t *testing.T) {
	e := newEnv(t)
	issue, task := pair()
	// Those of the issue are done, those of the task are open.
	e.append(SourceDispatcher, "merge/issue", "item.merge_requested", &issue)
	e.append(SourceDispatcher, "merged/merge/issue", "item.merge_done", &issue)
	e.append(SourceDispatcher, "merge/task", "item.merge_requested", &task)
	e.appendPayload(SourceDispatcher, "write/issue", "tracker.write", &issue, `{"action":{"kind":"close"}}`)
	e.append(SourceDispatcher, "done/write/issue", "tracker.write_done", &issue)
	e.appendPayload(SourceDispatcher, "write/task", "tracker.write", &task, `{"action":{"kind":"close"}}`)

	open, err := e.store.OpenRequests(e.ctx, "item.merge_requested", "merged/")
	if err != nil || !slices.Equal(open, []ItemRef{task}) {
		t.Errorf("open requests %v, %v; want %s", open, err, task)
	}
	open, err = e.store.OpenWrites(e.ctx, "tracker.write", "close", "done/")
	if err != nil || !slices.Equal(open, []ItemRef{task}) {
		t.Errorf("open writes %v, %v; want %s", open, err, task)
	}
}

// A message links to an issue, so a task makes no case.
func TestNotificationsAreOfIssuesOnly(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	leased, waiting := ItemRef{Repo: repo, Number: 7, Kind: KindTask}, ItemRef{Repo: repo, Number: 8, Kind: KindTask}
	collect := func() []NotifyCase {
		t.Helper()
		if err := e.store.CollectNotifications(e.ctx, NotifyScan{
			Now: e.clock.Now(), SilentBefore: e.clock.Now().Add(-time.Minute),
			Handover: "handover", Silent: "silent", Back: "back",
		}); err != nil {
			t.Fatal(err)
		}
		cases, err := e.store.OpenNotifications(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return cases
	}
	collect() // starts at the end of the log

	e.enqueueRef(leased)
	if job := e.claim(w, free(4)); job == nil || job.Item != leased {
		t.Fatalf("claimed %+v", job)
	}
	e.enqueueRef(waiting)
	e.appendPayload(SourceDispatcher, "write/task", "tracker.write", &leased, `{"action":{"kind":"handover"}}`)
	e.clock.Advance(time.Hour)
	if cases := collect(); len(cases) != 0 {
		t.Fatalf("cases of tasks: %+v", cases)
	}

	issue := ItemRef{Repo: repo, Number: 9}
	e.enqueueRef(issue)
	if cases := collect(); len(cases) != 1 || cases[0].Reason != "silent" || cases[0].Item != issue {
		t.Errorf("cases %+v, want the silent worker with %s", cases, issue)
	}
}

func TestReviewsAreThoseOfTheKind(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	issue, task := pair()
	for _, ref := range []ItemRef{issue, task} {
		e.put(Item{Ref: ref, Owner: "owner", FlowName: "default", FlowVersion: 1, Step: "review"})
		e.enqueueRef(ref)
		job := e.claim(w, free(4))
		if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{
			Outcome: protocol.OutcomeSucceeded,
			Result:  json.RawMessage(`{"verdict":"approve","commit":"` + strings.ReplaceAll(ref.Name(), "task-", "t") + `"}`),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for ref, commit := range map[ItemRef]string{issue: "7", task: "t7"} {
		reviews, err := e.store.ReadReviews(e.ctx, Reader{All: true}, nil, ref, "writer")
		if err != nil || len(reviews) != 1 || reviews[0].Result.Commit != commit {
			t.Errorf("reviews of %s: %+v, %v", ref, reviews, err)
		}
	}
}

// The evidence of a stored result can have any shape; it never takes the
// verdict or the findings of a review away.
func TestEvidenceThatCannotBeReadIsLeftOut(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	full := protocol.Evidence{Criterion: "1", Met: true, Test: "T", Path: "a.go", Symbol: "F", Note: "n"}
	cases := []struct {
		evidence string
		want     []protocol.Evidence
	}{
		{``, nil},
		{`,"evidence":null`, nil},
		{`,"evidence":"all met"`, nil},
		{`,"evidence":{"criterion":"1","met":true}`, nil},
		{`,"evidence":[]`, nil},
		{`,"evidence":[null,3,"x",[],{},{"met":true},{"criterion":"","met":true},{"criterion":"2"},` +
			`{"criterion":"3","met":null},{"criterion":"4","met":"yes"},{"criterion":"5","met":true,"test":7},` +
			`{"criterion":"1","met":true,"test":"T","path":"a.go","symbol":"F","note":"n","other":1},` +
			`{"criterion":"6","met":false}]`, []protocol.Evidence{full, {Criterion: "6"}}},
	}
	for i, c := range cases {
		ref := ItemRef{Repo: repo, Number: 100 + i}
		e.put(Item{Ref: ref, Owner: "owner", FlowName: "default", FlowVersion: 1, Step: "review"})
		e.enqueueRef(ref)
		job := e.claim(w, free(4))
		if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{
			Outcome: protocol.OutcomeSucceeded,
			Result: json.RawMessage(`{"verdict":"approve","commit":"c","findings":[{"text":"f"}]` +
				c.evidence + `}`),
		}); err != nil {
			t.Fatal(err)
		}
		reviews, err := e.store.ReadReviews(e.ctx, Reader{All: true}, nil, ref, "writer")
		if err != nil || len(reviews) != 1 || reviews[0].Result.Verdict != "approve" || len(reviews[0].Result.Findings) != 1 {
			t.Fatalf("%q: %+v, %v", c.evidence, reviews, err)
		}
		if got := reviews[0].Result.Evidence; !slices.EqualFunc(got, c.want, func(a, b protocol.Evidence) bool { return reflect.DeepEqual(a, b) }) {
			t.Errorf("%q: %+v, want %+v", c.evidence, got, c.want)
		}
	}
}

// A task of the number of an issue in work does not count for the order by
// paths, and its paths are not those of the issue.
func TestOnlyIssuesAreInWorkForTheOrderByPaths(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	issue, task := pair()
	e.put(Item{Ref: task, FlowName: "answer", FlowVersion: 1, Step: "running"})
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{
		Source: SourceGitHub, Key: "accepted-task", Type: EventItemAccepted, Item: &task,
		Payload: json.RawMessage(`{"paths":["internal/store/"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	e.enqueueRef(task)
	if job := e.claim(w, free(4)); job == nil {
		t.Fatal("no job")
	}
	enqueue := func(number int, path string) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			_, err := e.store.EnqueueJob(ctx, tx, JobSpec{
				User: "owner", Item: ItemRef{Repo: repo, Number: number}, Paths: []string{path},
				Session: protocol.Session{Role: "writer", Harness: "claude"},
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	enqueue(issue.Number+1, "internal/store/")
	enqueue(issue.Number+2, "docs/")
	caps := free(3)
	caps.Work = InWork{Accepted: EventItemAccepted, Withdrawn: "item.withdrawn", Ended: []string{"merged"}}
	if job := e.claim(w, caps); job == nil || job.Item.Number != issue.Number+1 {
		t.Fatalf("claimed %+v, want the older job: a task is not in work", job)
	}
}

// The migration runs on a database of today with an item in work, which goes
// on afterwards.
func TestTheMigrationOfTheKindKeepsWorkInProgress(t *testing.T) {
	url := storetest.NewDatabase(t)
	ctx := context.Background()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	before := fstest.MapFS{}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasPrefix(name, "migrations/0008_") {
			break
		}
		data, err := fs.ReadFile(migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = &fstest.MapFile{Data: data}
	}
	if _, err := migrate(ctx, pool, before); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{now: start}
	s, err := New(pool, Options{Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, ctx: ctx, pool: pool, store: s, clock: clock}
	// The registration of this code writes columns of a later migration; they
	// are there only while the worker is set up.
	if _, err := pool.Exec(ctx, `ALTER TABLE workers ADD COLUMN version text NOT NULL DEFAULT '',
		ADD COLUMN version_changes integer NOT NULL DEFAULT 0,
		ADD COLUMN applied_settings bigint, ADD COLUMN max_slots integer, ADD COLUMN refused_settings jsonb,
		ADD COLUMN kept_worktrees integer, ADD COLUMN kept_bytes bigint, ADD COLUMN kept_leases jsonb,
		ADD COLUMN preconditions jsonb`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE users ADD COLUMN disabled_at timestamptz`); err != nil {
		t.Fatal(err)
	}
	// Put in by hand: the event of a change has columns of a later migration,
	// and the worker below finds its user and grant there already.
	if _, err := pool.Exec(ctx, `INSERT INTO users (name, created_at) VALUES ('owner', now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_repos (user_id, repo) SELECT id, $1 FROM users`, repo); err != nil {
		t.Fatal(err)
	}
	w := e.worker("owner", "mac", []string{repo}, claude(4))
	if _, err := pool.Exec(ctx, `ALTER TABLE workers DROP COLUMN version, DROP COLUMN version_changes,
		DROP COLUMN applied_settings, DROP COLUMN max_slots, DROP COLUMN refused_settings,
		DROP COLUMN kept_worktrees, DROP COLUMN kept_bytes, DROP COLUMN kept_leases,
		DROP COLUMN preconditions`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE users DROP COLUMN disabled_at`); err != nil {
		t.Fatal(err)
	}

	// What a dispatcher of today has written: an item with a live lease, its
	// job and events, and a queued job. A job of an issue reads as before.
	live := e.enqueue(repo, 43)
	queued := e.enqueue(repo, 44)
	var lease LeaseRef
	if err := pool.QueryRow(ctx, `
		INSERT INTO leases (job_id, worker_id, item_repo, item_number, leased_at, expires_at)
		VALUES ($1, $2, $3, 43, $4, $5) RETURNING id, fencing_token`, live, w.WorkerID, repo, start, start.Add(2*time.Minute)).
		Scan(&lease.LeaseID, &lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE river_job SET state = 'running' WHERE args->>'number' = '43'`,
		`INSERT INTO items (repo, number, flow_name, flow_version, step, sessions_used) VALUES ('` + repo + `', 43, 'default', 1, 'implement', 1)`,
		`INSERT INTO events (source, key, type, item_repo, item_number, payload, created_at) VALUES ('dispatcher', 'old', 'job.leased', '` + repo + `', 43, '{}', now())`,
		`INSERT INTO events (source, key, type, payload, created_at) VALUES ('github', 'of-none', 'base.green', '{}', now())`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	applied, err := Migrate(ctx, pool)
	if err != nil || !slices.Equal(applied, []int{8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26}) {
		t.Fatalf("applied %v, %v", applied, err)
	}
	issue := ItemRef{Repo: repo, Number: 43}
	item, err := s.GetItem(ctx, issue)
	if err != nil || item.Step != "implement" || item.SessionsUsed != 1 {
		t.Fatalf("item %+v, %v", item, err)
	}
	if keys := e.eventRefs(issue); !slices.Equal(keys, []string{"old"}) {
		t.Errorf("events %v", keys)
	}
	if _, err := s.Heartbeat(ctx, w.WorkerID, lease); err != nil {
		t.Fatal(err)
	}
	job := e.claim(w, free(3))
	if job == nil || job.JobID != queued || job.Item != (ItemRef{Repo: repo, Number: 44}) {
		t.Fatalf("claimed %+v", job)
	}
	if err := s.Complete(ctx, w.WorkerID, lease, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
		t.Fatal(err)
	}
	if behind, err := s.ItemsBehind(ctx); err != nil || !slices.Contains(behind, issue) {
		t.Errorf("behind %v, %v", behind, err)
	}
	var number int
	if err := pool.QueryRow(ctx, `SELECT nextval('task_numbers')`).Scan(&number); err != nil || number != 1 {
		t.Errorf("first task number %d, %v", number, err)
	}
	for name, columns := range map[string]string{
		"items_pkey":       "(repo, number, kind)",
		"leases_live_item": "(item_repo, item_kind, item_number)",
		"events_item":      "(item_repo, item_kind, item_number, \"position\")",
	} {
		var def string
		if err := pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname = $1`, name).Scan(&def); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(def, columns) {
			t.Errorf("%s: %s, want %s", name, def, columns)
		}
	}
}
