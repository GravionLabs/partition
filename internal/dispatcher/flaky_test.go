package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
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

// flakyEvent is a case of the check on a commit.
func flakyEvent(check, commit string) store.NewEvent {
	return store.NewEvent{
		Source: events.SourceGitHub, Key: "GravionLabs/partition#0/check.flaky/" + commit + "/" + check, Type: "check.flaky",
		Payload: json.RawMessage(`{"repo":"` + repo + `","check":"` + check + `","commit":"` + commit + `","pull":12}`),
	}
}

func (e *reactEnv) flaky(check, commit string) {
	e.t.Helper()
	if _, _, err := e.store.AppendEvent(e.ctx, flakyEvent(check, commit)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) expectFlaky(want ...string) {
	e.t.Helper()
	expectFlaky(e.t, e.tracker, want...)
}

func expectFlaky(t *testing.T, tracker *fake.Tracker, want ...string) {
	t.Helper()
	var got []string
	for _, w := range tracker.Writes() {
		got = append(got, w.Kind+" "+w.Text)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("writes %q, want %q", got, want)
	}
}

func TestAnIssueFromTheSecondCommitOn(t *testing.T) {
	t.Parallel()
	issues := &lateTracker{}
	e := newReactEnv(t, ReactorOptions{FlakyIssues: func(r string) bool { return r == repo }, Issues: issues})
	issues.Tracker = e.tracker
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

// flakyBench writes the issues of flaky checks on the fake of the store.
type flakyBench struct {
	t       *testing.T
	m       *memoryStore
	tracker *lateTracker
	mu      sync.Mutex
	retries map[flakyCheck]retry
	off     bool
}

func newFlakyBench(t *testing.T) *flakyBench {
	return &flakyBench{t: t, m: newMemoryStore(t), tracker: &lateTracker{Tracker: fake.NewTracker(nil)}, retries: map[flakyCheck]retry{}}
}

func (b *flakyBench) flaky(check string, commits ...string) {
	b.t.Helper()
	for _, commit := range commits {
		if _, _, err := b.m.AppendEvent(b.t.Context(), flakyEvent(check, commit)); err != nil {
			b.t.Fatal(err)
		}
	}
}

func (b *flakyBench) react() {
	b.t.Helper()
	if err := (flakyReports{store: b.m, issues: b.tracker, on: func(string) bool { return !b.off }, now: b.m.clock.Now,
		log: slog.New(slog.DiscardHandler), mu: &b.mu, retries: b.retries}).run(b.t.Context()); err != nil {
		b.t.Fatal(err)
	}
}

func (b *flakyBench) expect(want ...string) {
	b.t.Helper()
	expectFlaky(b.t, b.tracker.Tracker, want...)
}

func TestACommentThatIsNotDueWaits(t *testing.T) {
	t.Parallel()
	b := newFlakyBench(t)
	b.flaky("test", "a", "b")
	b.react()
	b.tracker.HoldFlakyComments(b.m.clock.Now().Add(time.Hour))
	b.flaky("test", "c")
	b.react()
	b.tracker.HoldFlakyComments(time.Time{})
	b.react()
	b.expect("flaky_issue test a b")
	b.m.clock.Advance(time.Hour)
	b.react()
	b.expect("flaky_issue test a b", "flaky_comment test c")
}

func TestCasesFartherApartThanTwoWeeksGiveNoIssue(t *testing.T) {
	t.Parallel()
	b := newFlakyBench(t)
	b.flaky("test", "a")
	b.m.clock.Advance(15 * 24 * time.Hour)
	b.flaky("test", "b")
	b.react()
	b.expect()
}

func TestALoneCaseAfterTheWindowIsAddedToTheOpenIssue(t *testing.T) {
	t.Parallel()
	b := newFlakyBench(t)
	b.flaky("test", "a", "b")
	b.react()
	b.m.clock.Advance(30 * 24 * time.Hour)
	b.flaky("test", "c")
	b.react()
	b.expect("flaky_issue test a b", "flaky_comment test c")
}

func TestAStopBetweenTheWriteAndItsRecordWritesNoSecondIssue(t *testing.T) {
	t.Parallel()
	b := newFlakyBench(t)
	b.tracker.cut = true
	b.flaky("test", "a", "b")
	b.react()
	if n := len(b.m.events(events.FlakyReported)); n != 0 {
		t.Fatalf("%d records", n)
	}
	b.m.clock.Advance(closeRetry)
	b.react()
	b.expect("flaky_issue test a b")
	want := "reported/GravionLabs/partition#0/check.flaky/a/test reported/GravionLabs/partition#0/check.flaky/b/test"
	if got := keysOf(b.m.events(events.FlakyReported)); got != want {
		t.Errorf("records %q, want %q", got, want)
	}
}

func TestAFailedIssueIsTriedAgainByTime(t *testing.T) {
	t.Parallel()
	b := newFlakyBench(t)
	b.tracker.Fail(errors.New("down"))
	b.flaky("test", "a", "b")
	b.react()
	b.tracker.Fail(nil)
	b.m.clock.Advance(59 * time.Second)
	b.react()
	b.expect()
	b.m.clock.Advance(time.Second)
	b.react()
	b.expect("flaky_issue test a b")
}

func TestWithoutTheSettingThereIsNoIssue(t *testing.T) {
	t.Parallel()
	b := newFlakyBench(t)
	b.off = true
	b.flaky("test", "a", "b")
	b.react()
	b.expect()
}

func TestWhichFlakyChecksAreReported(t *testing.T) {
	t.Parallel()
	seen := func(cases ...string) (out []store.Event) {
		for _, c := range cases {
			check, commit, _ := strings.Cut(c, " ")
			ev := flakyEvent(check, commit)
			out = append(out, store.Event{Key: ev.Key, Payload: ev.Payload})
		}
		return out
	}
	told := func(cases ...string) []store.Event {
		out := seen(cases...)
		for i := range out {
			out[i].Key = "reported/" + out[i].Key
		}
		return out
	}
	for name, c := range map[string]struct {
		seen, records []store.Event
		want          string
	}{
		"one case":                       {seen("test a"), nil, ""},
		"two commits":                    {seen("test a", "test b"), nil, "test new [a b]"},
		"one case each of two checks":    {seen("test a", "lint a"), nil, ""},
		"in the order of the first case": {seen("test a", "lint a", "lint b", "test b"), nil, "test new [a b], lint new [a b]"},
		"all told":                       {seen("test a", "test b"), told("test a", "test b"), ""},
		"one more":                       {seen("test a", "test b", "test c"), told("test a", "test b"), "test new [c]"},
		"a lone one of a known check":    {seen("test c"), told("test a", "test b"), "test known [c]"},
		"a lone one of another check":    {seen("lint c"), told("test a", "test b"), ""},
	} {
		var got []string
		for _, r := range must(flakyReportsDue(c.seen, c.records))(t) {
			kind := "known"
			if r.create {
				kind = "new"
			}
			var commits []string
			for _, p := range r.pending {
				commits = append(commits, p.commit)
			}
			got = append(got, fmt.Sprint(r.check, " ", kind, " ", commits))
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if _, err := flakyReportsDue([]store.Event{{Payload: json.RawMessage(`[]`)}}, nil); err == nil {
		t.Error("a case that cannot be read was taken")
	}
}
