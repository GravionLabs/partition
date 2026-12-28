package main

import (
	"context"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

func TestReplayShowAndStopArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"replay", "show", "a", "b"}, {"replay", "stop"}, {"replay", "stop", "a"}, {"replay", "stop", "--by", "alice"},
	} {
		ran(t, 2, args, "usage: partition replay")
	}
}

// Not parallel: it sets environment variables.
func TestReplayShowAndStop(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"replay", "show"}, "There is no replay run.")
	ran(t, 1, []string{"replay", "show", "one"}, "there is no replay run one")
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--sandbox", "on", "--by", "alice"})
	items := []store.ReplayItem{{N: 1, Source: 3, Policy: []byte(`{}`)}, {N: 2, Source: 4, Policy: []byte(`{}`)}}
	run := store.ReplayRun{Name: "one", Set: "first", Repo: "o/r", LimitUSD: 5, StartedBy: "alice"}
	ctx := context.Background()
	if err := s.StartReplay(ctx, run, items); err != nil {
		t.Fatal(err)
	}
	if err := s.SetReplayIssue(ctx, "one", 1, 9); err != nil {
		t.Fatal(err)
	}
	ran(t, 0, []string{"replay", "show"}, "one", "first", "o/r", "running", "after the run")
	ran(t, 0, []string{"replay", "show", "one"}, "Set:      first", "State:    running", "Cost:     $0.00 of $5.00",
		"#3", "o/r#9", "#4", "not started")

	ran(t, 1, []string{"replay", "stop", "one", "--by", "nobody"}, "there is no user nobody")
	ran(t, 0, []string{"replay", "stop", "one", "--by", "alice"}, "The replay run one is stopped")
	ran(t, 1, []string{"replay", "stop", "one", "--by", "alice"}, "it is stopped (stopped by alice)")
	ran(t, 0, []string{"replay", "show", "one"}, "stopped (stopped by alice)", "Clean-up: pending")
	if err := s.SetReplayCleanup(ctx, "one", "GitHub is away"); err != nil {
		t.Fatal(err)
	}
	ran(t, 0, []string{"replay", "show", "one"}, "Clean-up: failed, is repeated: GitHub is away")
}
