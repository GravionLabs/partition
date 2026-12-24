package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// pauseCommand runs partition pause and partition unpause, which write to the
// database.
func pauseCommand(args []string, stdout, stderr io.Writer) int {
	name := args[0]
	usageOf := name + " [--repo <owner/repo>]"
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", "", "only this owner/repo, else the instance")
	var reason string
	if name == "pause" {
		usageOf += " [--reason <text>]"
		flags.StringVar(&reason, "reason", "", "why, shown by partition status")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	repoSet := false
	flags.Visit(func(f *flag.Flag) { repoSet = repoSet || f.Name == "repo" })
	switch {
	case flags.NArg() != 0:
		fmt.Fprintf(stderr, "partition: usage: partition %s\n", usageOf)
		return 2
	// An empty value must not pause the whole instance.
	case repoSet && !repoForm.MatchString(*repo):
		fmt.Fprintln(stderr, "partition: --repo must be <owner>/<repo>")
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

	scope := *repo
	if scope == "" {
		scope = "the instance"
	}
	change := func(ctx context.Context, repo, by string) (store.Pause, bool, error) {
		return s.Unpause(ctx, repo, by)
	}
	if name == "pause" {
		change = func(ctx context.Context, repo, by string) (store.Pause, bool, error) {
			return s.Pause(ctx, repo, strings.TrimSpace(reason), by)
		}
	}
	held, changed, err := change(ctx, *repo, whoAsks())
	if err != nil {
		return fail(err)
	}
	switch {
	case name == "pause" && changed:
		fmt.Fprintf(stdout, "Paused %s. Running sessions end; nothing new starts and nothing is merged.\n", scope)
	case name == "pause":
		why := clean(held.Reason)
		if why == "" {
			why = "no reason given"
		}
		fmt.Fprintf(stdout, "Nothing changed: %s is paused since %s by %s: %s\n",
			scope, held.Since.Format(time.RFC3339), clean(held.By), why)
	case changed:
		fmt.Fprintf(stdout, "Ended the pause of %s.\n", scope)
	default:
		fmt.Fprintf(stdout, "Nothing changed: %s is not paused.\n", scope)
	}
	if name == "unpause" {
		// Each pause ends by itself; name those that go on.
		rest, err := s.Pauses(ctx)
		if err != nil {
			return fail(err)
		}
		for _, p := range rest {
			switch {
			case p.Repo == "":
				fmt.Fprintln(stdout, "The instance is still paused.")
			case *repo == "":
				fmt.Fprintf(stdout, "%s is still paused.\n", clean(p.Repo))
			}
		}
	}
	return 0
}

// whoAsks names the account of the person at this terminal.
func whoAsks() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if name := os.Getenv("USER"); name != "" {
		return name
	}
	return "unknown"
}
