package dispatcher

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *proposeEnv) version(version string) {
	e.event(store.SourceDispatcher, store.EventDispatcherStarted, nil, map[string]string{"version": version})
}

// proposed writes the proposal of a report about a handover, now.
func (e *proposeEnv) proposed(figure string) int {
	e.t.Helper()
	position := e.handedOver(7, "stuck")
	entry := strings.Replace(entryJSON("improvement", "stuck", "t", position), `"figure":"handovers"`, `"figure":"`+figure+`"`, 1)
	e.report(entry)
	return e.created(1)[0].Number
}

// carriedOut closes the proposal as completed an hour later and installs a new
// version an hour after that; it returns when.
func (e *proposeEnv) carriedOut(number int) time.Time {
	e.t.Helper()
	e.clock.Advance(time.Hour)
	e.issues.CloseProposal(number, "completed", e.clock.Now())
	e.react()
	e.clock.Advance(time.Hour)
	e.version("2")
	return e.clock.Now()
}

// merged records n items merged at a time, each handed over once before when
// handedOver. The clock is set back to where it was.
func (e *proposeEnv) merged(at time.Time, from, n int, handedOver bool) {
	e.t.Helper()
	back := e.clock.Now()
	e.clock.Advance(at.Sub(back))
	for i := range n {
		item := ref(from + i)
		step := func(to string) {
			e.event(store.SourceDispatcher, flow.EventStepChanged, &item, map[string]string{"to": to})
		}
		e.event(events.SourceGitHub, events.ItemAccepted, &item, map[string]int{"number": item.Number})
		if handedOver {
			step(flow.StepHandover)
			step(flow.StepImplement)
		}
		step(flow.StepMerged)
	}
	e.clock.Advance(back.Sub(e.clock.Now()))
}

