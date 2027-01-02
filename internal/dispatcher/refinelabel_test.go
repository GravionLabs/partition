// The accepted label on a collecting issue (#1399).

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// labelHost is the collecting issue 900 as the accepted label sees it: event is
// the label event that stands, 0 while the label is off. mu guards event and
// said where the routines run.
type labelHost struct {
	mu    sync.Mutex
	e     *releaseLabelEnv
	event int64
	said  []string
}

func (h *labelHost) write() error {
	if h.e.to.Fail != nil {
		if err := h.e.to.Fail(); err != nil {
			return err
		}
	}
	return nil
}

func (h *labelHost) RefineIssue(ctx context.Context, repo string, number int) (github.RefineIssue, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := github.RefineIssue{Number: number, State: "open", Labels: []string{config.RefinementLabel}}
	now, err := h.e.to.RefinedIssue(ctx, repo, number)
	if err != nil {
		return out, err
	}
	if !now.Gone && !now.Open {
		out.State = "closed"
	}
	if h.event != 0 {
		out.Labels = append(out.Labels, acceptedName)
	}
	return out, nil
}

func (h *labelHost) IssueHolds(context.Context, string, int) ([]string, []string, error) {
	return nil, nil, nil
}

func (h *labelHost) MarkStands(context.Context, store.ItemRef, string, func(string) (bool, error)) (bool, error) {
	return false, nil
}

func (h *labelHost) AddIssueLabel(_ context.Context, _ string, number int, label string) error {
	h.e.t.Errorf("label %s on #%d", label, number)
	return nil
}

func (h *labelHost) SayOfLabel(_ context.Context, _ store.ItemRef, mark, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if slices.ContainsFunc(h.said, func(s string) bool { return strings.HasPrefix(s, mark) }) {
		return nil
	}
	if err := h.write(); err != nil {
		return err
	}
	h.said = append(h.said, mark+"\n"+text)
	return nil
}

func (h *labelHost) RemoveAcceptedLabel(_ context.Context, _ store.ItemRef, _ string, event int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.event != event {
		return nil
	}
	if err := h.write(); err != nil {
		return err
	}
	h.event = 0
	return nil
}

// releaseLabelEnv is a shown run whose repository has the accepted label, unless
// labelOff, and takes releases, unless repoOff.
type releaseLabelEnv struct {
	*shownEnv
	on                *labelHost
	labelOff, repoOff bool
}

type labelRepos struct {
	ReactorRepositories
	e *releaseLabelEnv
}

func (r labelRepos) Accepting(string) bool { return !r.e.repoOff }
func (r labelRepos) AcceptedLabel(string) string {
	if r.e.labelOff || r.e.repoOff {
		return ""
	}
	return acceptedName
}

func (e *releaseLabelEnv) connect() {
	e.reactor.accepted, e.reactor.issueReleases.writes = e.on, e.on
	with := e.reactor.repositories.current
	e.reactor.repositories.current = func() ReactorRepositories { return labelRepos{with(), e} }
	// The refine runs are told at their start whether the label is worked.
	e.newRoutines()
}

func labelShown(t *testing.T, change func(int, *protocol.Refinement), numbers ...int) *releaseLabelEnv {
	t.Helper()
	e := &releaseLabelEnv{shownEnv: newShownEnv(t, numbers...)}
	e.on = &labelHost{e: e}
	for _, n := range numbers {
		i := e.to.Issues[n]
		i.Labels = []string{"pbi", config.DefaultRefineLabel}
		e.to.Issues[n] = i
	}
	for _, n := range []int{7, 8, 9, 20, 30} {
		e.to.Issues[n] = events.RefinedIssue{Title: "other", Open: true}
	}
	e.releasing()
	e.connect()
	for range numbers {
		e.finishNext(change)
	}
	e.body()
	return e
}

