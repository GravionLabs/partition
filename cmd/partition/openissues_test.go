package main

import (
	"testing"

	"github.com/GravionLabs/partition/internal/github"
)

func TestTheOpenIssuesAreReadWithAGitHubAppAndEitherReader(t *testing.T) {
	t.Parallel()
	// No typed nil: the server answers no_github for nil only.
	if got := openIssues(nil); got != nil {
		t.Errorf("without GitHub: %v", got)
	}
	client := &github.Client{}
	for _, pinax := range []string{"", "/var/lib/partition/pinax"} {
		if got := openIssues(&githubSettings{client: client, pinaxDir: pinax}); got != client {
			t.Errorf("pinax %q: %v", pinax, got)
		}
	}
}
