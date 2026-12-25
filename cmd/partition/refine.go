package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const refineUsage = "partition refine start <owner/repo> [--issue <n>]; partition refine (show|discard) <owner/repo>"

// refineCommand runs partition refine: it records a refine run in the database,
// shows the open one or discards it. The running dispatcher does the rest.
func refineCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+refineUsage)
		return 2
	}
	if len(args) == 0 || (args[0] != "start" && args[0] != "show" && args[0] != "discard") {
		return usageError()
	}
	verb := args[0]
	flags := flag.NewFlagSet("refine "+verb, flag.ContinueOnError)
	flags.SetOutput(stderr)
	var issues []int
	if verb == "start" {
		flags.Func("issue", "the number of an issue to take; may be given more than once", func(text string) error {
			n, err := strconv.Atoi(text)
			if err != nil || n <= 0 {
				return errors.New("the number of an issue is positive")
			}
			issues = append(issues, n)
			return nil
		})
	}
	words, err := parseAnywhere(flags, args[1:])
	if err != nil {
		return 2
	}
	if len(words) != 1 || !repoForm.MatchString(words[0]) {
		return usageError()
	}
	repo := words[0]
	switch verb {
	case "show":
		return withStore(stderr, func(ctx context.Context, s *store.Store) error {
			file, err := storedFile()
			if err != nil {
				return err
			}
			return dispatcher.ShowRefine(ctx, s, file, repo, time.Now(), stdout)
		})
	case "discard":
		return withStore(stderr, func(ctx context.Context, s *store.Store) error {
			name, err := dispatcher.DiscardRefine(ctx, s, repo)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Discarded %s. The refine label stays on its issues.\n", name)
			return nil
		})
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		file, err := storedFile()
		if err != nil {
			return err
		}
		// Each call on the database has its own time limit; this one is that
		// of the reads of GitHub.
		ctx, cancel := context.WithTimeout(ctx, issueTimeout)
		defer cancel()
		token, err := personToken(ctx)
		if err != nil {
			return err
		}
		client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
		if err != nil {
			return err
		}
		done, err := dispatcher.StartRefine(ctx, s, client, file, repo, issues)
		if err != nil {
			return err
		}
		if done.Run == 0 {
			fmt.Fprintf(stdout, "No issue of %s was taken; no run was started.\n", done.Repo)
		} else {
			fmt.Fprintf(stdout, "Started refine run %d of %s. The running dispatcher goes on with it.\n", done.Run, done.Repo)
			for _, n := range done.Taken {
				fmt.Fprintf(stdout, "took      #%d\n", n)
			}
		}
		for _, out := range done.LeftOut {
			fmt.Fprintf(stdout, "left out  #%d: %s\n", out.Number, out.Reason)
		}
		return nil
	})
}
