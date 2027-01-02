package github

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// A part with a client or kept answers of its own would spend quota the others
// do not see.
func TestThePartsOfAClientShareTheKeptAnswersAndTheWaitAfterARateLimit(t *testing.T) {
	f := newFake(t)
	f.set("/issues/4", m{"number": 4, "state": "closed"})
	c := newAppClient(t, f)
	releases, replays, trains := NewReleases(checksOf(c)), NewReplays(pullsOf(c)), NewTrains(c)
	ctx := context.Background()

	_, err := replays.ReplayIssue(ctx, repo, 4)
	ok(t, err)
	c.TakeCounts()
	_, err = releases.FaultIssues(ctx, repo, events.FaultMark{}, time.Time{}, []int{4})
	ok(t, err)
	if counts := c.TakeCounts(); len(counts) != 1 || counts[0].Calls != 1 || counts[0].NotModified != 1 {
		t.Errorf("the releases read an issue the replays had read: %+v, want one call, answered 304", counts)
	}

	f.override = func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	var limit *RateLimitError
	if _, err := trains.CommitTree(ctx, repo, "abc"); !errors.As(err, &limit) {
		t.Fatalf("the read of the trains: %v, want a rate limit", err)
	}
	f.override = nil
	sent := len(f.calls)
	_, ofReleases := releases.ReadRun(ctx, repo, 1)
	_, ofReplays := replays.ReplayIssue(ctx, repo, 4)
	if !errors.As(ofReleases, &limit) || !errors.As(ofReplays, &limit) || len(f.calls) != sent {
		t.Errorf("after the rate limit of the trains: releases %v, replays %v, %d more calls", ofReleases, ofReplays, len(f.calls)-sent)
	}
}

// The merge decides with the pull requests and the checks, so a base read for one is not paid for again by the
// other, and a rate limit of one stops both and the check of a repository.
func TestPullRequestsAndChecksShareTheKeptAnswersAndTheWaitAfterARateLimit(t *testing.T) {
	f := newFake(t)
	f.base(sha1, checkRun("verify", "success"))
	c := newAppClient(t, f)
	checks, repository := NewChecks(c, nil), NewRepoCheck(c)
	pulls := NewPulls(checks)
	ctx := context.Background()

	_, err := repository.BranchHead(ctx, repo, branch)
	ok(t, err)
	c.TakeCounts()
	_, err = checks.readBase(ctx, repo, branch)
	ok(t, err)
	heads := 0
	for _, n := range c.TakeCounts() {
		if n.Route == "GET /repos/{repo}/git/ref/{ref}" {
			heads += n.NotModified
		}
	}
	if heads != 1 {
		t.Errorf("the head of the base was answered 304 %d times to the checks, want once", heads)
	}

	f.override = func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	var limit *RateLimitError
	if _, err := pulls.Contains(ctx, repo, sha1, sha2); !errors.As(err, &limit) {
		t.Fatalf("the read of the pull requests: %v, want a rate limit", err)
	}
	f.override = nil
	sent := len(f.calls)
	_, ofChecks := checks.NotStartedChecks(ctx, repo, sha1)
	_, ofRepository := repository.StatusCount(ctx, repo, sha1)
	if !errors.As(ofChecks, &limit) || !errors.As(ofRepository, &limit) || len(f.calls) != sent {
		t.Errorf("after the rate limit: checks %v, repository %v, %d more calls", ofChecks, ofRepository, len(f.calls)-sent)
	}
}
