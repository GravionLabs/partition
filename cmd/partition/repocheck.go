package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const repoCheckUsage = "partition repo check --config <file> [--base <branch>] <owner/repo>"

var repoName = regexp.MustCompile(`^[A-Za-z0-9-]+/(\.?[A-Za-z0-9_-][A-Za-z0-9._-]*)$`)

// repoCheckCommand runs partition repo check, which says what a repository
// lacks to be delivered. It ends with 0 only when every required line is yes.
func repoCheckCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+repoCheckUsage)
		return 2
	}
	if len(args) == 0 || args[0] != "check" {
		return usageError()
	}
	flags := flag.NewFlagSet("repo check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "partition.yaml (required)")
	base := flags.String("base", "", "the base branch, for a repository the store does not hold yet")
	words, err := parseAnywhere(flags, args[1:])
	if err != nil {
		return 2
	}
	if len(words) != 1 || *configPath == "" || !repoName.MatchString(words[0]) {
		return usageError()
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	settings, err := config.Load(*configPath, flow.Builtin())
	if err != nil {
		return fail(err)
	}
	if settings.GitHub == nil {
		return fail(fmt.Errorf("config %s: repo check needs the github section", *configPath))
	}
	gh, err := loadGitHub(*settings.GitHub, slog.New(slog.DiscardHandler))
	if err != nil {
		// The error can name the path of the key file, which is not printed.
		return fail(fmt.Errorf("config %s: the GitHub App cannot be loaded; partition config check %s says why", *configPath, *configPath))
	}

	code := 0
	if failed := withStore(stderr, func(ctx context.Context, s *store.Store) error {
		held, err := s.Settings(ctx)
		if err != nil {
			return err
		}
		stored, err := dispatcher.DecodeRepositories(held)
		if err != nil {
			return err
		}
		current, err := settings.WithStored(stored)
		if err != nil {
			return err
		}
		repo := config.Repo{Repo: words[0]}
		for _, r := range current.Repos {
			if strings.EqualFold(r.Repo, words[0]) {
				repo = r
			}
		}
		if *base != "" {
			repo.Base = *base
		}
		if repo.Base == "" {
			return fmt.Errorf("the store does not hold %s; name its base with --base <branch>", repo.Repo)
		}
		lines := dispatcher.CheckRepository(ctx, dispatcher.RepositoryCheck{
			Settings: current, Repo: repo, GitHub: gh.client, Grant: grantOf(s),
		})
		code = printRepoCheck(stdout, repo, lines)
		return nil
	}); failed != 0 {
		return failed
	}
	return code
}

func grantOf(s *store.Store) func(context.Context, string, string) (bool, bool, error) {
	return func(ctx context.Context, user, repo string) (bool, bool, error) {
		exists, err := s.UserExists(ctx, user)
		if err != nil || !exists {
			return false, false, err
		}
		granted, err := s.Granted(ctx, user, repo)
		return true, granted, err
	}
}

// printRepoCheck writes the list and returns the exit code.
func printRepoCheck(w io.Writer, repo config.Repo, lines []dispatcher.RepositoryLine) int {
	fmt.Fprintf(w, "%s, base %s\n", clean(repo.Repo), clean(repo.Base))
	open := 0
	for _, part := range []struct {
		title    string
		required bool
	}{{"Required", true}, {"Advice", false}} {
		fmt.Fprintf(w, "\n%s\n", part.title)
		for _, l := range lines {
			if l.Required != part.required {
				continue
			}
			fmt.Fprintf(w, "  %-8s %s\n", l.State, clean(l.Name))
			if l.State == dispatcher.CheckYes {
				continue
			}
			if l.Required {
				open++
			}
			fmt.Fprintf(w, "           why: %s\n           do:  %s\n           see: %s\n", clean(l.Reason), clean(l.Do), l.Doc)
		}
	}
	if open > 0 {
		fmt.Fprintf(w, "\nRequired lines that are not yes: %d.\n", open)
		return 1
	}
	fmt.Fprintln(w, "\nEvery required line is yes.")
	return 0
}
