package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestSlotsChecksItsArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{"slots"}, {"slots", "owner"}, {"slots", "owner", "mac", "x"}, {"slots", "owner", "mac", "-1"},
		{"slots", "owner", "mac", "1", "2"}, {"slots", "owner", "mac", "1", "--clear"},
		{"slots", "owner", "mac", "--until", "2030-01-02"}, {"slots", "owner", "mac", "1", "--until", "soon"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("partition %s = %d, want 2", strings.Join(args, " "), code)
		}
	}
}

// Not parallel: it sets environment variables.
func TestSlots(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	cmd := func(want int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != want {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, want, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	cmd(0, "user", "create", "owner")
	cmd(0, "token", "create", "owner", "mac")
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `UPDATE workers SET slots = 4`); err != nil {
		t.Fatal(err)
	}

	inOrder(t, cmd(0, "slots", "owner", "mac"), "owner/mac: maximum 4, limit none, 0 in use")
	inOrder(t, cmd(0, "slots", "owner", "mac", "2"), "maximum 4, limit 2, set by ")
	inOrder(t, cmd(0, "slots", "owner", "mac", "0", "--until", "2099-01-02T08:00"), "limit 0 until 2099-01-02T08:00:00Z")
	inOrder(t, cmd(1, "slots", "owner", "mac", "5"), "at most 4 slots")
	inOrder(t, cmd(1, "slots", "owner", "typo", "1"), "unknown worker")
	inOrder(t, cmd(0, "slots", "owner", "mac", "--clear"), "limit none")
	inOrder(t, cmd(0, "slots", "owner", "mac", "--clear"), "Nothing changed")
}

func TestPrintStatusShowsTheLimitOfSlots(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	one, until := 1, now.Add(time.Hour)
	state := protocol.ReadState{ReadAt: now, Workers: []protocol.ReadWorker{
		{User: "o", Name: "a", Slots: 4, Used: 2, Limit: &one, LimitUntil: &until, SlotsBy: protocol.SlotsByHand, SlotsUntil: &until},
		{User: "o", Name: "b", Slots: 2, Free: 2},
		{User: "o", Name: "c", Slots: 3, Limit: &one, SlotsBy: protocol.SlotsBySchedule, SlotsUntil: &until},
		{User: "o", Name: "d", Slots: 5, Free: 5, SlotsBy: protocol.SlotsByMaximum, SlotsUntil: &until},
		{User: "o", Name: "e", Slots: 6, Limit: &one, LimitUntil: &until},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "slots 2 used, 0 free, limit 1 by hand until 2026-12-23 13:00Z, maximum 4",
		"slots 0 used, 2 free, maximum 2",
		"limit 1 by schedule until 2026-12-23 13:00Z, maximum 3",
		"maximum 5 holds until 2026-12-23 13:00Z",
		"limit 1 until 2026-12-23 13:00Z, maximum 6")
}
