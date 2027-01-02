package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const replayCheckUsage = "partition replay check [--config <file>] <set>"

// replayCommand runs partition replay start, show and stop, and partition
// replay check, which says whether a replay set can be delivered again. The check reads and writes
// nothing (docs/replay.md).
func replayCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+strings.Join([]string{
			replayCheckUsage, replayStartUsage, replayShowUsage, replayStopUsage}, "\n       "))
		return 2
	}
	if len(args) > 0 {
		switch args[0] {
		case "start":
			return replayStart(args[1:], stdout, stderr)
		case "show":
			return replayShow(args[1:], stdout, stderr)
		case "stop":
			return replayStop(args[1:], stdout, stderr)
		}
	}
	if len(args) == 0 || args[0] != "check" {
		return usageError()
	}
	flags := flag.NewFlagSet("replay check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "partition.yaml with the GitHub App; without it the environment names the app")
	words, err := parseAnywhere(flags, args[1:])
	if err != nil {
		return 2
	}
	if len(words) != 1 {
		return usageError()
	}
	set, err := config.LoadReplaySet(words[0])
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	var faults []string
	if failed := withStore(stderr, func(ctx context.Context, s *store.Store) error {
		repo, err := sandboxRepository(ctx, s, set.Repository)
		if err != nil {
			return err
		}
		gh, err := replayApp(*configPath)
		if err != nil {
			return err
		}
		faults, err = checkReplaySet(ctx, gh, repo, set.Issues)
		return err
	}); failed != 0 {
		return failed
	}
	if len(faults) != 0 {
		printFaults(stderr, set.Name, faults)
		return 1
	}
	fmt.Fprintf(stdout, "The set %s can be delivered again: %d issues of %s.\n",
		clean(set.Name), len(set.Issues), clean(set.Repository))
	return 0
}

func printFaults(stderr io.Writer, set string, faults []string) {
	fmt.Fprintf(stderr, "partition: the set %s cannot be delivered again:\n", clean(set))
	for _, fault := range faults {
		fmt.Fprintf(stderr, "  %s\n", clean(fault))
	}
}

// sandboxRepository returns the name the store holds a repository by, if it is
// marked as a sandbox.
func sandboxRepository(ctx context.Context, s *store.Store, name string) (string, error) {
	held, err := s.Settings(ctx)
	if err != nil {
		return "", err
	}
	stored, err := dispatcher.DecodeRepositories(held)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(stored.Repos, func(r config.Repo) bool { return strings.EqualFold(r.Repo, name) })
	switch {
	case i < 0:
		return "", fmt.Errorf("partition does not have the repository %s; add it with partition settings repo add", name)
	case !stored.Repos[i].Sandbox:
		return "", fmt.Errorf("the repository %s is not marked as a sandbox; partition settings repo set %s --sandbox on --by <user> marks it",
			stored.Repos[i].Repo, stored.Repos[i].Repo)
	}
	return stored.Repos[i].Repo, nil
}

// replayApp is what reads with the GitHub App of the environment or of the
// partition.yaml at path, which may be empty and needs no github section when
// the environment names the app.
func replayApp(path string) (*githubSettings, error) {
	var section config.GitHub
	if path != "" {
		settings, err := config.Load(path, flow.Builtin())
		if err != nil {
			return nil, err
		}
		if settings.GitHub != nil {
			section = *settings.GitHub
		}
	}
	gh, err := loadGitHub(section, slog.New(slog.DiscardHandler))
	if err != nil {
		// The error can name the path of the key file, which is not printed.
		return nil, fmt.Errorf("the GitHub App cannot be loaded: name a partition.yaml with a github section with --config, or set %s and %s; "+
			"partition config check says what is wrong with a file", config.EnvAppID, config.EnvAppKeyFile)
	}
	// A replay judges no base.
	gh.parts = newGithubParts(gh.client, gh.repository, nil)
	return gh, nil
}

// checkReplaySet returns every fault of the issues and their commits. A read
// that fails ends the check.
func checkReplaySet(ctx context.Context, gh *githubSettings, repo string, issues []config.ReplayIssue) ([]string, error) {
	// Without the app every issue would seem to be missing.
	if _, err := gh.repository.Installation(ctx, repo); errors.Is(err, github.ErrNotFound) {
		return nil, fmt.Errorf("the GitHub App is not installed for %s", repo)
	} else if err != nil {
		return nil, err
	}
	var faults []string
	for _, issue := range issues {
		fault := func(format string, args ...any) {
			faults = append(faults, fmt.Sprintf("#%d: ", issue.Number)+fmt.Sprintf(format, args...))
		}
		found, err := gh.parts.replays.ReplayIssue(ctx, repo, issue.Number)
		switch {
		case errors.Is(err, github.ErrNotFound):
			fault("the repository has no such issue")
		case err != nil:
			return nil, err
		case found.PullRequest:
			fault("it is a pull request, not an issue")
		case !found.Closed:
			fault("the issue is open")
		}
		has, err := gh.parts.replays.HasCommit(ctx, repo, issue.Commit)
		if err != nil {
			return nil, err
		}
		if !has {
			fault("the repository has no commit %s", issue.Commit)
		}
	}
	return faults, nil
}