// revive is a stop and a new start of the reaction loop.
func (e *releaseLabelEnv) revive() {
	e.t.Helper()
	r, err := NewReactor(ReactorOptions{Store: e.store, Route: e.reactor.route, Tracker: e.tracker, CodeHost: e.host,
		Now: e.clock.Now, TaskPolicy: configured, Refinements: e.to, Marks: e.to}, RoutineOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
	e.releasing()
	e.connect()
}

// set records a setting of the label on the collecting issue by a person with
// write access, as change makes it.
func (e *releaseLabelEnv) set(event int64, change func(*events.AcceptedLabel)) {
	e.t.Helper()
	p := events.AcceptedLabel{Repo: repo, Issue: 900, Label: acceptedName, LabelEvent: event, At: e.clock.Now(),
		By: "Octo-Person", ByKind: events.SetByPerson, WriteAccess: true, TextSHA256: "x", BodySHA256: "x", Collecting: true}
	if change != nil {
		change(&p)
	}
	data, err := json.Marshal(p)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: events.SourceGitHub,
		Key: events.AcceptedLabelKey(repo, 900, event, 0), Type: events.AcceptedLabeled, Payload: data}); err != nil {
		e.t.Fatal(err)
	}
	e.on.mu.Lock()
	defer e.on.mu.Unlock()
	e.on.event = event
}

// acceptByLabel works the settings of the label alone, without the open releases.
func (e *releaseLabelEnv) acceptByLabel() error {
	r := e.reactor
	return acceptanceOf(r.store, r.repositories, r.accepted, r.issueReleases, &refineReads{}, r.now, r.log).byLabel(e.ctx)
}

// judge works the recorded settings of the label up to the release, which the
// next pass begins.
func (e *releaseLabelEnv) judge() {
	e.t.Helper()
	if err := e.acceptByLabel(); err != nil {
		e.t.Fatal(err)
	}
	if e.events(EventAcceptedJudged) != 1 || e.events(EventRefineReleaseAsked) != 0 {
		e.t.Fatal("not between the two")
	}
}

// passes runs the loop, the waits after a failure over.
func (e *releaseLabelEnv) passes() {
	e.t.Helper()
	for range 4 {
		e.clock.Advance(closeRetryMax)
		e.react()
	}
}

