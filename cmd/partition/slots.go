package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

const slotsUsage = "partition slots <user> <worker> [<n> [--until <time>] | --clear]"

// slotsCommand runs partition slots, which limits the slots of a worker in the
// database or shows them.
func slotsCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("slots", flag.ContinueOnError)
	flags.SetOutput(stderr)
	untilText := flags.String("until", "", "when the limit ends by itself")
	clear := flags.Bool("clear", false, "remove the limit")
	// The flags may follow the other arguments.
	var words []string
	for {
		if err := flags.Parse(args); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		words = append(words, flags.Arg(0))
		args = flags.Args()[1:]
	}
	untilSet := false
	flags.Visit(func(f *flag.Flag) { untilSet = untilSet || f.Name == "until" })
	set := len(words) == 3
	if len(words) < 2 || len(words) > 3 || (set && *clear) || (untilSet && !set) {
		fmt.Fprintln(stderr, "partition: usage: "+slotsUsage)
		return 2
	}
	user, worker := words[0], words[1]
	var n int
	var until time.Time
	if set {
		var err error
		if n, err = strconv.Atoi(words[2]); err != nil || n < 0 {
			fmt.Fprintln(stderr, "partition: the number of slots must be 0 or more")
			return 2
		}
		if untilSet {
			if until, err = parseTime(*untilText); err != nil {
				fmt.Fprintf(stderr, "partition: %v\n", err)
				return 2
			}
		}
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stderr, "partition: %s is not set\n", envDatabaseURL)
		return 1
	}
	ctx := context.Background()
	fail := func(err error) int {
		if errors.Is(err, store.ErrNotFound) {
			err = fmt.Errorf("unknown worker: %w", err)
		}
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

	var slots store.WorkerSlots
	changed := true
	switch {
	case set:
		slots, err = s.LimitSlots(ctx, user, worker, n, until, whoAsks())
	case *clear:
		slots, changed, err = s.UnlimitSlots(ctx, user, worker, whoAsks())
	default:
		slots, err = s.WorkerSlots(ctx, user, worker)
	}
	if err != nil {
		return fail(err)
	}
	if !changed {
		fmt.Fprintln(stdout, "Nothing changed: there is no limit.")
	}
	limit := "none"
	if l := slots.Limit; l != nil {
		limit = strconv.Itoa(l.Slots)
		if !l.Until.IsZero() {
			limit += " until " + l.Until.UTC().Format(time.RFC3339)
		}
		limit += ", set by " + clean(l.By)
	}
	fmt.Fprintf(stdout, "%s/%s: maximum %d, limit %s, %d in use\n", clean(user), clean(worker), slots.Max, limit, slots.Used)
	return 0
}
