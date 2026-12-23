package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestTaskStartStartsOneTaskPerCause(t *testing.T) {
	t.Setenv(envDatabaseURL, storetest.NewDatabase(t))
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	cmd(0, "db", "migrate")
	start := []string{"task", "start", "answer", "o/r", "--cause", "red-abc"}
	if out := cmd(0, start...); !strings.Contains(out, "Started o/r#task-1 of kind answer") {
		t.Errorf("first: %q", out)
	}
	if out := cmd(0, start...); !strings.Contains(out, "o/r#task-1 is that task already") {
		t.Errorf("second: %q", out)
	}
	if out := cmd(0, "task", "start", "--cause=other", "answer", "o/r"); !strings.Contains(out, "o/r#task-2") {
		t.Errorf("other cause: %q", out)
	}
	if out := cmd(0, "task", "start", "answer", "o/r"); !strings.Contains(out, "o/r#task-1 is that task already") {
		t.Errorf("without a cause: %q", out)
	}
	if out := cmd(1, "task", "start", "default", "o/r"); !strings.Contains(out, "no kind of task") {
		t.Errorf("a flow of issues: %q", out)
	}
}

func TestTaskStartChecksItsArguments(t *testing.T) {
	for _, args := range [][]string{
		{"task"}, {"task", "stop"}, {"task", "start", "answer"}, {"task", "start", "answer", "no-repo"},
		{"task", "start", "answer", "o/r", "more"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), taskUsage) {
			t.Errorf("partition %v = %d, %q", args, code, stderr.String())
		}
	}
}

func TestStatusListsTasksApartFromTheItems(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	task := func(number int, step string) protocol.ReadTask {
		return protocol.ReadTask{Repo: "o/r", Number: number, Kind: "answer", Step: step}
	}
	running, waiting, failed := task(1, "running"), task(2, "running"), task(3, "failed")
	running.Lease = &protocol.ReadLease{User: "owner", Worker: "mac", Since: now.Add(-time.Minute)}
	waiting.Waiting = &protocol.ReadWaitingJob{Role: "answer", Since: now, Reason: protocol.WaitNoFreeSlot}
	failed.Reason = "the session ended failed"
	state := protocol.ReadState{ReadAt: now, Tasks: []protocol.ReadTask{
		running, waiting, failed, task(4, "done"), task(5, "dropped"),
		{Repo: "other/repo", Number: 6, Kind: "answer", Step: "running"},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, onlyRepo(state, "o/r")); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"Waiting (0)", "Tasks (3)",
		"o/r#task-1", "answer", "runs on owner/mac",
		"o/r#task-2", "answer session waits for a worker", "no_free_slot",
		"o/r#task-3", "failed", "the session ended failed",
		"Done tasks: 1, dropped: 1", "Merged items: 0")
	if strings.Contains(out.String(), "other/repo") {
		t.Errorf("output:\n%s", out.String())
	}
}