// releasedOf counts the release records of an issue.
func (e *releaseLabelEnv) releasedOf(number int) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1 AND (payload->>'issue')::int = $2`, events.IssueReleased, number)
}

// nothing fails when the label released something or is still on.
func (e *releaseLabelEnv) nothing(says string) {
	e.t.Helper()
	if len(e.to.Log) != 0 || e.events(EventRefineReleaseAsked)+e.events(events.IssueReleased) != 0 {
		e.t.Errorf("released: %q", e.to.Log)
	}
	if e.on.event != 0 || len(e.on.said) != 1 || !strings.Contains(e.on.said[0], says) {
		e.t.Errorf("label event %d, comments %q, want one with %q", e.on.event, e.on.said, says)
	}
}

func splitSecond(n int, r *protocol.Refinement) {
	if n == 2 {
		threeParts(n, r)
	}
}

func TestTheLabelOnACollectingIssueDoesWhatAReleaseLineForAllDoes(t *testing.T) {
	t.Parallel()
	logs := map[string][]string{}
	for _, way := range []string{"line", "label"} {
		e := labelShown(t, splitSecond, 1, 2)
		contains(t, e.body(), "/release all", "Or set the label `"+acceptedName+"` on this issue")
		if way == "line" {
			e.answer(1, "/release all")
		} else {
			// The dispatcher writes the text of the collecting issue anew.
			e.set(77, func(p *events.AcceptedLabel) { p.EditedAt, p.RenamedAt = p.At.Add(time.Hour), p.At })
		}
		e.passes()
		logs[way] = e.to.Log
		if !e.to.Closed[900] || e.closeReason() != "released" || e.releasedOf(1) != 1 || e.releasedOf(2) != 1 || e.releasedOf(900) != 0 {
			t.Errorf("%s: closed %v, writes %q", way, e.to.Closed, e.to.Log)
		}
		if way == "line" {
			continue
		}
		if e.on.event != 0 || len(e.on.said) != 0 {
			t.Errorf("label event %d, comments %q", e.on.event, e.on.said)
		}
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND key LIKE '%/label-77' AND payload->>'by' = 'Octo-Person'
			AND payload->>'label' = $2 AND payload->>'label_event' = '77' AND payload->>'comment' = '0'`, EventRefineReleaseAsked, acceptedName); n != 1 {
			t.Errorf("%d records of the release", n)
		}
		all := e.events(events.IssueReleased)
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'by' = 'Octo-Person' AND payload->>'by_kind' = 'github'
			AND payload->>'label_event' = '77' AND payload->>'reason' = $2`, events.IssueReleased,
			"released in the collecting issue #900 by the label "+acceptedName+", label event 77"); n != all || all != 4 {
			t.Errorf("%d of %d release records name the label", n, all)
		}
	}
	if len(logs["line"]) == 0 || !slices.Equal(logs["line"], logs["label"]) {
		t.Errorf("line  %q\nlabel %q", logs["line"], logs["label"])
	}
}

func TestTheLabelLeavesOutAnOpenQuestionAndANewerVersion(t *testing.T) {
	t.Parallel()
	e := labelShown(t, func(n int, r *protocol.Refinement) {
		if n == 2 {
			asking("Which port?")(n, r)
		}
	}, 1, 2, 3)
	before := e.clock.Now()
	e.clock.Advance(time.Second)
	e.answer(1, "#1 should say more")
	e.wait()
	e.work(protocol.RefinementAnswers{Issues: []protocol.AnsweredIssue{text(1, refinedBody+"\nMore.")},
		Questions: []protocol.AnsweredQuestion{said(1, "open", "Not said.")}})
	contains(t, e.body(), "| #1 | changed | S | 2 |")
	// Set before version 2 was shown, read after it.
	e.set(77, func(p *events.AcceptedLabel) { p.At = before })
	e.passes()
	contains(t, e.comments(), "release=label-77 ", "#1 is not released: there is a newer version than the one shown when the label was set.",
		"#2 is not released: it has an open question.")
	if e.issue(1).Body != "b" || e.issue(2).Body != "b" || !e.written(3) || e.on.event != 0 || e.to.Closed[900] {
		t.Errorf("writes %q, label event %d", e.to.Log, e.on.event)
	}
	// Set again it releases the version the answer made, and nothing twice.
	e.set(78, nil)
	e.passes()
	if !strings.Contains(e.issue(1).Body, "More.") || e.releasedOf(1) != 1 || e.releasedOf(3) != 1 || e.releasedOf(2) != 0 || e.on.event != 0 {
		t.Errorf("set again: writes %q, label event %d", e.to.Log, e.on.event)
	}
}

func TestTheLabelOfWhoMayNotReleaseReleasesNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*events.AcceptedLabel)
		says   string
	}{
		"an app":          {func(p *events.AcceptedLabel) { p.ByKind = events.SetByApp }, "only a person"},
		"a bot":           {func(p *events.AcceptedLabel) { p.ByKind = events.SetByBot }, "only a person"},
		"no write access": {func(p *events.AcceptedLabel) { p.WriteAccess = false }, "`Octo-Person` has no write access"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := labelShown(t, nil, 1)
			e.set(77, c.change)
			e.passes()
			e.nothing(c.says)
			if e.to.Closed[900] {
				t.Error("the run ended")
			}
		})
	}
}

func TestTheLabelOnTheCollectingIssueOfARunThatIsOver(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*releaseLabelEnv){
		"discarded": func(e *releaseLabelEnv) {
			if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
				t.Fatal(err)
			}
		},
		"ended": func(e *releaseLabelEnv) {
			e.to.Closed = map[int]bool{900: true}
			e.passes()
			if e.events(EventRefineClosed) != 1 {
				t.Fatal("the run did not end")
			}
		},
		// The label is worked before the close is seen.
		"just closed": func(e *releaseLabelEnv) { e.to.Closed = map[int]bool{900: true} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := labelShown(t, nil, 1)
			end(e)
			e.to.Log = nil
			e.set(77, nil)
			e.passes()
			e.to.Log = slices.DeleteFunc(e.to.Log, func(w string) bool { return w == "unlabel #1 "+config.DefaultRefineLabel })
			e.nothing("the refine run of this collecting issue is over")
		})
	}
	t.Run("discarded after it was judged", func(t *testing.T) {
		t.Parallel()
		e := labelShown(t, nil, 1)
		e.set(77, nil)
		e.judge()
		if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
			t.Fatal(err)
		}
		e.passes()
		e.nothing("is over")
	})
	t.Run("discarded during the release", func(t *testing.T) {
		t.Parallel()
		e := labelShown(t, nil, 1, 2)
		e.set(77, nil)
		e.judge()
		e.to.Fail = func() error {
			if slices.Contains(e.to.Log, "unlabel #1 "+config.DefaultRefineLabel) {
				return errors.New("down")
			}
			return nil
		}
		if err := e.refiner().releaseRefines(e.ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
			t.Fatal(err)
		}
		e.to.Fail = nil
		e.passes()
		if e.releasedOf(1) != 1 || e.releasedOf(2) != 0 || e.on.event != 0 || len(e.on.said) != 1 ||
			!strings.Contains(e.on.said[0], "did not release every issue") {
			t.Errorf("writes %q, label event %d, comments %q", e.to.Log, e.on.event, e.on.said)
		}
	})
}

func TestTheLabelThatIsSwitchedOffDoesNothingOnACollectingIssue(t *testing.T) {
	t.Parallel()
	e := labelShown(t, nil, 1)
	e.labelOff = true
	e.set(77, nil)
	e.passes()
	if len(e.to.Log) != 0 || e.on.event != 77 || len(e.on.said) != 0 || e.events(EventAcceptedJudged) != 0 {
		t.Errorf("writes %q, label event %d, comments %q", e.to.Log, e.on.event, e.on.said)
	}
	if strings.Contains(e.body(), acceptedName) || !strings.Contains(e.body(), "`/release all`") {
		t.Errorf("the body names the label:\n%s", e.body())
	}
	// It does not hold back the end either.
	e.answer(1, "/release all")
	e.passes()
	if !e.to.Closed[900] || e.events(EventRefineClosed) != 1 {
		t.Error("the run did not end")
	}

	// Switched off after it was judged, and before the release began.
	e = labelShown(t, nil, 1)
	e.set(77, nil)
	e.judge()
	e.labelOff = true
	e.passes()
	if len(e.to.Log) != 0 || e.events(EventAcceptedJudged) != 1 {
		t.Errorf("writes %q", e.to.Log)
	}
}

func TestALabelThatIsNotHandledHoldsBackTheClose(t *testing.T) {
	t.Parallel()
	for name, judged := range map[string]bool{"recorded": false, "judged": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := labelShown(t, nil, 1)
			e.set(77, nil)
			if judged {
				e.judge()
			}
			// Off, so that the label waits.
			e.repoOff = true
			i := e.issue(1)
			i.Body = "mine"
			e.to.Issues[1] = i
			e.passes()
			contains(t, e.body(), "not written: "+refineChanged)
			if e.to.Closed[900] || e.events(EventRefineClosed) != 0 || e.on.event != 77 {
				t.Fatal("the run ended")
			}
			e.repoOff = false
			e.passes()
			if !e.to.Closed[900] || e.events(EventRefineClosed) != 1 || e.on.event != 0 {
				t.Errorf("closed %v, label event %d", e.to.Closed, e.on.event)
			}
		})
	}
}

// A line and the label ask for the same versions, and the one that came later
// is seen after a stop within the release of the other.
func TestAReleaseLineAndTheLabelReleaseEachIssueOnce(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"line first", "label first", "label first and judged last"} {
		t.Run(first, func(t *testing.T) {
			t.Parallel()
			e := labelShown(t, nil, 1, 2)
			// The mark of #1 is written, and the stop is before its record.
			stop := func() {
				e.to.Fail = func() error {
					if slices.Contains(e.to.Log, "mark #1") {
						return errors.New("down")
					}
					return nil
				}
			}
			switch first {
			case "line first":
				stop()
				e.answer(1, "/release all")
				e.set(77, nil)
			case "label first and judged last":
				// Off, so that the line begins although the label is older.
				e.labelOff = true
				e.set(77, nil)
				stop()
				e.answer(1, "/release all")
				e.labelOff = false
				if err := e.acceptByLabel(); err != nil {
					t.Fatal(err)
				}
				if e.events(EventAcceptedJudged) != 1 {
					t.Fatal("the label is not judged")
				}
			default:
				e.set(77, nil)
				e.judge()
				stop()
				if err := e.refiner().releaseRefines(e.ctx); err != nil {
					t.Fatal(err)
				}
				e.answer(1, "/release all")
			}
			if e.releasedOf(1) != 1 || e.events(EventRefineReleased) != 0 || e.events(EventRefineReleaseAsked) != 1 {
				t.Fatal("not within the release of #1")
			}
			e.to.Fail = nil
			e.revive()
			e.passes()
			if e.releasedOf(1) != 1 || e.releasedOf(2) != 1 || e.events(events.IssueReleaseMarked) != 2 ||
				e.on.event != 0 || !e.to.Closed[900] {
				t.Errorf("writes %q, label event %d", e.to.Log, e.on.event)
			}
		})
	}
}

// labelOutcome is what a release by the label leaves behind.
func (e *releaseLabelEnv) labelOutcome() string {
	log := slices.Sorted(slices.Values(e.to.Log))
	return fmt.Sprintf("%q %q %q event %d asked %d answered %d released %d marked %d closed %d", log, e.to.Comments[900], e.on.said, e.on.event,
		e.events(EventRefineReleaseAsked), e.events(EventRefineReleaseAnswered), e.events(events.IssueReleased),
		e.events(events.IssueReleaseMarked), e.events(EventAcceptedClosed))
}

func TestASettingOfTheLabelReleasesOnceAfterAStop(t *testing.T) {
	t.Parallel()
	shown := func(t *testing.T) *releaseLabelEnv {
		return labelShown(t, func(n int, r *protocol.Refinement) {
			splitSecond(n, r)
			if n == 3 {
				asking("Which port?")(n, r)
			}
		}, 1, 2, 3)
	}
	whole := shown(t)
	before := whole.to.Writes
	whole.set(77, nil)
	whole.passes()
	writes, want := whole.to.Writes-before, whole.labelOutcome()
	if whole.releasedOf(1) != 1 || whole.releasedOf(2) != 1 || writes < 10 {
		t.Fatalf("%d writes: %s", writes, want)
	}
	for k := range writes {
		t.Run(fmt.Sprintf("write %d", k), func(t *testing.T) {
			t.Parallel()
			e := shown(t)
			at := e.to.Writes
			e.to.Fail = func() error {
				if e.to.Writes >= at+k {
					return errors.New("down")
				}
				return nil
			}
			e.set(77, nil)
			for range 4 {
				_ = e.reactor.ProcessAll(e.ctx)
			}
			if e.to.Writes != at+k {
				t.Fatalf("stopped after %d writes", e.to.Writes-at)
			}
			e.to.Fail = nil
			e.revive()
			e.passes()
			if got := e.labelOutcome(); got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
	for _, typ := range []string{EventAcceptedJudged, EventRefineReleaseAsked, EventRefineSplitPlanned, EventRefinePartCreated,
		events.IssueReleased, events.IssueReleaseMarked, EventRefineReleased, EventRefineReleaseAnswered, EventAcceptedClosed} {
		t.Run("record "+typ, func(t *testing.T) {
			t.Parallel()
			e := shown(t)
			exec := func(query string) {
				if _, err := e.pool.Exec(e.ctx, query); err != nil {
					t.Fatal(err)
				}
			}
			exec(`CREATE FUNCTION stop() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'stop'; END $$`)
			exec(`CREATE TRIGGER stop BEFORE INSERT ON events FOR EACH ROW WHEN (NEW.type = '` + typ + `') EXECUTE FUNCTION stop()`)
			e.set(77, nil)
			for range 4 {
				_ = e.reactor.ProcessAll(e.ctx)
			}
			if e.events(typ) != 0 {
				t.Fatal("nothing was stopped")
			}
			exec(`DROP TRIGGER stop ON events`)
			e.revive()
			e.passes()
			if got := e.labelOutcome(); got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

// A person took the refinement label off: the log still knows the issue.
func TestACollectingIssueWithoutItsLabelIsStillNotAccepted(t *testing.T) {
	t.Parallel()
	e := labelShown(t, nil, 1)
	e.to.Closed = map[int]bool{900: true}
	e.passes()
	p := events.AcceptedLabel{Repo: repo, Issue: 900, Label: acceptedName, LabelEvent: 77, At: e.clock.Now(), By: "a",
		ByKind: events.SetByPerson, WriteAccess: true}
	collecting, out, err := collectingLabel{store: e.store, reads: &refineReads{}}.judge(e.ctx, p, github.RefineIssue{Number: 900, State: "open", Labels: []string{acceptedName}}, true)
	if err != nil || !collecting || out == nil || out.Reason != flow.WhyRunOver {
		t.Errorf("%t %+v %v", collecting, out, err)
	}
}

// The label can be switched on or renamed while the issue is open.
func TestTheNoteOnTheLabelMovesNoQuestionOutOfTheBody(t *testing.T) {
	t.Parallel()
	run := &refineRun{repo: repo, number: 1}
	var entries []refineEntry
	for n := 1; n <= 200; n++ {
		r := &protocol.Refinement{}
		asking("q", "q", "q")(n, r)
		run.issues = append(run.issues, RefineTaken{Number: n})
		entries = append(entries, refineEntry{number: n, first: r, result: r, now: events.RefinedIssue{Open: true}})
	}
	var first []string
	for _, label := range []string{"", acceptedName, strings.Repeat("x", 50)} {
		body, _, more := refinementBody("<!-- m -->", run, entries, refineShown{versions: map[int]refineShowRecord{}}, label)
		if first == nil {
			first = more
		}
		// A body without a question has none that could move.
		if !strings.Contains(body, "**Question 1**") || len(more) == 0 || !slices.Equal(first, more) || length(body) > githubLimit {
			t.Errorf("%q: %d comments, %d characters", label, len(more), length(body))
		}
	}
}

// The routine accept waits on a closed collecting issue for the end of its run,
// so the routine refine reads it at once and not after the time between reads.
func TestTheLabelOnAClosedCollectingIssueHasItsRunReadAtOnce(t *testing.T) {
	t.Parallel()
	e := labelShown(t, nil, 1)
	e.react()
	e.to.Closed = map[int]bool{900: true}
	e.react()
	if e.events(EventRefineClosed) != 0 {
		t.Fatal("the run was read again before its time")
	}
	e.set(77, nil)
	e.react()
	if e.events(EventRefineClosed) != 1 {
		t.Error("the run has not ended")
	}
}
