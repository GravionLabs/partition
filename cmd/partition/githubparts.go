package main

import (
	"context"

	"github.com/GravionLabs/partition/internal/github"
)

// githubParts are the parts on top of the one client of the app. They share its
// tokens, kept answers and the wait of a rate limit.
type githubParts struct {
	checks   *github.Checks
	codeHost codeHost
	releases releaseHost
	replays  *github.Replays
	trains   trainHost
	rhythms  rhythmHost
}

// codeHost is the pull requests with their checks.
type codeHost struct {
	*github.Pulls
	*github.Checks
}

// releaseHost is the releases with what they share with others and the client
// has: the text of an issue.
type releaseHost struct {
	*github.Client
	*github.Releases
}

// trainHost is the trains with what the check of a repository reads too: the
// head of a branch and whether CI runs on a train.
type trainHost struct {
	*github.Trains
	*github.RepoCheck
}

// rhythmHost is the commit of a base with what the client has: the issues a
// session is told.
type rhythmHost struct {
	*github.Client
	*github.Pulls
}

// newGithubParts builds the parts. trainSteps names the commits that count as
// untested, see github.NewChecks.
func newGithubParts(client *github.Client, repository *github.RepoCheck, trainSteps func(ctx context.Context, repo string) (map[string]bool, error)) githubParts {
	checks := github.NewChecks(client, trainSteps)
	pulls := github.NewPulls(checks)
	return githubParts{
		checks:   checks,
		codeHost: codeHost{pulls, checks},
		releases: releaseHost{client, github.NewReleases(checks)},
		replays:  github.NewReplays(pulls),
		trains:   trainHost{github.NewTrains(client), repository},
		rhythms:  rhythmHost{client, pulls},
	}
}
