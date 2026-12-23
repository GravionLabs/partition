package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestReleaseStartStatusAndStop(t *testing.T) {
	url := storetest.NewDatabase(t)
	t.Setenv(envDatabaseURL, url)
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	cmd(0, "db", "migrate")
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
	want := "o/r#release-1\n  step:   building\n  commit: abc\n  items:  #7, #8\n  waits for: the step building is not built yet\n"
	if out := cmd(0, "release", "status", "o/r"); out != want {
		t.Errorf("status %q, want %q", out, want)
	}
	item.Step, item.State = "empty", json.RawMessage(`{"reason":"the base holds nothing new"}`)
	put()
	if out := cmd(0, "release", "status", "o/r"); !strings.Contains(out, "items:  none") || !strings.Contains(out, "ended:  the base holds nothing new") {
		t.Errorf("ended: %q", out)
	}
}

func TestReleaseChecksItsArguments(t *testing.T) {
	for _, args := range [][]string{
		{"release"}, {"release", "start"}, {"release", "approve", "o/r"}, {"release", "stop", "no-repo"},
		{"release", "status", "o/r", "more"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), releaseUsage) {
			t.Errorf("partition %v = %d, %q", args, code, stderr.String())
		}
	}
}
