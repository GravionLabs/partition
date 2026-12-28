package dispatcher

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// blockedSource is what the reader says of the issues that wait for blockers.
type blockedSource struct {
	blockers []string // of item 7; none, and it is not listed
	unread   []string
}

func (b *blockedSource) of([]string) ([]store.BlockedIssue, []string) {
	var issues []store.BlockedIssue
	if len(b.blockers) > 0 {
		issues = append(issues, store.BlockedIssue{Ref: ref(7), Title: "seven", Blockers: b.blockers, ReadAt: start})
	}
	return issues, b.unread
}

func (e *reactEnv) wrote(kind string) int {
	n := 0
	for _, w := range e.tracker.Writes() {
		if w.Kind == kind {
			n++
		}
	}
	return n
}

// takenBack is a handed-over item 7 whose issue was taken back, with a reader
// that lists no blocked issue yet.
func takenBack(t *testing.T) (*reactEnv, *blockedSource) {
	t.Helper()
	source := &blockedSource{}
	opts := repairOff()
	opts.BlockedOf = source.of
	e := newReactEnv(t, opts)
	e.accept()
	e.react()
	e.withdraw()
	e.react()
	// The session that was not taken is dropped.
	e.react()
	if e.step() != flow.StepHandover || !e.labeled() {
		t.Fatalf("step %s, labeled %v", e.step(), e.labeled())
	}
	return e, source
}

func TestAReleasedHandoverThatWaitsForABlockerLosesItsLabelWithoutAComment(t *testing.T) {
	t.Parallel()
	e, source := takenBack(t)
	comments := e.comments()

	source.blockers = []string{repo + "#3"}
	e.react()
	e.react()

	if e.step() != flow.StepHandover || e.labeled() || e.comments() != comments || e.wrote(fake.WriteResume) != 1 {
		t.Errorf("step %s, labeled %v, %d comments, %d removals",
			e.step(), e.labeled(), e.comments()-comments, e.wrote(fake.WriteResume))
	}
	e.none()
}

func TestAHandoverThatNoLongerWaitsOnlyForBlockersGetsItsLabelAgain(t *testing.T) {
	t.Parallel()
	e, source := takenBack(t)
	comments := e.comments()

	for round := 1; round <= 2; round++ {
		source.blockers = []string{repo + "#3"}
		e.react()
		if e.labeled() {
			t.Fatalf("round %d: still labeled", round)
		}
		source.blockers = nil // the accept label is taken off again
		e.react()
		e.react()
		if e.step() != flow.StepHandover || !e.labeled() || e.wrote(fake.WriteMark) != round || e.comments() != comments {
			t.Fatalf("round %d: step %s, labeled %v, %d marks, %d comments",
				round, e.step(), e.labeled(), e.wrote(fake.WriteMark), e.comments()-comments)
		}
	}
}

func TestAnUnreadRepositoryDoesNotBringTheLabelBack(t *testing.T) {
	t.Parallel()
	e, source := takenBack(t)
	source.blockers = []string{repo + "#3"}
	e.react()

	// After a restart the reader knows nothing until it has read.
	source.blockers, source.unread = nil, []string{repo}
	e.react()
	if e.labeled() || e.wrote(fake.WriteMark) != 0 {
		t.Errorf("labeled %v, %d marks before the read", e.labeled(), e.wrote(fake.WriteMark))
	}
	source.unread = nil
	e.react()
	if !e.labeled() {
		t.Error("not labeled after the read")
	}
}

func TestAHandoverForAnotherReasonStaysWhenItsIssueHasABlocker(t *testing.T) {
	t.Parallel()
	source := &blockedSource{blockers: []string{repo + "#3"}}
	opts := repairOff()
	opts.BlockedOf = source.of
	e := newReactEnv(t, opts)
	review := e.toReview()
	e.finish(review, `{"verdict":"unknown"}`)
	e.react()
	// Even a reader that listed it: its acceptance stands.
	e.react()

	if e.step() != flow.StepHandover || !e.labeled() || e.wrote(fake.WriteResume) != 0 {
		t.Errorf("step %s, labeled %v, %d removals", e.step(), e.labeled(), e.wrote(fake.WriteResume))
	}
}

func TestAReleasedHandoverStartsAnewOnceItIsAccepted(t *testing.T) {
	t.Parallel()
	e, source := takenBack(t)
	source.blockers = []string{repo + "#3"}
	e.react()

	// The last blocker is closed: the reader accepts and lists it no longer.
	source.blockers = nil
	e.accept()
	e.react()
	e.react()

	if e.step() != flow.StepImplement || e.labeled() || e.wrote(fake.WriteMark) != 0 {
		t.Errorf("step %s, labeled %v, %d marks", e.step(), e.labeled(), e.wrote(fake.WriteMark))
	}
	e.take()
}

