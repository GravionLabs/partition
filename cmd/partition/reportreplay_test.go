package main

import (
	"context"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

func TestReportReplayIsRefusedWithTheFlagsOfAPeriod(t *testing.T) {
	t.Parallel()
	two := []string{"report", "--replay", "one", "--compare-replay", "two"}
	for flag, value := range map[string]string{
		"--since": "2026-12-22", "--until": "2026-12-22", "--compare": "2026-12-01", "--repo": "o/r",
		"--compare-until": "2026-12-02",
	} {
		ran(t, 2, append(two[:len(two):len(two)], flag, value), "--replay does not go with "+flag)
	}
	ran(t, 2, append(two[:len(two):len(two)], "--findings"), "--replay does not go with --findings")

	for _, args := range [][]string{
		{"report", "--replay", "one"}, {"report", "--compare-replay", "two"},
		append(two[:len(two):len(two)], "--by", "repo"), append(two[:len(two):len(two)], "--format", "html"),
		append(two[:len(two):len(two)], "more"),
	} {
		ran(t, 2, args, "usage: partition report --replay <run> --compare-replay <run>")
	}
}

// Not parallel: it sets environment variables.
func TestReportComparesTwoReplays(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--sandbox", "on", "--by", "alice"})
	for _, name := range []string{"one", "two"} {
		items := []store.ReplayItem{{N: 1, Source: 3, Commit: "abc", Policy: []byte(`{}`)}}
		run := store.ReplayRun{Name: name, Set: "first", Repo: "o/r", LimitUSD: 5, StartedBy: "alice"}
		if err := s.StartReplay(context.Background(), run, items); err != nil {
			t.Fatal(err)
		}
		ran(t, 0, []string{"replay", "stop", name, "--by", "alice"})
	}

	two := []string{"report", "--replay", "one", "--compare-replay", "two"}
	ran(t, 0, two, "| Issues of the set | one | two |", "| Not finished | 1 | 1 |", "stopped by alice",
		"### By flow version", "### By role and model")
	ran(t, 0, append(two[:len(two):len(two)], "--format", "json"), `"compared_run"`, `"not_finished_issues": 1`, `"difference"`)
	ran(t, 1, []string{"report", "--replay", "one", "--compare-replay", "three"}, "there is no replay run three")
}
