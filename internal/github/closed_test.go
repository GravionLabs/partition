package github

import (
	"context"
	"testing"
)

const openList = "/issues?state=open&per_page=100"

func closedKey(unix string) string { return "item.closed " + repo + "#7/issue_closed/" + unix }

func closedIssue(body, at, reason string) m {
	i := issueJSON(7, "closed", body, "ready")
	i["closed_at"], i["state_reason"] = at, reason
	return i
}

// watching is a source whose reader watches issue 7 as that of an item.
func watching(t *testing.T) (*fake, *Source, *memory) {
	t.Helper()
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	f.set(openList, []m{issueJSON(7, "open", body7)})
	s, log := newSource(t, f)
	s.UseItems(func(context.Context, string) ([]int, error) { return []int{7}, nil })
	reconcile(t, s)
	return f, s, log
}

func TestAClosedIssueIsSaidOncePerCloseByBothPaths(t *testing.T) {
	f, s, log := watching(t)
	f.set("/issues/7", closedIssue(body7, "2030-01-01T00:00:00Z", "not_planned"))
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.set(openList, []m{})
	deliver(t, s, "issues", "issues_labeled.json", secret)
	reconcile(t, s)
	reconcile(t, s)
	want := []string{accepted(hash7), withdrawn(hash7), closedKey("1893456000")}
	equal(t, log.keys(), want...)
	if got := string(log.events[2].Payload); got != `{"number":7,"reason":"not_planned","closed_at":"2030-01-01T00:00:00Z"}` {
		t.Errorf("payload %s", got)
	}
}

// The close follows an edit that withdrew the acceptance: the issue is no
// candidate and its acceptance does not stand.
func TestACloseAfterAWithdrawalIsSeen(t *testing.T) {
	f, s, log := watching(t)
	f.ready("second text")
	f.set("/issues/7/comments?per_page=100", []m{})
	reconcile(t, s)
	equal(t, log.keys(), accepted(hash7), withdrawn(hash7))
	// Still open: its issue is not read again.
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	reads := f.count("GET /repos/" + repo + "/issues/7")
	reconcile(t, s)
	if got := f.count("GET /repos/" + repo + "/issues/7"); got != reads {
		t.Errorf("an open issue was read %d times", got-reads)
	}
	f.set("/issues/7", closedIssue("second text", "2030-01-01T00:00:00Z", "completed"))
	f.set(openList, []m{})
	reconcile(t, s)
	reconcile(t, s)
	want := []string{accepted(hash7), withdrawn(hash7), closedKey("1893456000")}
	equal(t, log.keys(), want...)

	// Reopened and closed again: a new one.
	f.set(openList, []m{issueJSON(7, "open", "second text")})
	reconcile(t, s)
	f.set("/issues/7", closedIssue("second text", "2030-01-02T00:00:00Z", "completed"))
	f.set(openList, []m{})
	reconcile(t, s)
	reconcile(t, s)
	equal(t, log.keys(), append(want, closedKey("1893542400"))...)
}

func TestAnIssueThatWasNeverAcceptedSaysNothingWhenClosed(t *testing.T) {
	f := newFake(t)
	f.pulls()
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.set("/issues/7", closedIssue(body7, "2030-01-01T00:00:00Z", "completed"))
	s, log := newSource(t, f)
	deliver(t, s, "issues", "issues_labeled.json", secret)
	equal(t, log.keys())
}
