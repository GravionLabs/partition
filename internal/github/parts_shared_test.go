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

// Whether an issue may start is read by the reader and by the writes, so what one read is not paid for again by the
// other, and a rate limit of one stops both.
func TestIssuesAndTheirRequirementsShareTheKeptAnswersAndTheWaitAfterARateLimit(t *testing.T) {
	f := newFake(t)
	f.requiresFeature(f.blockedIssue7(body7))
	c := newAppClient(t, f)
	requirements := NewRequirements(c)
	issues := NewIssues(requirements)
	ctx := context.Background()

	i, err := c.issue(ctx, repo, 7)
	ok(t, err)
	met, err := requirements.requiresMetBlocked(ctx, repo, i)
	if err != nil || met {
		t.Fatalf("the requirements are met: %t, %v, want an unreleased Feature", met, err)
	}
	c.TakeCounts()
	_, requires, err := issues.IssueHolds(ctx, repo, 7)
	ok(t, err)
	equal(t, requires, repo+"#9")
	again := 0
	for _, n := range c.TakeCounts() {
		if n.Route == "GET /repos/{repo}/issues/{n}" {
			again += n.Calls - n.NotModified
		}
	}
	if again != 0 {
		t.Errorf("the issues read %d issues in full that the requirements had read, want none", again)
	}

	f.override = func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	var limit *RateLimitError
	if _, err := requirements.newestRelease(ctx, repo); !errors.As(err, &limit) {
		t.Fatalf("the read of the requirements: %v, want a rate limit", err)
	}
	f.override = nil
	sent := len(f.calls)
	_, _, ofIssues := issues.IssueText(ctx, repo, 7)
	_, ofPulls := pullsOf(c).Contains(ctx, repo, sha1, sha2)
	if !errors.As(ofIssues, &limit) || !errors.As(ofPulls, &limit) || len(f.calls) != sent {
		t.Errorf("after the rate limit: issues %v, pull requests %v, %d more calls", ofIssues, ofPulls, len(f.calls)-sent)
	}
}

// A reader with two clients would keep two memories and two waits.
func TestASourceWithTwoClientsIsRefused(t *testing.T) {
	f := newFake(t)
	if _, err := NewSource(checksOf(newAppClient(t, f)), issuesOf(newAppClient(t, f)), &memory{}, []string{repo}, nil); err == nil {
		t.Error("a source was made of the checks of one client and the issues of another")
	}
}