func TestAClosedIssueThatWaitedForABlockerIsNotMarkedAgain(t *testing.T) {
	t.Parallel()
	e, source := takenBack(t)
	source.blockers = []string{repo + "#3"}
	e.react()

	source.blockers = nil
	e.closed(1)
	e.react()
	e.react()

	if e.step() != flow.StepClosed || e.labeled() || e.wrote(fake.WriteMark) != 0 {
		t.Errorf("step %s, labeled %v, %d marks", e.step(), e.labeled(), e.wrote(fake.WriteMark))
	}
}

func TestAFailedRemovalForABlockerIsTriedAgainByTime(t *testing.T) {
	t.Parallel()
	e, source := takenBack(t)
	e.tracker.Fail(errors.New("github is down"))
	source.blockers = []string{repo + "#3"}
	e.react()
	if !e.labeled() {
		t.Fatal("removed despite the failure")
	}

	e.tracker.Fail(nil)
	e.clock.Advance(closeRetry + time.Second)
	e.react()
	if e.labeled() {
		t.Error("not tried again")
	}
}

func TestAMarkThatFailedIsOverOnceTheLabelIsRemovedAgain(t *testing.T) {
	t.Parallel()
	e, source := takenBack(t)
	source.blockers = []string{repo + "#3"}
	e.react()
	e.tracker.Fail(errors.New("github is down"))
	source.blockers = nil
	e.react()
	source.blockers = []string{repo + "#3"}
	e.react()

	e.tracker.Fail(nil)
	e.clock.Advance(2 * closeRetryMax)
	e.react()
	e.react()
	if e.labeled() || e.wrote(fake.WriteMark) != 0 {
		t.Errorf("labeled %v, %d marks", e.labeled(), e.wrote(fake.WriteMark))
	}
}

func TestTheStateShowsAReleasedHandoverAsWaitingForItsBlockers(t *testing.T) {
	t.Parallel()
	var issues []store.BlockedIssue
	opts := readOptions()
	opts.BlockedOf = func([]string) ([]store.BlockedIssue, []string) { return issues, nil }
	e := newEnv(t, opts)
	policy := flow.DefaultPolicy("owner", "main")
	r := newReactOn(t, e, ReactorOptions{Route: fixedRoute("default", policy)})
	r.accept()
	r.react()
	r.withdraw()
	r.react()
	r.react()
	token := e.readToken("owner", true)

	before := e.state(token).Items[0]
	// The blocker is in another repository.
	issues = []store.BlockedIssue{{Ref: ref(7), Title: "seven",
		Blockers: []string{"GravionLabs/elsewhere#796"}, ReadAt: start}}
	state := e.state(token)

	if len(before.WaitsForBlockers) != 0 {
		t.Errorf("before the release: %v", before.WaitsForBlockers)
	}
	if got := state.Items[0]; got.Step != flow.StepHandover ||
		!slices.Equal(got.WaitsForBlockers, []string{"GravionLabs/elsewhere#796"}) {
		t.Errorf("item %+v", got)
	}
	if len(state.BlockedIssues) != 1 || state.BlockedIssues[0].Number != 7 ||
		!strings.EqualFold(state.BlockedIssues[0].Repo, repo) {
		t.Errorf("blocked %+v", state.BlockedIssues)
	}
}

func TestAMergedItemWhoseLabelCameBackIsStillWatched(t *testing.T) {
	t.Parallel()
	source := &blockedSource{}
	opts := repairOff()
	opts.BlockedOf = source.of
	e := newReactEnv(t, opts)
	review := e.toReview()
	e.finish(review, `{"verdict":"unknown"}`)
	e.react()
	e.withdraw()
	e.react()
	source.blockers = []string{repo + "#3"}
	e.react()
	source.blockers = nil
	e.react()
	e.react()
	if !e.labeled() || e.wrote(fake.WriteMark) != 1 {
		t.Fatalf("labeled %v, %d marks", e.labeled(), e.wrote(fake.WriteMark))
	}

	if _, err := e.host.Merge(e.ctx, repo, 12, headA, "squash"); err != nil {
		t.Fatal(err)
	}
	e.react()
	got, err := e.store.WatchedItems(e.ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if e.step() != flow.StepMerged || !e.labeled() || !slices.Equal(got, []int{7}) {
		t.Errorf("step %s, labeled %v, watched %v", e.step(), e.labeled(), got)
	}
}
