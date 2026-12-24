package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/GravionLabs/partition/internal/store"
)

// priorityCommand runs partition priority, which sets the priority of an issue
// or lists those that are not normal. It works on the database.
func priorityCommand(args []string, stdout, stderr io.Writer) int {
	const usageOf = "partition: usage: partition priority [<owner/repo#n> high|normal|low]"
	var ref store.ItemRef
	var to store.Priority
	switch len(args) {
	case 1:
	case 3:
		var err error
		ref, err = store.ParseItemRef(args[1])
		to = store.Priority(args[2])
		if err != nil || ref.Kind != store.KindIssue ||
			(to != store.PriorityHigh && to != store.PriorityNormal && to != store.PriorityLow) {
			fmt.Fprintln(stderr, usageOf)
			return 2
		}
	default:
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
	if len(args) == 1 {
		if err := listPriorities(ctx, s, stdout); err != nil {
			return fail(err)
		}
		return 0
	}
	change, err := s.SetPriority(ctx, ref, to, whoAsks())
	if err != nil {
		return fail(err)
	}
	name := clean(change.Ref.String())
	if change.Changed {
		fmt.Fprintf(stdout, "%s: priority %s, was %s.\n", name, change.New, change.Old)
	} else {
		fmt.Fprintf(stdout, "Nothing changed: %s has the priority %s already.\n", name, change.New)
	}
	switch change.State {
	case store.PriorityOfBlocked:
		fmt.Fprintln(stdout, "It waits for a blocker.")
	case store.PriorityOfNotAccepted:
		fmt.Fprintln(stdout, "It is not accepted yet: the priority counts once it is.")
	}
	if change.RaisedBy != nil {
		fmt.Fprintf(stdout, "It counts as high: it blocks %s.\n", clean(change.RaisedBy.String()))
	}
	if len(change.Unreleased) > 0 {
		var names []string
		for _, b := range change.Unreleased {
			names = append(names, clean(b.String()))
		}
		fmt.Fprintf(stdout, "Not released and so not worked on, whatever the priority: %s\n", strings.Join(names, ", "))
	}
	return 0
}

// listPriorities prints the issues whose priority is not normal, each with who
// set it, the issue that raises it and its blockers nobody released.
func listPriorities(ctx context.Context, s *store.Store, stdout io.Writer) error {
	priorities, err := s.Priorities(ctx)
	if err != nil {
		return err
	}
	if len(priorities) == 0 {
		fmt.Fprintln(stdout, "Every issue has the priority normal.")
		return nil
	}
	for _, p := range priorities {
		line := clean(p.Ref.String()) + "  " + string(p.Priority)
		if p.By != "" {
			line += "  set to " + string(p.Set) + " by " + clean(p.By)
		}
		if p.RaisedBy != nil {
			line += "  raised by " + clean(p.RaisedBy.String())
		}
		unreleased, err := s.UnreleasedBlockers(ctx, p.Ref)
		if err != nil {
			return err
		}
		if len(unreleased) > 0 {
			var names []string
			for _, b := range unreleased {
				names = append(names, clean(b.String()))
			}
			line += "  blockers not released: " + strings.Join(names, ", ")
		}
		fmt.Fprintln(stdout, line)
	}
	return nil
}
