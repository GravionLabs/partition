package main

import (
	"testing"

	"github.com/GravionLabs/partition/internal/github"
)

func TestOnlyADispatcherWithAGitHubAppListsItsRepositories(t *testing.T) {
	t.Parallel()
	if reachableRepositories(nil) != nil {
		t.Error("a list without an app")
	}
	if reachableRepositories(&githubSettings{client: &github.Client{}}) == nil {
		t.Error("no list with an app")
	}
}
