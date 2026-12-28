package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	replayShowUsage = "partition replay show [<run>]"
	replayStopUsage = "partition replay stop <run> --by <user>"
)

// replayShow runs partition replay show: the runs, or how one stands
// (docs/replay.md).
func replayShow(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("replay show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	if len(words) > 1 {
		fmt.Fprintln(stderr, "partition: usage: "+replayShowUsage)
		return 2
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if len(words) == 0 {
			runs, err := s.ReplayRuns(ctx)
			if err != nil {
				return err
			}
			printReplays(stdout, runs)
			return nil
		}
		run, err := s.Replay(ctx, words[0])
		if err != nil {
			return err
		}
		printReplay(stdout, run)
		return nil
	})
}

// replayStop runs partition replay stop, which ends a running run; the
// dispatcher cleans it up.
func replayStop(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("replay stop", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "who stops the run")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	if len(words) != 1 || *by == "" {
		fmt.Fprintln(stderr, "partition: usage: "+replayStopUsage)
		return 2
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		known, err := s.UserExists(ctx, *by)
		if err != nil {
			return err
		}
		if !known {
			return fmt.Errorf("there is no user %s", *by)
		}
		if err := s.StopReplayBy(ctx, words[0], *by); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "The replay run %s is stopped. The dispatcher closes its pull requests and issues and deletes its branches.\n",
			clean(words[0]))
		return nil
	})
}

func replayState(run store.ReplayStatus) string {
	if run.Reason == "" {
		return run.State
	}
	return run.State + " (" + clean(run.Reason) + ")"
}

func replayCleanup(run store.ReplayStatus) string {
	switch {
	case run.State == store.ReplayRunning:
		return "after the run"
	case run.Cleaned:
		return "done"
	case run.CleanupError != "":
		return "failed, is repeated: " + clean(run.CleanupError)
	}
	return "pending"
}

func printReplays(w io.Writer, runs []store.ReplayStatus) {
	if len(runs) == 0 {
		fmt.Fprintln(w, "There is no replay run.")
		return
	}
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "RUN\tSET\tREPOSITORY\tSTATE\tCLEAN-UP")
	for _, r := range runs {
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\n", clean(r.Name), clean(r.Set), clean(r.Repo), replayState(r), replayCleanup(r))
	}
	_ = t.Flush()
}

func printReplay(w io.Writer, run store.ReplayDetail) {
	fmt.Fprintf(w, "Run:      %s\nSet:      %s\nState:    %s\nCost:     $%.2f of $%.2f\n",
		clean(run.Name), clean(run.Set), replayState(run.ReplayStatus), run.SpentUSD, run.LimitUSD)
	if run.UnknownCost > 0 {
		fmt.Fprintf(w, "Sessions without known cost: %d\n", run.UnknownCost)
	}
	fmt.Fprintf(w, "Clean-up: %s\n\n", replayCleanup(run.ReplayStatus))
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "ISSUE\tREPLAYED AS\tOUTCOME")
	for _, i := range run.Items {
		as, outcome := "-", i.Outcome
		if i.Issue != 0 {
			as = fmt.Sprintf("%s#%d", clean(run.Repo), i.Issue)
		}
		switch outcome {
		case "":
			outcome = "not started"
		case flow.StepHandover:
			outcome = "handed over"
		}
		fmt.Fprintf(t, "#%d\t%s\t%s\n", i.Source, as, clean(outcome))
	}
	_ = t.Flush()
}
