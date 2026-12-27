package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// taskTriageCommand runs partition task triage: it reads the issue with the
// login of the person and writes the task to the database.
func taskTriageCommand(args []string, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+taskUsage)
		return 2
	}
	if len(args) != 2 {
		return usage()
	}
	ref, err := store.ParseItemRef(args[1])
	if err != nil || ref.Kind != store.KindIssue || !repoForm.MatchString(ref.Repo) {
		return usage()
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		return startTriage(ctx, s, args[0], ref, stdout)
	})
}

// startTriage starts the triage of an issue for a user. What would refuse the
// start is asked before GitHub is read.
func startTriage(ctx context.Context, s *store.Store, user string, ref store.ItemRef, stdout io.Writer) error {
	repo, err := switchedOnRepo(ctx, s, ref.Repo)
	if err != nil {
		return err
	}
	if err := dispatcher.TriagedBefore(ctx, s, repo, ref.Number); err != nil {
		return err
	}
	granted, err := s.Granted(ctx, user, repo)
	if err != nil {
		return err
	}
	if !granted {
		return fmt.Errorf("%s is not granted to the user %s", repo, user)
	}
	issue, err := triageIssue(ctx, repo, ref.Number)
	if err != nil {
		return fmt.Errorf("%s#%d: %w", repo, ref.Number, err)
	}
	input, offered := dispatcher.TriageInput(issue)
	return startTask(ctx, s, dispatcher.TaskRequest{
		Kind: flow.KindTriage, Repo: repo, User: user, Issue: ref.Number, Input: input, Offered: offered,
	}, stdout)
}

// switchedOnRepo is the spelling of a repository of the store that is switched
// on: the task of another one would fail without a session, and the issue has
// only one.
func switchedOnRepo(ctx context.Context, s *store.Store, repo string) (string, error) {
	held, err := s.Settings(ctx)
	if err != nil {
		return "", err
	}
	stored, err := dispatcher.DecodeRepositories(held)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(stored.Repos, func(r config.Repo) bool { return strings.EqualFold(r.Repo, repo) })
	switch {
	case i < 0:
		return "", errors.New(repo + ": the store does not hold it; add it first with partition settings repo add")
	case stored.Repos[i].Off:
		return "", errors.New(repo + " is switched off")
	}
	return stored.Repos[i].Repo, nil
}

// triageIssue reads an issue with the login of the person, as issue ready does.
func triageIssue(ctx context.Context, repo string, number int) (github.TriageIssue, error) {
	ctx, cancel := context.WithTimeout(ctx, issueTimeout)
	defer cancel()
	token, err := personToken(ctx)
	if err != nil {
		return github.TriageIssue{}, err
	}
	client, err := github.NewPersonClient(token, github.ClientOptions{APIURL: githubAPIURL})
	if err != nil {
		return github.TriageIssue{}, err
	}
	return client.TriageIssue(ctx, repo, number)
}
