package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// marks is a mark tracker that keeps what it was asked to write and whether the
// log held the record then.
type marks struct {
	store *store.Store
	fail  error
	calls []string
}

func (m *marks) WriteReleaseMark(ctx context.Context, item store.ItemRef, hash string, accept []string, record int64) error {
	open, err := m.store.OpenRecords(ctx, events.IssueReleased, events.ReleaseOutcomePrefix)
	if err != nil {
		return err
	}
	recorded := false
	for _, ev := range open {
		recorded = recorded || ev.Position == record
	}
	m.calls = append(m.calls, fmt.Sprintf("%s %s %s recorded=%t", item, hash[:4], strings.Join(accept, ","), recorded))
	return m.fail
}

func releaseOf(body byte) events.Release {
	return events.Release{Repo: repo, Issue: 7, BodySHA256: strings.Repeat(string(body), 64), By: "owner", Reason: "a refined version"}
}

func releaseEvents(t *testing.T, e *reactEnv, typ string) int {
	t.Helper()
	found, err := e.store.RepoEventsSince(e.ctx, store.SourceDispatcher, typ, start.AddDate(-1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

func TestReleaseIssueRecordsFirstAndWrites(t *testing.T) {
	t.Parallel()
	m := &marks{}
	e := newReactEnv(t, ReactorOptions{Marks: m})
	m.store = e.store
	if err := e.reactor.issueReleases.ReleaseIssue(e.ctx, releaseOf('a')); err != nil {
		t.Fatal(err)
	}
	if want := []string{repo + "#7 aaaa ready recorded=true"}; !slices.Equal(m.calls, want) {
		t.Fatalf("calls = %q, want %q", m.calls, want)
	}
	record, err := e.store.EventByKey(e.ctx, store.SourceDispatcher, events.ReleaseKey(repo, 7, strings.Repeat("a", 64)))
	if err != nil || record == nil || record.Item != nil {
		t.Fatalf("record = %+v, %v", record, err)
	}
	for _, want := range []string{`"by": "owner"`, `"reason": "a refined version"`, `"issue": 7`} {
		if !strings.Contains(string(record.Payload), want) {
			t.Errorf("payload %s lacks %s", record.Payload, want)
		}
	}
	// A written release is not written again by a pass; the same text
	// released again is.
	if err := e.reactor.ProcessAll(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(m.calls) != 1 {
		t.Fatalf("calls = %q", m.calls)
	}
	for range 2 {
		if err := e.reactor.issueReleases.ReleaseIssue(e.ctx, releaseOf('a')); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.calls) != 3 || releaseEvents(t, e, events.IssueReleased) != 3 || releaseEvents(t, e, events.IssueReleaseMarked) != 3 {
		t.Errorf("calls = %q", m.calls)
	}
}

func TestAnInterruptedReleaseIsFinishedLater(t *testing.T) {
	t.Parallel()
	m := &marks{fail: errors.New("GitHub is down")}
	e := newReactEnv(t, ReactorOptions{Marks: m})
	m.store = e.store
	if err := e.reactor.issueReleases.ReleaseIssue(e.ctx, releaseOf('a')); err == nil {
		t.Fatal("no error")
	}
	// The call again finishes the open record and appends none.
	if err := e.reactor.issueReleases.ReleaseIssue(e.ctx, releaseOf('a')); err == nil {
		t.Fatal("no error")
	}
	if releaseEvents(t, e, events.IssueReleased) != 1 || releaseEvents(t, e, events.IssueReleaseMarked) != 0 {
		t.Fatal("not one open record")
	}
	// A pass waits after a failure.
	calls := len(m.calls)
	m.fail = nil
	if err := e.reactor.ProcessAll(e.ctx); err != nil || len(m.calls) != calls {
		t.Fatalf("tried before the wait: %q, %v", m.calls, err)
	}
	// A new process finds the record and finishes it.
	next, err := NewReactor(ReactorOptions{Store: e.store, Marks: m, Now: e.clock.Now,
		Route: fixedRoute("default", flow.DefaultPolicy("owner", "main"))}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.ProcessAll(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(m.calls) != calls+1 || releaseEvents(t, e, events.IssueReleaseMarked) != 1 {
		t.Fatalf("calls = %q", m.calls)
	}
}

func TestAReleaseThatCannotBeWrittenEnds(t *testing.T) {
	t.Parallel()
	m := &marks{fail: fmt.Errorf("%w: the text changed", events.ErrReleaseEnded)}
	e := newReactEnv(t, ReactorOptions{Marks: m})
	m.store = e.store
	if err := e.reactor.issueReleases.ReleaseIssue(e.ctx, releaseOf('a')); !errors.Is(err, events.ErrReleaseEnded) {
		t.Fatalf("err = %v", err)
	}
	if err := e.reactor.ProcessAll(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(m.calls) != 1 || releaseEvents(t, e, events.IssueReleaseEnded) != 1 {
		t.Errorf("calls = %q", m.calls)
	}
}

func TestReleaseIssueRefusesWhatIsNoRelease(t *testing.T) {
	t.Parallel()
	m := &marks{}
	e := newReactEnv(t, ReactorOptions{Marks: m})
	m.store = e.store
	for name, change := range map[string]func(*events.Release){
		"no person":  func(r *events.Release) { r.By = "" },
		"no reason":  func(r *events.Release) { r.Reason = "" },
		"no issue":   func(r *events.Release) { r.Issue = 0 },
		"no repo":    func(r *events.Release) { r.Repo = "" },
		"short hash": func(r *events.Release) { r.BodySHA256 = "abcd" },
		"upper hash": func(r *events.Release) { r.BodySHA256 = strings.Repeat("A", 64) },
	} {
		release := releaseOf('a')
		change(&release)
		if err := e.reactor.issueReleases.ReleaseIssue(e.ctx, release); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(m.calls) != 0 || releaseEvents(t, e, events.IssueReleased) != 0 {
		t.Errorf("calls = %q", m.calls)
	}
}
