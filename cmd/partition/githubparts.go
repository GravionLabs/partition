package main

import "github.com/GravionLabs/partition/internal/github"

// githubParts are the parts on top of the one client of the app. They share its
// tokens, kept answers and the wait of a rate limit.
type githubParts struct {
	releases releaseHost
	replays  *github.Replays
	trains   trainHost
}

// releaseHost is the releases with what they share with others and the client
// has: the text of an issue.
type releaseHost struct {
	*github.Client
	*github.Releases
}

// trainHost is the trains with what the client has: the head of a branch, and
// what the check of a repository reads besides the CI of trains.
type trainHost struct {
	*github.Client
	*github.Trains
}

func newGithubParts(client *github.Client) githubParts {
	return githubParts{
		releases: releaseHost{client, github.NewReleases(client)},
		replays:  github.NewReplays(client),
		trains:   trainHost{client, github.NewTrains(client)},
	}
}