func (e *proposeEnv) measure() {
	e.t.Helper()
	if err := e.reactor.measureProposals(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *proposeEnv) comments(number, want int) []string {
	e.t.Helper()
	got := e.issues.ProposalComments(number)
	if len(got) != want {
		e.t.Fatalf("%d comments, want %d: %q", len(got), want, got)
	}
	return got
}

func TestACompletedProposalShowsItsFigureBeforeAndAfterOnce(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{})
	e.version("1")
	number := e.proposed("handovers_per_merged_item")
	tracker := &failingComments{ProposalTracker: e.issues}
	e.reactor.proposer = tracker
	evidence := e.clock.Now()
	installed := e.carriedOut(number)
	e.merged(evidence.Add(-24*time.Hour), 100, 10, true)
	// Older than the period before, and between the two periods.
	e.merged(evidence.Add(-measureSpan-time.Hour), 300, 5, true)
	e.merged(evidence.Add(30*time.Minute), 400, 5, true)
	e.merged(installed.Add(24*time.Hour), 200, 12, false)

	e.clock.Advance(measureSpan - time.Minute)
	e.measure()
	e.comments(number, 0)
	e.clock.Advance(time.Minute)
	writes := len(e.tracker.Writes())
	e.measure()
	got := e.comments(number, 1)[0]
	stamp := func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04") }
	for _, want := range []string{
		"<!-- partition:measured -->",
		"| Merged items | 10 | 12 |",
		"| Handovers per merged item | 1.00 | 0.00 |",
		"Expected direction: down. Result: **better**.",
		"Other changes of the same time also count into the figure.",
		stamp(installed),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	// Written once: the tracker is not asked again.
	e.clock.Advance(time.Hour)
	e.measure()
	e.react()
	e.comments(number, 1)
	if tracker.calls != 1 {
		t.Errorf("%d comments asked for", tracker.calls)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'result' = 'better'`, EventProposalMeasured); n != 1 {
		t.Errorf("%d records", n)
	}
	// Nothing is undone or opened again.
	if len(e.issues.Created()) != 1 {
		t.Errorf("issues %+v", e.issues.Created())
	}
	found, err := e.issues.Proposals(e.ctx, repo, []string{"partition:proposal"}, []int{number})
	if err != nil || len(found) != 1 || found[0].Open {
		t.Errorf("%+v %v", found, err)
	}
	// The merged items of the test have sessions of their own; the proposal
	// gets no write besides the comment.
	for _, w := range e.tracker.Writes()[writes:] {
		if w.Item.Number == number {
			t.Errorf("write %+v", w)
		}
	}
}

func TestWithFewMergedItemsTheAnswerIsThatItCanNotBeTold(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{})
	number := e.proposed("handovers")
	e.carriedOut(number)
	e.clock.Advance(measureSpan)
	// By the reaction loop.
	e.react()
	if got := e.comments(number, 1)[0]; !strings.Contains(got, "**too few items to tell**") {
		t.Errorf("%s", got)
	}
}

func TestAProposalThatWasNotCarriedOutIsNotMeasured(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]func(e *proposeEnv, number int){
		"open": func(e *proposeEnv, _ int) { e.version("2") },
		"not planned": func(e *proposeEnv, n int) {
			e.issues.CloseProposal(n, "not_planned", e.clock.Now())
			e.react()
			e.clock.Advance(time.Hour)
			e.version("2")
		},
		"no new version": func(e *proposeEnv, n int) {
			e.issues.CloseProposal(n, "completed", e.clock.Now())
			e.react()
			e.clock.Advance(time.Hour)
			e.version("1")
		},
		"opened again": func(e *proposeEnv, n int) {
			e.carriedOut(n)
			e.clock.Advance(time.Hour)
			e.issues.ReopenProposal(n)
			e.react()
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newProposeEnv(t, ReactorOptions{})
			e.version("1")
			number := e.proposed("handovers")
			e.clock.Advance(time.Hour)
			c(e, number)
			e.clock.Advance(2 * measureSpan)
			e.react()
			e.comments(number, 0)
		})
	}
}

// The states are not read while no proposal is open and --proposals is off, as
// with --observe-patterns alone, so the issue is read before its figure.
func TestAProposalOpenedAgainUnseenIsMeasuredAfterItsSecondClose(t *testing.T) {
	t.Parallel()
	for name, closedAgain := range map[string]bool{"still open": false, "closed again": true} {
		t.Run(name, func(t *testing.T) {
			e := newPatternEnv(t, ReactorOptions{})
			e.version("1")
			e.fiveConflicts("a.go")
			e.started(1)
			e.seen(e.noticed(patternFile)[0].Events[0])
			number := e.created(1)[0].Number
			e.carriedOut(number)
			e.clock.Advance(time.Hour)
			e.issues.ReopenProposal(number)
			e.react()
			if closedAgain {
				e.clock.Advance(time.Hour)
				e.issues.CloseProposal(number, "completed", e.clock.Now())
			}
			e.clock.Advance(2 * measureSpan)
			e.react()
			e.comments(number, 0)
			if !closedAgain {
				e.clock.Advance(time.Hour)
				e.issues.CloseProposal(number, "completed", e.clock.Now())
			}
			// The second fix is installed; its figure is that of this version.
			e.react()
			e.clock.Advance(time.Hour)
			e.version("3")
			installed := e.clock.Now()
			e.clock.Advance(measureSpan - time.Minute)
			e.react()
			e.comments(number, 0)
			e.clock.Advance(time.Minute)
			e.react()
			if got, want := e.comments(number, 1)[0], installed.UTC().Format("2006-01-02 15:04"); !strings.Contains(got, want) {
				t.Errorf("lacks %q:\n%s", want, got)
			}
		})
	}
}

func TestAProposalWithoutAKnownFigureIsNotMeasured(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{})
	number := e.proposed("happiness")
	e.carriedOut(number)
	e.clock.Advance(measureSpan)
	e.react()
	e.comments(number, 0)
}

type failingComments struct {
	ProposalTracker
	calls int
	fail  bool
}

func (f *failingComments) CommentProposal(ctx context.Context, repo string, number int, mark, body string) error {
	f.calls++
	if f.fail {
		return errors.New("no tracker")
	}
	return f.ProposalTracker.CommentProposal(ctx, repo, number, mark, body)
}

func TestAFailedCommentWithTheFigureIsTriedAgainAfterAWait(t *testing.T) {
	t.Parallel()
	e := newProposeEnv(t, ReactorOptions{})
	number := e.proposed("handovers")
	e.carriedOut(number)
	e.clock.Advance(measureSpan)
	failing := &failingComments{ProposalTracker: e.issues, fail: true}
	e.reactor.proposer = failing
	e.measure()
	e.measure()
	if failing.calls != 1 {
		t.Fatalf("%d calls", failing.calls)
	}
	failing.fail = false
	e.clock.Advance(closeRetry)
	e.measure()
	e.comments(number, 1)
}

// The figure of a pattern of files is the conflicts with the file per merged
// item, whatever the session named.
func TestAPatternOfAFileIsMeasuredByTheConflictsWithIt(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	e.version("1")
	e.fiveConflicts("a.go")
	e.started(1)
	evidence := e.clock.Now()
	e.seen(e.noticed(patternFile)[0].Events[0])
	number := e.created(1)[0].Number
	installed := e.carriedOut(number)
	e.merged(evidence.Add(-time.Hour), 100, 10, false)
	e.merged(installed.Add(time.Hour), 200, 10, false)
	e.clock.Advance(time.Hour)
	e.conflicted(200, "a.go")
	e.conflicted(201, "b.go")

	e.clock.Advance(measureSpan)
	e.measure()
	got := e.comments(number, 1)[0]
	for _, want := range []string{"| Conflicts with the files per merged item | 0.50 | 0.10 |", "Files: `a.go`",
		"Expected direction: down. Result: **better**."} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
}
