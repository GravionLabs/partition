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
	issues := &github.Issues{}
	for _, pinax := range []string{"", "/var/lib/partition/pinax"} {
		if got := openIssues(&githubSettings{parts: githubParts{issues: issues}, pinaxDir: pinax}); got != issues {
			t.Errorf("pinax %q: %v", pinax, got)
		}
	}
}
