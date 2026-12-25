package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/GravionLabs/partition/internal/worker"
)

const keptUsage = `partition worker kept list --config <file> [--json]
       partition worker kept remove --config <file> [--yes] (<job>-<lease> | --older-than <duration>)`

// keptCommand runs partition worker kept. It reads the configuration of the
// worker and the clones on this machine, and needs no token and no dispatcher.
func keptCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+keptUsage)
		return 2
	}
	if len(args) == 0 || args[0] != "list" && args[0] != "remove" {
		return usageError()
	}
	remove := args[0] == "remove"
	flags := flag.NewFlagSet("worker kept "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "the configuration file of the worker (required)")
	var asJSON, yes *bool
	var olderThan *string
	if remove {
		yes = flags.Bool("yes", false, "do not ask")
		olderThan = flags.String("older-than", "", "remove all whose last commit is older, such as 720h")
	} else {
		asJSON = flags.Bool("json", false, "print one JSON object")
	}
	// Flags may stand before and after the name.
	var names []string
	for rest := args[1:]; ; rest = flags.Args()[1:] {
		if err := flags.Parse(rest); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		names = append(names, flags.Arg(0))
	}
	var age time.Duration
	if remove {
		given := false
		flags.Visit(func(f *flag.Flag) { given = given || f.Name == "older-than" })
		if given {
			d, err := time.ParseDuration(*olderThan)
			if err != nil || d <= 0 {
				fmt.Fprintf(stderr, "partition: --older-than %q is not a positive duration such as 720h\n", *olderThan)
				return 2
			}
			age = d
		}
		if len(names) > 1 || (len(names) == 1) == given {
			return usageError()
		}
	} else if len(names) != 0 {
		return usageError()
	}
	if *configPath == "" {
		return usageError()
	}
	config, err := worker.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	ctx := context.Background()
	code := 0
	all, err := worker.ListKept(ctx, config, !remove)
	if err != nil {
		// What could be read is still shown.
		fmt.Fprintf(stderr, "partition: %v\n", err)
		code = 1
	}
	if !remove {
		all = slices.DeleteFunc(all, func(k worker.Kept) bool { return !k.Listed() })
		if err := printKept(stdout, all, *asJSON); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		return code
	}

	if len(names) == 1 {
		all = slices.DeleteFunc(all, func(k worker.Kept) bool { return k.Name != names[0] })
		if len(all) == 0 {
			fmt.Fprintf(stderr, "partition: nothing is kept under the name %q\n", names[0])
			return 1
		}
	} else {
		cutoff := time.Now().Add(-age)
		all = slices.DeleteFunc(all, func(k worker.Kept) bool {
			// Without a commit there is no age to go by.
			last := k.LastCommit()
			return !k.Listed() || last.IsZero() || !last.Before(cutoff)
		})
	}

	var chosen []worker.Kept
	for _, k := range all {
		loss, err := k.Loss(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "partition: %s of %s is not removed: %v\n", k.Name, k.Repo, err)
			// One in use is left out of --older-than as expected.
			if len(names) == 1 || !errors.Is(err, worker.ErrKeptInUse) {
				code = 1
			}
			continue
		}
		chosen = append(chosen, k)
		printLoss(stdout, k, loss)
	}
	if len(chosen) == 0 {
		if len(all) == 0 {
			fmt.Fprintln(stdout, "Nothing to remove.")
		}
		return code
	}
	if !*yes {
		fmt.Fprint(stdout, "Delete this? [y/N] ")
		answer, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(stdout, "Nothing was removed.")
			return 1
		}
	}
	for _, k := range chosen {
		done, err := k.Remove(ctx)
		printRemoved(stdout, done)
		if len(done.Left) > 0 {
			code = 1
		}
		if err != nil {
			fmt.Fprintf(stderr, "partition: %s of %s: %v\n", k.Name, k.Repo, err)
			if len(names) == 1 || !errors.Is(err, worker.ErrKeptInUse) {
				code = 1
			}
		}
	}
	return code
}

func printKept(w io.Writer, all []worker.Kept, asJSON bool) error {
	if asJSON {
		if all == nil {
			all = []worker.Kept{}
		}
		return json.NewEncoder(w).Encode(struct {
			Kept []worker.Kept `json:"kept"`
		}{all})
	}
	if len(all) == 0 {
		_, err := fmt.Fprintln(w, "Nothing is kept.")
		return err
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "JOB-LEASE\tREPOSITORY\tBRANCH\tAGE\tWORKTREE\tSIZE")
	for _, k := range all {
		path, size := "-", "-"
		if k.Worktree != nil {
			path, size = k.Worktree.Path, bytesText(k.Worktree.Size)
			if k.InUse {
				size += " (in use)"
			}
		}
		if len(k.Branches) == 0 {
			age := "-"
			if last := k.LastCommit(); !last.IsZero() {
				age = ageText(time.Since(last))
			}
			fmt.Fprintf(table, "%s\t%s\t-\t%s\t%s\t%s\n", k.Name, k.Repo, age, path, size)
		}
		for _, b := range k.Branches {
			fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n", k.Name, k.Repo, b.Name,
				ageText(time.Duration(b.AgeSeconds)*time.Second), path, size)
		}
	}
	return table.Flush()
}

// ageText is an age in its largest whole unit.
func ageText(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	case d >= 2*time.Hour:
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return fmt.Sprintf("%dm", max(d, 0)/time.Minute)
}

func bytesText(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	value, unit := float64(n), ""
	for _, unit = range []string{"kB", "MB", "GB", "TB"} {
		if value /= 1000; value < 1000 {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", value, unit)
}

// printLoss says what removing k deletes.
func printLoss(w io.Writer, k worker.Kept, loss worker.KeptLoss) {
	fmt.Fprintf(w, "%s of %s:\n", k.Name, k.Repo)
	if k.Worktree != nil {
		changes := "no uncommitted changes"
		if loss.Changes {
			changes = "with uncommitted changes"
		}
		fmt.Fprintf(w, "  worktree %s, %s\n", k.Worktree.Path, changes)
	}
	for _, b := range k.Branches {
		fmt.Fprintf(w, "  branch %s\n", b.Name)
	}
	fmt.Fprintf(w, "  commits no remote has: %d\n", loss.Commits)
}

func printRemoved(w io.Writer, done worker.KeptRemoved) {
	if done.Worktree != "" {
		fmt.Fprintf(w, "Removed the worktree %s\n", done.Worktree)
	}
	for _, b := range done.Branches {
		fmt.Fprintf(w, "Removed the branch %s\n", b)
	}
	for _, left := range done.Left {
		fmt.Fprintf(w, "Left the branch %s\n", left)
	}
	for _, b := range done.Holders {
		fmt.Fprintf(w, "The local branch %s still holds removed commits; they are kept again before the next session of that branch.\n", b)
	}
}
