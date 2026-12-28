package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestPauseChecksItsArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{"pause", "extra"}, {"pause", "--repo", ""}, {"pause", "--repo", "r"}, {"unpause", "--repo="},
		{"unpause", "--reason", "x"}, {"unpause", "--new-items"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("partition %s = %d, want 2", strings.Join(args, " "), code)
		}
	}
}

// Not parallel: it sets environment variables.
func TestPauseAndUnpause(t *testing.T) {
	t.Setenv(envDatabaseURL, storetest.NewMigratedDatabase(t, store.Migrate))
	cmd := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("partition %s = %d; stderr %q", strings.Join(args, " "), code, stderr.String())
		}
		return stdout.String()
	}
	cmd("user", "create", "owner")
	cmd("user", "grant", "owner", "o/r")

	inOrder(t, cmd("unpause"), "Nothing changed: the instance is not paused.")
	inOrder(t, cmd("pause", "--reason", "update"), "Paused the instance.")
	inOrder(t, cmd("pause"), "Nothing changed: the instance is paused since", "update")
	inOrder(t, cmd("pause", "--repo", "o/r"), "Paused o/r.")
	inOrder(t, cmd("unpause"), "Ended the pause of the instance.", "o/r is still paused.")
	inOrder(t, cmd("unpause", "--repo", "o/r"), "Ended the pause of o/r.")

	inOrder(t, cmd("pause", "--new-items", "--repo", "o/r"), "Paused new items of o/r. Started items go on")
	inOrder(t, cmd("pause", "--new-items", "--repo", "o/r"), "Nothing changed: o/r is paused for new items only since")
	inOrder(t, cmd("unpause"), "o/r is still paused for new items only.")
	inOrder(t, cmd("pause", "--repo", "o/r"), "Paused o/r.", "replaces the pause of new items")
}

func TestPrintStatusNamesThePauses(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	state := protocol.ReadState{ReadAt: now, Pauses: []protocol.ReadPause{
		{By: "alice", Reason: "up\x1b[2Jdate", Since: now.Add(-time.Hour)},
		{Repo: "o/other", Kind: protocol.PauseNewItems, By: "bob", Since: now},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "Paused (2)", "the instance", "since 2026-12-22 11:00Z (1h0m0s ago)", "by alice", "up[2Jdate (everything)",
		"o/other", "no reason given (new items only)")
	if one := onlyRepo(state, "o/r"); len(one.Pauses) != 1 || one.Pauses[0].Repo != "" {
		t.Errorf("only o/r: %+v", one.Pauses)
	}
}
