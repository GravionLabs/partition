package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestReleaseStartStatusAndStop(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	cmd(0, "user", "create", "owner")
	if out := cmd(1, "release", "start", "o/r"); !strings.Contains(out, "o/r has no release section") {
		t.Errorf("without a section: %q", out)
	}
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "o/r has no release.") {
		t.Errorf("status without a release: %q", out)
	}
	if out := cmd(1, "release", "stop", "o/r"); !strings.Contains(out, "no release of o/r is running") {
		t.Errorf("stop without a release: %q", out)
	}

	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(store.DispatcherStart{ReleaseRepos: []string{"o/r"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AppendEvent(ctx, store.NewEvent{Source: store.SourceDispatcher, Key: "start", Type: store.EventDispatcherStarted, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if out := cmd(0, "release", "start", "o/r"); !strings.Contains(out, "Started o/r#release-1") {
		t.Errorf("start: %q", out)
	}
	if out := cmd(0, "release", "start", "o/r"); !strings.Contains(out, "o/r#release-1 runs already") {
		t.Errorf("second start: %q", out)
	}
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "step:   new") || !strings.Contains(out, "waits for: the dispatcher") {
		t.Errorf("new: %q", out)
	}
	if out := cmd(0, "release", "stop", "o/r"); !strings.Contains(out, "Asked to stop o/r#release-1") {
		t.Errorf("stop: %q", out)
	}

	item, err := s.LatestRelease(ctx, "o/r")
	if err != nil {
		t.Fatal(err)
	}
	item.Step = "building"
	item.State = json.RawMessage(`{"commit":"abc","items":[7,8],"waiting":"the step building is not built yet"}`)
	put := func() {
		if err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error { return s.PutItem(ctx, tx, item) }); err != nil {
			t.Fatal(err)
		}
	}
	put()
	want := "o/r#release-1\n  step:   building\n  commit: abc\n  items:  #7, #8\n  candidate: none yet\n  waits for: the step building is not built yet\n"
	if out := cmd(0, "release", "status", "o/r"); out != want {
		t.Errorf("status %q, want %q", out, want)
	}
	// While the run builds, its link; then the candidate and its own.
	item.State = json.RawMessage(`{"commit":"abc","run":{"id":1,"url":"https://github.com/o/r/actions/runs/1"}}`)
	put()
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "candidate: none yet\n  link:   https://github.com/o/r/actions/runs/1\n") {
		t.Errorf("building: %q", out)
	}
	item.Step = "testing"
	item.State = json.RawMessage(`{"commit":"abc","run":{"id":1,"url":"https://github.com/o/r/actions/runs/1"},` +
		`"candidate":{"commit":"abc","version":"1.4.0","url":"https://github.com/o/r/releases/tag/candidate%2F1.4.0"}}`)
	put()
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "candidate: version 1.4.0\n  link:   https://github.com/o/r/releases/tag/candidate%2F1.4.0\n") {
		t.Errorf("candidate: %q", out)
	}
	if out := cmd(1, "release", "continue", "o/r"); !strings.Contains(out, "no release of o/r asks a person") {
		t.Errorf("continue while testing: %q", out)
	}
	// The session that tries the candidate waits for a worker, then runs.
	item.State = json.RawMessage(`{"commit":"abc","task":3,"waiting":"the test of the candidate by o/r#task-3"}`)
	put()
	task := store.ItemRef{Repo: "o/r", Number: 3, Kind: store.KindTask}
	if err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := s.PutItem(ctx, tx, store.Item{Ref: task, Owner: "owner", FlowName: flow.KindCandidate, FlowVersion: 1, Step: flow.StepRunning}); err != nil {
			return err
		}
		_, err := s.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: task, Priority: flow.PriorityTask,
			Session: protocol.Session{Role: flow.KindCandidate, Harness: "claude"}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.GrantRepo(ctx, "owner", "o/r"); err != nil {
		t.Fatal(err)
	}
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "  waits for: a worker for the test of the candidate by o/r#task-3: no_worker\n") {
		t.Errorf("test without a worker: %q", out)
	}
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'running'`); err != nil {
		t.Fatal(err)
	}
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "  waits for: the test of the candidate by o/r#task-3\n") {
		t.Errorf("test that runs: %q", out)
	}
	item.Step, item.State = "asking", json.RawMessage(`{"attempt":2,"summary":"Nothing was tried.","waiting":"a person"}`)
	put()
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "summary: Nothing was tried.\n  waits for: a person") {
		t.Errorf("asking: %q", out)
	}
	if out := cmd(0, "release", "continue", "o/r"); !strings.Contains(out, "Asked o/r#release-1 to go on") {
		t.Errorf("continue: %q", out)
	}
	if out := cmd(2, "task", "start", "candidate", "o/r"); !strings.Contains(out, "is started by a release") {
		t.Errorf("a candidate task by hand: %q", out)
	}
	// The approval names the candidate, by the user of the repository.
	item.Step, item.Owner = "approval", "owner"
	item.State = json.RawMessage(`{"commit":"abc","candidate":{"commit":"abc","version":"1.4.0"},` +
		`"pull":5,"pull_url":"https://github.com/o/r/pull/5","waiting":"a person"}`)
	put()
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "pull request: https://github.com/o/r/pull/5\n") {
		t.Errorf("approval: %q", out)
	}
	if out := cmd(1, "release", "approve", "other", "o/r", "1.4.0"); !strings.Contains(out, "other is not the user of o/r") {
		t.Errorf("another user: %q", out)
	}
	if out := cmd(1, "release", "approve", "owner", "o/r", "1.3.0"); !strings.Contains(out, "waits for the approval of 1.4.0, not of 1.3.0") {
		t.Errorf("another candidate: %q", out)
	}
	if out := cmd(0, "release", "approve", "owner", "o/r", "1.4.0"); !strings.Contains(out, "Approved 1.4.0 of o/r#release-1") {
		t.Errorf("approve: %q", out)
	}
	item.Step = "merging"
	put()
	if out := cmd(1, "release", "stop", "o/r"); !strings.Contains(out, "is merging") {
		t.Errorf("stop while merging: %q", out)
	}
	if out := cmd(1, "release", "approve", "owner", "o/r", "1.4.0"); !strings.Contains(out, "waits for no approval") {
		t.Errorf("approve while merging: %q", out)
	}
	item.Step, item.State = "empty", json.RawMessage(`{"reason":"the base holds nothing new"}`)
	put()
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "items:  none") || !strings.Contains(out, "ended:  the base holds nothing new") {
		t.Errorf("ended: %q", out)
	}
}

func TestReleaseChecksItsArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"release"}, {"release", "start"}, {"release", "approve", "o/r"}, {"release", "stop", "no-repo"},
		{"release", "approve", "owner", "no-repo", "1.0.0"}, {"release", "start", "owner", "o/r", "1.0.0"},
		{"release", "status", "o/r", "more"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), releaseUsage) {
			t.Errorf("partition %v = %d, %q", args, code, stderr.String())
		}
	}
}

// Not parallel: it sets environment variables.
func TestReleaseStatusNamesTheMilestones(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	status := func() string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run([]string{"release", "status", "o/r"}, &stdout, &stderr); code != 0 {
			t.Fatalf("status = %d, %q", code, stderr.String())
		}
		return stdout.String()
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(dispatcher.MilestonesJudged{Repo: "o/r", Milestones: []dispatcher.JudgedMilestone{
		{Number: 3, Title: "M3", Holding: []flow.Holding{
			{Repo: "o/r", Number: 7, Why: flow.HoldsHandover},
			{Repo: "o/other", Number: 4, Why: flow.HoldsPull, Pull: 9},
		}},
		{Number: 4, Title: "M4"},
		{Number: 5, Title: "M5", Error: "HTTP 502"},
		{Number: 6, Title: "M6", Unclosed: "merges that are not released yet"},
		{Number: 7, Title: "M7", Unclosed: "the close failed: HTTP 403"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "judged", Type: dispatcher.EventMilestonesJudged, Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	want := "o/r has no release.\n" +
		"milestone M3 (#3): held by\n  #7: handed over\n  o/other#4: pull request open #9\n" +
		"milestone M4 (#4): done\n" +
		"milestone M5 (#5): not done, it cannot be read: HTTP 502\n" +
		"milestone M6 (#6): done, still open: merges that are not released yet\n" +
		"milestone M7 (#7): done, still open: the close failed: HTTP 403\n"
	if out := status(); out != want {
		t.Errorf("status %q, want %q", out, want)
	}

	state, err := json.Marshal(flow.ReleaseState{Milestone: &flow.ReleaseMilestone{Number: 4, Title: "M4"}, Left: []string{"#8"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.StartRelease(ctx, store.NewRelease{
		Repo: "o/r", Flow: flow.NameRelease, Version: 1, Requested: flow.EventReleaseRequested,
		StepNew: flow.StepNew, Ended: flow.ReleaseEndSteps(), Milestone: 4, State: state,
	}); err != nil {
		t.Fatal(err)
	}
	if out := status(); !strings.Contains(out, "  cause:  milestone M4 (#4)\n  not in the candidate: #8\n") {
		t.Errorf("cause: %q", out)
	}
}
