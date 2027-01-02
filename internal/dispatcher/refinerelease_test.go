package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// releaseRepos are the repositories of the reaction loop with the labels a
// release takes off.
type releaseRepos struct {
	ReactorRepositories
	label  string
	clears []string
}

func (r releaseRepos) RefineLabels(string) (string, []string) {
	return r.label, r.clears
}

// releasing makes the reaction loop of a run write releases.
func (e *shownEnv) releasing(clears ...string) {
	e.releasingAs(config.DefaultRefineLabel, clears...)
}

// releasingAs is releasing with a refine label of the repository.
func (e *shownEnv) releasingAs(label string, clears ...string) {
	e.marks, e.clears = e.to, clears
	e.reactor.issueReleases.marks = e.to
	fixed := e.reactor.repositories.current
	e.reactor.repositories.current = func() ReactorRepositories { return releaseRepos{fixed(), label, clears} }
}

// releaseShown is a shown run over the numbers, whose issues have the refine
// label and whose collecting issue takes releases.
func releaseShown(t *testing.T, change func(int, *protocol.Refinement), numbers ...int) *shownEnv {
	t.Helper()
	e := newShownEnv(t, numbers...)
	for _, n := range numbers {
		i := e.to.Issues[n]
		i.Labels = []string{"pbi", config.DefaultRefineLabel}
		e.to.Issues[n] = i
	}
	e.releasing()
	for range numbers {
		e.finishNext(change)
	}
	e.body()
	return e
}

func (e *shownEnv) issue(n int) events.RefinedIssue { return e.to.Issues[n] }

func (e *shownEnv) written(n int) bool { return e.issue(n).Body == refinedBody }

func (e *shownEnv) closeReason() string {
	e.t.Helper()
	var p refineRecord
	if err := json.Unmarshal(e.closedPayload(), &p); err != nil {
		e.t.Fatal(err)
	}
	return p.Outcome
}

func TestOnlyALineOfItsOwnReleases(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text    string
		all     bool
		numbers []int
	}{
		"all":                              {"/release all", true, nil},
		"numbers":                          {"thanks\r\n/release #12 #14\r\n", false, []int{12, 14}},
		"two lines":                        {"/release #1\n\n  /release #2 #1", false, []int{1, 2}},
		"after a quote":                    {"> /release all\n\n/release #3", false, []int{3}},
		"after a fence":                    {"```\n/release all\n```\n/release #3", false, []int{3}},
		"after a comment":                  {"<!--\n/release all\n-->\n/release #3", false, []int{3}},
		"after inline ticks":               {"```x```\n/release #3", false, []int{3}},
		"after a list fence":               {"- ```\n  x\n  ```\n/release #3", false, []int{3}},
		"after a list that ends a fence":   {"- ```\n  x\n\n/release #3", false, []int{3}},
		"after a blockquote":               {"<blockquote>\nsaid\n</blockquote>\n/release #3", false, []int{3}},
		"after inline code":                {"`a` and ``b`c``\n/release #3", false, []int{3}},
		"after an escaped tick":            {"a \\` b\n/release #3", false, []int{3}},
		"indented fence end":               {"```\n    ```\n/release all\n```", false, nil},
		"indented fence start":             {"    ```\nx\n\n```\n/release all\n```", false, nil},
		"indented end in a list":           {"- ```\n      ```\n  /release all\n  ```", false, nil},
		"fence that ends a list":           {"- ```\n  x\n```\n/release all\n```", false, nil},
		"below a quote in a list":          {"- > said\n/release all", false, nil},
		"below a quote in a numbered list": {"1. - > said\n/release all", false, nil},
		"blockquote":                       {"<blockquote>\n/release all\n</blockquote>", false, nil},
		"nested blockquote":                {"<blockquote>\n<blockquote>x</blockquote>\n\n/release all\n</blockquote>", false, nil},
		"code over lines":                  {"`a\n/release all\nb`", false, nil},
		"code over lines after an escape":  {"\\``a\n/release all\nb`", false, nil},
		"code that ends in a backslash":    {"`a\\` `b\n/release all\nc`", false, nil},
		"quote":                            {"> /release all", false, nil},
		"nested quote":                     {">> /release all", false, nil},
		"below a quote":                    {"> said\n/release all", false, nil},
		"fence":                            {"```\n/release all\n```", false, nil},
		"tilde fence":                      {"~~~text\n/release all\n~~~", false, nil},
		"longer fence":                     {"````\n```\n/release all\n````", false, nil},
		"open fence":                       {"```\n/release all", false, nil},
		"fence in a list":                  {"- ```\n  /release all\n  ```", false, nil},
		"indented code":                    {"x\n\n    /release all", false, nil},
		"tab code":                         {"\t/release all", false, nil},
		"hidden in a comment":              {"<!--\n/release all\n-->", false, nil},
		"pre":                              {"<pre>\n/release all\n</pre>", false, nil},
		"within a sentence":                {"then /release all", false, nil},
		"with words after it":              {"/release all of them", false, nil},
		"without an argument":              {"/release", false, nil},
		"a number without a hash":          {"/release 12", false, nil},
		"in inline code":                   {"`/release all`", false, nil},
	} {
		all, numbers := releaseAsked(c.text)
		if all != c.all || !slices.Equal(numbers, c.numbers) {
			t.Errorf("%s: %v %v", name, all, numbers)
		}
	}
}

