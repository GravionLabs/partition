package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/store"
)

// lateTracker is the fake tracker of an environment, known once it exists.
// With cut set, one report is written and then fails, as when the dispatcher
// stops before its record.
type lateTracker struct {
	*fake.Tracker
	cut bool
}

func (l *lateTracker) ReportFlaky(ctx context.Context, repo, check string, cases []events.FlakyCheck, create bool) (events.FlakyIssue, error) {
	issue, err := l.Tracker.ReportFlaky(ctx, repo, check, cases, create)
	if l.cut {
		l.cut = false
		return events.FlakyIssue{}, errors.New("stopped")
	}
	return issue, err
}

// flakyEnv is a reaction loop with flaky_issues on for repo when on is set.
func flakyEnv(t *testing.T, on bool) (*reactEnv, *lateTracker) {
	t.Helper()
	issues := &lateTracker{}
	e := newReactEnv(t, ReactorOptions{
		FlakyIssues: func(r string) bool { return on && r == repo },
		Issues:      issues,
	})
	issues.Tracker = e.tracker
	return e, issues
}

// flaky appends a case of the check on a commit.
func (e *reactEnv) flaky(check, commit string) {
	e.t.Helper()
	data, err := json.Marshal(events.FlakyCheck{Repo: repo, Check: check, Commit: commit, Pull: 12})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.FlakyKey(repo, commit, check), Type: events.CheckFlaky, Payload: data,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) flakyWrites() []string {
	var out []string
	for _, w := range e.tracker.Writes() {
		out = append(out, w.Kind+" "+w.Text)
	}
	return out
}

func (e *reactEnv) expectFlaky(want ...string) {
	e.t.Helper()
	if got := e.flakyWrites(); !slices.Equal(got, want) {
		e.t.Fatalf("writes %q, want %q", got, want)
	}
}

func TestAnIssueFromTheSecondCommitOn(t *testing.T) {
	t.Parallel()
	e, _ := flakyEnv(t, true)
	e.flaky("test", "a")
	e.react()
	e.expectFlaky()
	e.flaky("lint", "b")
	e.react()
	e.expectFlaky()
	e.flaky("test", "b")
	e.react()
	e.react()
	e.expectFlaky("flaky_issue test a b")
	e.flaky("test", "c")
	e.react()
	e.expectFlaky("flaky_issue test a b", "flaky_comment test c")
	// No flow is woken: there is no item and no job.
	if n := e.count(`SELECT count(*) FROM items`); n != 0 {
		t.Errorf("%d items", n)
	}
	e.none()
}

func TestACommentThatIsNotDueWaits(t *testing.T) {
	t.Parallel()
	e, _ := flakyEnv(t, true)
	e.flaky("test", "a")
	e.flaky("test", "b")
	e.react()
	e.tracker.HoldFlakyComments(e.clock.Now().Add(time.Hour))
	e.flaky("test", "c")
	e.react()
	e.tracker.HoldFlakyComments(time.Time{})
	e.react()
	e.expectFlaky("flaky_issue test a b")
	e.clock.Advance(time.Hour)
	e.react()
	e.expectFlaky("flaky_issue test a b", "flaky_comment test c")
}

func TestCasesFartherApartThanTwoWeeksGiveNoIssue(t *testing.T) {
	t.Parallel()
	e, _ := flakyEnv(t, true)
	e.flaky("test", "a")
	e.clock.Advance(15 * 24 * time.Hour)
	e.flaky("test", "b")
	e.react()
	e.expectFlaky()
}

func TestALoneCaseAfterTheWindowIsAddedToTheOpenIssue(t *testing.T) {
	t.Parallel()
	e, _ := flakyEnv(t, true)
	e.flaky("test", "a")
	e.flaky("test", "b")
	e.react()
	e.clock.Advance(30 * 24 * time.Hour)
	e.flaky("test", "c")
	e.react()
	e.expectFlaky("flaky_issue test a b", "flaky_comment test c")
}

func TestAStopBetweenTheWriteAndItsRecordWritesNoSecondIssue(t *testing.T) {
	t.Parallel()
	e, issues := flakyEnv(t, true)
	issues.cut = true
	e.flaky("test", "a")
	e.flaky("test", "b")
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.FlakyReported); n != 0 {
		t.Fatalf("%d records", n)
	}
	e.clock.Advance(closeRetry)
	e.react()
	e.expectFlaky("flaky_issue test a b")
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.FlakyReported); n != 2 {
		t.Errorf("%d records", n)
	}
}

func TestAFailedIssueIsTriedAgainByTime(t *testing.T) {
	t.Parallel()
	e, _ := flakyEnv(t, true)
	e.tracker.Fail(errors.New("down"))
	e.flaky("test", "a")
	e.flaky("test", "b")
	e.react()
	e.tracker.Fail(nil)
	e.react()
	e.expectFlaky()
	e.clock.Advance(closeRetry)
	e.react()
	e.expectFlaky("flaky_issue test a b")
}

func TestWithoutTheSettingThereIsNoIssue(t *testing.T) {
	t.Parallel()
	e, _ := flakyEnv(t, false)
	e.flaky("test", "a")
	e.flaky("test", "b")
	e.react()
	e.expectFlaky()
}
