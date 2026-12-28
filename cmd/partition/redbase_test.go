package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestRedbaseChecksItsArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{"redbase"}, {"redbase", "o/r"}, {"redbase", "o/r#task-1"}, {"redbase", "o/r#1", "x"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("partition %s = %d, want 2", strings.Join(args, " "), code)
		}
	}
}

// Not parallel: it sets environment variables.
func TestRedbaseNamesTheRepairOfARedBaseOnly(t *testing.T) {
	t.Setenv(envDatabaseURL, storetest.NewMigratedDatabase(t, store.Migrate))
	ctx := context.Background()
	pool, err := store.Connect(ctx, os.Getenv(envDatabaseURL))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"redbase", "o/r#4"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "not red") {
		t.Fatalf("on a green base: %d %q", code, stderr.String())
	}
	payload, err := json.Marshal(map[string]string{"repo": "o/r", "branch": "main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceGitHub, Key: "o/r#0/base.red/a1", Type: "base.red", Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	// The name of the repository in another case is the same repository.
	if code := run([]string{"redbase", "O/R#4"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "repairs the red base") {
		t.Fatalf("on a red base: %d %q %q", code, stdout.String(), stderr.String())
	}
	var repo string
	if err := pool.QueryRow(ctx, `SELECT payload->>'repo' FROM events WHERE type = 'base.repair'`).Scan(&repo); err != nil || repo != "o/r" {
		t.Errorf("recorded for %q, %v", repo, err)
	}
}
