package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestPriorityChecksItsArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{"priority", "o/r#1"}, {"priority", "o/r#1", "urgent"}, {"priority", "o/r", "high"},
		{"priority", "o/r#task-1", "high"}, {"priority", "o/r#1", "high", "x"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("partition %s = %d, want 2", strings.Join(args, " "), code)
		}
	}
}

// Not parallel: it sets environment variables.
func TestPrioritySetsAndLists(t *testing.T) {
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

	inOrder(t, cmd("priority"), "Every issue has the priority normal.")
	inOrder(t, cmd("priority", "o/r#1", "high"), "o/r#1: priority high, was normal.", "not accepted yet")
	inOrder(t, cmd("priority", "o/r#1", "high"), "Nothing changed: o/r#1 has the priority high already.")
	released := true
	if err := s.SaveBlockers(ctx, store.ItemRef{Repo: "o/r", Number: 1}, []string{"o/r#2"}, &released); err != nil {
		t.Fatal(err)
	}
	inOrder(t, cmd("priority", "o/r#2", "low"), "o/r#2: priority low, was normal.",
		"It counts as high: it blocks o/r#1.")
	inOrder(t, cmd("priority", "o/r#1", "high"), "It waits for a blocker.",
		"Not released and so not worked on, whatever the priority: o/r#2")
	inOrder(t, cmd("priority"), "o/r#1  high  set to high by ", "blockers not released: o/r#2",
		"o/r#2  high  set to low by ", "raised by o/r#1")
	inOrder(t, cmd("priority", "o/r#1", "normal"), "o/r#1: priority normal, was high.")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"priority", "no/where#1", "high"}, &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "not granted") {
		t.Errorf("unknown repository: %d %q", code, stderr.String())
	}
}
