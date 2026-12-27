package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/GravionLabs/partition/internal/store"
)

// redbaseCommand runs partition redbase, by which a person names the issue that
// repairs the red base of its repository. It works on the database.
func redbaseCommand(args []string, stdout, stderr io.Writer) int {
	const usageOf = "partition: usage: partition redbase <owner/repo#n>"
	if len(args) != 2 {
		fmt.Fprintln(stderr, usageOf)
		return 2
	}
	ref, err := store.ParseItemRef(args[1])
	if err != nil || ref.Kind != store.KindIssue {
		fmt.Fprintln(stderr, usageOf)
		return 2
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stderr, "partition: %s is not set\n", envDatabaseURL)
		return 1
	}
	ctx := context.Background()
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return fail(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		return fail(err)
	}
	err = s.NameRepair(ctx, ref, whoAsks())
	if errors.Is(err, store.ErrBaseNotRed) {
		fmt.Fprintf(stderr, "partition: nothing changed: the base of %s is not red\n", clean(ref.Repo))
		return 1
	}
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "%s repairs the red base: its sessions come ahead until the base is green.\n", clean(ref.String()))
	return 0
}
