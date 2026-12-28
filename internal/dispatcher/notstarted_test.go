package dispatcher

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const unpaid = "The job was not started because recent account payments have failed or your spending limit needs to be increased."

// redBeforeMerge is item 7 with an approved head whose check test is red.
func redBeforeMerge(t *testing.T, opts ReactorOptions, jobsErr error, checks ...flow.NotStartedCheck) *reactEnv {
	t.Helper()
	e := newReactEnv(t, opts)
	e.approve(e.toReview(), headA)
	e.host.FailedChecks(repo, 12, "test")
	e.host.NotStarted(jobsErr, checks...)
	e.checks(events.ConclusionFailure)
	return e
}

// The sequence of the issue: the review approves, the merge is refused for a
// red check, and GitHub never started that check.
func TestAJobGitHubDidNotStartIsHandedOverAndMergedAfterAGiveBack(t *testing.T) {
	t.Parallel()
	e := redBeforeMerge(t, ReactorOptions{}, nil, flow.NotStartedCheck{Name: "test", Message: unpaid})
	e.none()
	got := e.handovers()
	if e.step() != flow.StepHandover || len(got) != 1 || !strings.Contains(got[0], "`test`") || !strings.Contains(got[0], unpaid) {
		t.Fatalf("step %s, handovers %q", e.step(), got)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->'not_started_checks'->0->>'name' = 'test'`,
		flow.EventMergeRefused); n != 1 || e.host.JobReads() != 1 {
		t.Errorf("%d refusals that name the check, %d reads of the jobs", n, e.host.JobReads())
	}
	// The person ran the jobs again; the log has the success of the head.
	e.checks(events.ConclusionSuccess)
	reads := e.host.Reads()
	if err := e.resume("owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.none()
	if merged := e.host.Merges(); e.step() != flow.StepMerged || len(merged) != 1 || merged[0].Head != headA || e.host.Reads() == reads {
		t.Errorf("step %s, merges %+v, %d new reads", e.step(), merged, e.host.Reads()-reads)
	}
	if e.host.JobReads() != 1 {
		t.Errorf("%d reads of the jobs, want none for a green head", e.host.JobReads())
	}
}

func TestJobsThatCannotBeReadLeaveTheFixAndAreLogged(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	e := redBeforeMerge(t, ReactorOptions{Logger: slog.New(slog.NewTextHandler(&log, nil))}, errors.New("no answer"))
	if fix := e.take(); e.step() != flow.StepFix || fix.Session.Role != flow.RoleFix || len(e.handovers()) != 0 {
		t.Errorf("step %s, session %+v", e.step(), fix.Session)
	}
	if !strings.Contains(log.String(), "reading the jobs of the failed checks failed") || !strings.Contains(log.String(), "no answer") {
		t.Errorf("log %s", log.String())
	}
}

// Only a merge refused for a red check reads the jobs.
func TestTheJobsAreReadOnlyForARedCheck(t *testing.T) {
	t.Parallel()
	const head = headA
	red := events.PullState{State: events.StateOpen, Head: head, Checks: events.ConclusionFailure, FailedChecks: []string{"test"}}
	green, pending, conflicting, moved := red, red, red, red
	green.Checks, green.FailedChecks = events.ConclusionSuccess, nil
	pending.Checks, pending.FailedChecks = "", nil
	conflicting.Mergeable = events.Conflicting
	moved.Head = headB
	for name, c := range map[string]struct {
		state events.PullState
		reads int
	}{"red": {red, 1}, "green": {green, 0}, "pending": {pending, 0}, "conflicting": {conflicting, 0}, "another head": {moved, 0}} {
		host := &stubHost{reads: []events.PullState{c.state}}
		(&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
		if host.jobsAsked != c.reads {
			t.Errorf("%s: %d reads of the jobs, want %d", name, host.jobsAsked, c.reads)
		}
	}
}