func TestAQuoteACodeBlockAndAnEditedCommentReleaseNothing(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, nil, 1)
	writes := e.to.Writes
	e.answer(1, "> /release all")
	e.answer(2, "```\n/release all\n```")
	data, err := json.Marshal(events.RefineComment{Repo: repo, Issue: 900, ID: 3, Author: "a", Text: "/release all",
		At: e.clock.Now(), Edited: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: events.SourceGitHub,
		Key: events.RefineCommentKey(repo, 900, 3), Type: events.RefineCommented, Payload: data}); err != nil {
		t.Fatal(err)
	}
	e.react()
	if e.written(1) || e.to.Writes != writes || e.events(EventRefineReleaseAsked) != 0 {
		t.Errorf("released: %d writes", e.to.Writes-writes)
	}
}

func TestAReleaseWritesTextBlockersReleaseAndLabelsInOrder(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, func(_ int, r *protocol.Refinement) { r.Blockers = []string{"#7", "#8"} }, 1, 2)
	e.to.Blockers = map[int][]string{1: {"#7", "#9"}}
	e.answer(1, "/release #1")
	want := []string{"blocker #1 #8", "text #1", "accept #1", "mark #1", "unlabel #1 partition:refine"}
	if !slices.Equal(e.to.Log, want) {
		t.Errorf("writes %q", e.to.Log)
	}
	i := e.issue(1)
	if i.Title != "t" || i.Body != refinedBody || !slices.Equal(i.Labels, []string{"pbi", "ready"}) ||
		!slices.Equal(e.to.Blockers[1], []string{"#7", "#9", "#8"}) {
		t.Errorf("%+v, %q", i, e.to.Blockers[1])
	}
	if e.written(2) || e.to.Closed[900] {
		t.Error("more than asked for")
	}
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 | released |", "| #2 | changed | S | 1 | 0 |  |")
	if got := e.comments(); strings.Contains(got, "**Release**") {
		t.Errorf("a comment with nothing to say:\n%s", got)
	}
	if e.events(EventRefineReleaseAsked) != 1 || e.events(events.IssueReleaseMarked) != 1 {
		t.Error("no record")
	}
	// The record names the GitHub login of who commented, not a user.
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'by_kind' = $2`,
		events.IssueReleased, events.ByGitHub); n != 1 {
		t.Errorf("%d records of a GitHub login", n)
	}
}

func TestAFineIssueIsReleasedWithItsTextUnchangedAndTheRunEnds(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	e.to.Issues[1] = events.RefinedIssue{Title: "t1", Body: refinedBody, Open: true, Labels: []string{config.DefaultRefineLabel}}
	e.releasing()
	e.finishNext(func(_ int, r *protocol.Refinement) {
		r.Verdict, r.Title, r.Body = protocol.RefinementFine, "t1", refinedBody
		r.TextSHA256 = protocol.TextSHA256(r.Title, r.Body)
	})
	e.answer(1, "/release all")
	want := []string{"accept #1", "mark #1", "unlabel #1 partition:refine"}
	if !slices.Equal(e.to.Log, want) || e.issue(1).Title != "t1" {
		t.Errorf("writes %q", e.to.Log)
	}
	contains(t, e.body(), "| #1 | fine | S | 1 | 0 | released |")
	if !e.to.Closed[900] || e.closeReason() != "released" {
		t.Error("the run did not end")
	}
	writes := e.to.Writes
	e.restart()
	e.answer(2, "/release all")
	if e.to.Writes != writes {
		t.Errorf("%d writes after the end", e.to.Writes-writes)
	}
}

// foundClosed is the result of a task that found its issue closed.
func foundClosed(number int, r *protocol.Refinement) {
	r.Verdict, r.Title, r.Body = protocol.RefinementClosed, "t"+strconv.Itoa(number), "b"
	r.TextSHA256 = protocol.TextSHA256(r.Title, r.Body)
}

// The issue may be open again when the release comes, with a text nobody
// checked. It also does not keep the run open.
func TestAnIssueItsTaskFoundClosedIsNotReleasedAndDoesNotKeepTheRunOpen(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, func(n int, r *protocol.Refinement) {
		if n == 1 {
			foundClosed(n, r)
		}
	}, 1, 2)
	if strings.Contains(e.body(), "| #1 |") {
		t.Error("an issue that waits for no one is listed")
	}
	e.answer(1, "/release #1")
	contains(t, e.comments(), "#1 is not released: the collecting issue does not list it.")
	if len(e.to.Log) != 0 {
		t.Errorf("writes %q", e.to.Log)
	}
	e.answer(2, "/release #2")
	if !e.to.Closed[900] || e.closeReason() != "released" {
		t.Error("the run did not end")
	}
}

func TestARunWhoseIssuesWereClosedOrFailedEndsByItself(t *testing.T) {
	t.Parallel()
	for name, failing := range map[string]bool{"all closed": false, "closed and failed": true} {
		t.Run(name, func(t *testing.T) {
			e := newShownEnv(t, 1, 2)
			e.finishNext(foundClosed)
			if failing {
				for e.events(EventRefineClosed) == 0 {
					e.fail(e.take(), "no luck")
					e.ended()
				}
			} else {
				e.finishNext(foundClosed)
			}
			var p refineRecord
			if err := json.Unmarshal(e.closedPayload(), &p); err != nil {
				t.Fatal(err)
			}
			if p.Outcome != "nothing_left" || p.Reasons[1] != "it was closed when its task read it" {
				t.Errorf("%+v", p)
			}
			if len(e.to.Created) != 0 || e.events(EventRefineReady) != 0 {
				t.Errorf("%d collecting issues", len(e.to.Created))
			}
		})
	}
}

// A reopened issue has the same text, which no task has refined.
func TestAnIssueItsTaskFoundClosedIsTakenAgain(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	e.finishNext(foundClosed)
	if done := e.start(); done.Run != 2 || !slices.Equal(done.Taken, []int{1}) {
		t.Fatalf("%+v", done)
	}
}

func TestWhatCannotBeReleasedIsNamedWithItsReason(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, func(n int, r *protocol.Refinement) {
		switch n {
		case 1:
			asking("Which port?")(n, r)
		}
	}, 1, 2, 3, 4, 5)
	gone := e.issue(4)
	gone.Open = false
	e.to.Issues[4] = gone
	e.answer(1, "/release #1 #4 #6")
	contains(t, e.comments(), "#1 is not released: it has an open question.",
		"#4 is not released: it is closed.",
		"#6 is not released: it is not an issue of the run.")
	if len(e.to.Log) != 0 {
		t.Errorf("writes %q", e.to.Log)
	}
	e.answer(2, "/release #3")
	e.answer(3, "/release #3")
	contains(t, e.comments(), "#3 is not released: it is released already.")
}

func TestANewerVersionThanTheOneShownIsNotReleased(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, nil, 1, 2)
	before := e.clock.Now()
	// The answers make version 2 of #1.
	e.clock.Advance(1)
	e.answer(1, "#1 should say more")
	e.wait()
	e.work(protocol.RefinementAnswers{Issues: []protocol.AnsweredIssue{text(1, refinedBody+"\nMore.")}})
	contains(t, e.body(), "| #1 | changed | S | 2 |")
	// A comment written before version 2 was shown, read after it.
	data, err := json.Marshal(events.RefineComment{Repo: repo, Issue: 900, ID: 2, Author: "a", Text: "/release #1 #2", At: before})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: events.SourceGitHub,
		Key: events.RefineCommentKey(repo, 900, 2), Type: events.RefineCommented, Payload: data}); err != nil {
		t.Fatal(err)
	}
	e.react()
	contains(t, e.comments(), "#1 is not released: there is a newer version than the one shown")
	if e.issue(1).Body != "b" || !e.written(2) {
		t.Errorf("#1 %q, #2 %q", e.issue(1).Body, e.issue(2).Body)
	}
	// Written now, it releases version 2.
	e.answer(3, "/release #1")
	if !strings.Contains(e.issue(1).Body, "More.") {
		t.Errorf("%q", e.issue(1).Body)
	}
}

func TestAnIssueWithAnotherTitleOrTextIsNotOverwritten(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, nil, 1, 2, 3)
	for n, change := range map[int]func(*events.RefinedIssue){
		1: func(i *events.RefinedIssue) { i.Title = "mine" },
		2: func(i *events.RefinedIssue) { i.Body = "mine" },
	} {
		i := e.issue(n)
		change(&i)
		e.to.Issues[n] = i
	}
	e.answer(1, "/release all")
	contains(t, e.comments(), "#1 is not released: its title or text is not the one its version was made from.",
		"#2 is not released: its title or text is not the one")
	if e.issue(1).Title != "mine" || e.issue(2).Body != "mine" || !e.written(3) || !e.to.Closed[900] {
		t.Errorf("%+v, %+v", e.issue(1), e.issue(2))
	}
	for _, w := range e.to.Log {
		if strings.Contains(w, "#1") || strings.Contains(w, "#2") {
			t.Errorf("wrote %q", w)
		}
	}
}

func TestAnInteractiveIssueGetsNoAcceptLabelAndOtherLabelsComeOff(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, nil, 1, 2)
	e.releasing("needs-refinement")
	for n, extra := range map[int][]string{1: {"interactive", "needs-refinement"}, 2: {"Needs-Refinement"}} {
		i := e.issue(n)
		i.Labels = append(i.Labels, extra...)
		e.to.Issues[n] = i
	}
	e.answer(1, "/release all")
	if !e.written(1) || !slices.Contains(e.to.Log, "mark #1") || slices.Contains(e.to.Log, "accept #1") {
		t.Errorf("writes %q", e.to.Log)
	}
	if got := e.issue(1).Labels; !slices.Equal(got, []string{"pbi", "interactive"}) {
		t.Errorf("labels of #1 %q", got)
	}
	if got := e.issue(2).Labels; !slices.Equal(got, []string{"pbi", "ready"}) {
		t.Errorf("labels of #2 %q", got)
	}
	contains(t, e.comments(), "#1 is released and will not start while it has the label `interactive`.")
	if strings.Contains(e.comments(), "#2 is released") {
		t.Error(e.comments())
	}
}

// needs-refinement is a default skip label; as the refine label or one of the
// labels a release takes off it does not stay on the released issue.
func TestAReleaseOfAnIssueWithNeedsRefinementEndsInAnAcceptance(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		label  string
		clears []string
		labels []string
	}{
		"the refine label":     {label: "needs-refinement", labels: []string{"pbi", "needs-refinement"}},
		"a label it takes off": {label: config.DefaultRefineLabel, clears: []string{"needs-refinement"}, labels: []string{"pbi", config.DefaultRefineLabel, "needs-refinement"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newShownEnv(t, 1)
			i := e.to.Issues[1]
			i.Labels = c.labels
			e.to.Issues[1] = i
			e.releasingAs(c.label, c.clears...)
			e.finishNext(nil)
			e.body()
			e.answer(1, "/release all")
			if !slices.Contains(e.to.Log, "accept #1") || !slices.Equal(e.issue(1).Labels, []string{"pbi", "ready"}) {
				t.Errorf("writes %q, labels %q", e.to.Log, e.issue(1).Labels)
			}
			if got := e.comments(); strings.Contains(got, "will not start") {
				t.Error(got)
			}
		})
	}
}

func TestAnInterruptedReleaseIsFinishedAndWritesNothingTwice(t *testing.T) {
	t.Parallel()
	change := func(_ int, r *protocol.Refinement) { r.Blockers = []string{"#8"} }
	setUp := func() (*shownEnv, int) {
		e := releaseShown(t, change, 1)
		i := e.issue(1)
		i.Labels = append(i.Labels, "needs-decision")
		e.to.Issues[1] = i
		e.to.Issues[2] = events.RefinedIssue{}
		e.releasing("needs-decision")
		return e, e.to.Writes
	}
	e, before := setUp()
	e.answer(1, "/release all")
	total, log := e.to.Writes-before, slices.Clone(e.to.Log)
	if total < 7 || !e.to.Closed[900] {
		t.Fatalf("%d writes: %q", total, log)
	}
	for k := range total {
		t.Run("stop before write "+strconv.Itoa(k+1), func(t *testing.T) {
			e, before := setUp()
			e.to.Fail = func() error {
				if e.to.Writes-before == k {
					return errors.New("down")
				}
				return nil
			}
			e.answer(1, "/release all")
			e.to.Fail = nil
			e.restart()
			for range 3 {
				e.clock.Advance(closeRetryMax)
				e.react()
			}
			if e.to.Writes-before != total || fmt.Sprint(e.to.Log) != fmt.Sprint(log) || !e.to.Closed[900] {
				t.Errorf("%d writes, want %d: %q", e.to.Writes-before, total, e.to.Log)
			}
		})
	}
}

func TestACollectingIssueThatAPersonClosedDiscardsWhatIsLeft(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, nil, 1, 2, 3)
	e.answer(1, "/release #1")
	writes := len(e.to.Log)
	e.to.Closed = map[int]bool{900: true}
	// A release of a closed collecting issue releases nothing.
	e.answer(2, "/release all")
	e.clock.Advance(refineStates)
	e.react()
	want := []string{"unlabel #2 partition:refine", "unlabel #3 partition:refine"}
	if !slices.Equal(e.to.Log[writes:], want) {
		t.Errorf("writes %q", e.to.Log[writes:])
	}
	if e.issue(2).Body != "b" || e.issue(3).Title != "t3" || e.closeReason() != "discarded" {
		t.Errorf("%+v, %s", e.issue(2), e.closeReason())
	}
}

func TestAVersionThatAnswersMadeForAFailedIssueCountsOnlyOnceShown(t *testing.T) {
	t.Parallel()
	at := func(second int) time.Time { return time.Date(2026, 12, 25, 10, 0, second, 0, time.UTC) }
	log := refineShown{
		shown:    []refineShowRecord{{At: at(1), position: 1}, {At: at(3), position: 2, Rounds: 1}},
		answered: []refineAnswered{{Round: 1, Versions: []refineShowRecord{{Issue: 1, Version: 1}}}},
	}
	comment := func(second int) releaseComment {
		return releaseComment{RefineComment: events.RefineComment{At: at(second)}, position: 3}
	}
	for name, c := range map[string]struct {
		second int
		first  bool
		want   int
	}{
		"before anything was shown":     {0, true, 0},
		"a first version":               {2, true, 1},
		"failed, its version not shown": {2, false, 0},
		"failed, its version shown":     {4, false, 1},
	} {
		if got := shownVersion(log, 1, c.first, comment(c.second)); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// A result of an earlier version may hold more parts than are allowed now.
func TestASplitWithTooManyPartsIsNotReleased(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	result := &protocol.Refinement{Parts: make([]protocol.RefinementPart, protocol.MaxRefinementParts+1)}
	log := refineShown{shown: []refineShowRecord{{At: at, position: 1}}}
	got := planRelease(&refineRun{repo: repo, number: 1}, log, []refineEntry{{number: 1, first: result, result: result}},
		releaseComment{RefineComment: events.RefineComment{At: at}, position: 2, numbers: []int{1}})
	if len(got.Issues) != 0 || len(got.Refused) != 1 || got.Refused[0].Reason != "its split has more than 6 parts" {
		t.Errorf("%+v", got)
	}
}
