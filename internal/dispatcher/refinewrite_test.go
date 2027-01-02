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

// directRepos are the repositories of the reaction loop with the settings of the
// direct writes.
type directRepos struct {
	ReactorRepositories
	set *directSettings
}

type directSettings struct{ write, split, off bool }

func (r directRepos) RefineWrites(string) (bool, bool) {
	return r.set.write, r.set.write && r.set.split
}
func (r directRepos) Accepting(string) bool { return !r.set.off }

// directEnv is a run over issues that have the refine label, needs-refinement
// and others, whose clear versions are written directly.
type directEnv struct {
	*shownEnv
	set *directSettings
}

func newDirectEnv(t *testing.T, numbers ...int) *directEnv {
	t.Helper()
	e := &directEnv{shownEnv: newShownEnv(t, numbers...), set: &directSettings{write: true, split: true}}
	for _, n := range numbers {
		e.change(n, func(i *events.RefinedIssue) {
			i.Labels = []string{"pbi", config.DefaultRefineLabel, "needs-refinement", "interactive", "needs-decision"}
		})
	}
	for _, n := range []int{7, 8, 9, 20, 30} {
		e.to.Issues[n] = events.RefinedIssue{Title: "other", Open: true}
	}
	e.direct()
	return e
}

// direct gives the reaction loop the settings; needs-decision is a label of
// --refine-clears.
func (e *directEnv) direct() {
	e.releasing("needs-decision")
	with := e.reactor.repositories.current
	e.reactor.repositories.current = func() ReactorRepositories { return directRepos{with(), e.set} }
}

// again is a restart of the dispatcher, with a pass for each wait.
func (e *directEnv) again() {
	e.t.Helper()
	marks := e.marks
	e.marks = nil
	r, err := NewReactor(ReactorOptions{Store: e.store, Route: e.reactor.route, Tracker: e.tracker, CodeHost: e.host,
		Now: e.clock.Now, TaskPolicy: configured, Refinements: e.to, Marks: marks}, RoutineOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
	e.direct()
	e.later()
}

// listedBefore gives the run a collecting issue that was written before only
// the issues that wait were listed: it lists all of them and ends as then.
func (e *shownEnv) listedBefore() {
	e.t.Helper()
	runs, err := refineRuns(e.ctx, e.store)
	if err != nil {
		e.t.Fatal(err)
	}
	e.to.Created = []events.NewProposal{{Body: refinementMark(runs[0])}}
	data, err := json.Marshal(refineShowRecord{Repo: repo, Run: 1, Collecting: 900})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: store.SourceDispatcher,
		Key: runs[0].key("refine-listed"), Type: EventRefineListed, Payload: data}); err != nil {
		e.t.Fatal(err)
	}
}

// endedAs fails when the run has not ended with the outcome.
func (e *shownEnv) endedAs(outcome string) {
	e.t.Helper()
	if got := e.closeReason(); got != outcome {
		e.t.Errorf("ended as %q, want %q", got, outcome)
	}
}

// later is a pass for each wait.
func (e *directEnv) later() {
	e.t.Helper()
	for range 3 {
		e.clock.Advance(closeRetryMax)
		e.react()
	}
}

func (e *directEnv) change(n int, change func(*events.RefinedIssue)) {
	i := e.to.Issues[n]
	change(&i)
	e.to.Issues[n] = i
}

func (e *directEnv) records(typ string) []refineWriteRecord {
	e.t.Helper()
	all, err := e.store.RepoEventsSince(e.ctx, store.SourceDispatcher, typ, time.Time{})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []refineWriteRecord
	for _, ev := range all {
		var p refineWriteRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// nothingAccepted fails when a release was recorded or an issue accepted.
func (e *directEnv) nothingAccepted() {
	e.t.Helper()
	if n := e.events(events.IssueReleased); n != 0 {
		e.t.Errorf("%d releases", n)
	}
	for _, w := range e.to.Log {
		if strings.HasPrefix(w, "mark ") || strings.HasPrefix(w, "accept ") {
			e.t.Errorf("wrote %q", w)
		}
	}
}

func blocked(_ int, r *protocol.Refinement) { r.Blockers = []string{"#7", "#8"} }

func TestAClearVersionIsWrittenAndNotAccepted(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2)
	e.to.Blockers = map[int][]string{1: {"#7", "#9"}}
	// The task of #2 still runs.
	e.finishNext(blocked)
	want := []string{"blocker #1 #8", "text #1", "unlabel #1 partition:refine", "unlabel #1 needs-refinement", "unlabel #1 needs-decision"}
	if !slices.Equal(e.to.Log, want) {
		t.Errorf("writes %q", e.to.Log)
	}
	i := e.issue(1)
	if i.Title != "t" || i.Body != refinedBody || !slices.Equal(i.Labels, []string{"pbi", "interactive"}) ||
		!slices.Equal(e.to.Blockers[1], []string{"#7", "#9", "#8"}) {
		t.Errorf("%+v, %q", i, e.to.Blockers[1])
	}
	e.nothingAccepted()
	contains(t, e.show(), "#1  done: changed (", "), written\n")

	plan, done := e.records(EventRefineWritePlanned), e.records(EventRefineWritten)
	if len(plan) != 1 || *plan[0].Before != (refineText{"t1", "b"}) || *plan[0].After != (refineText{"t", refinedBody}) {
		t.Errorf("planned %+v", plan)
	}
	if len(done) != 1 || done[0].Issue != 1 || done[0].Reason != "" {
		t.Errorf("done %+v", done)
	}

	// The collecting issue lists only the one that asks.
	e.finishNext(asking("Which port?"))
	contains(t, e.body(), "| #2 | questions | S | 1 | 1 |  |")
	if strings.Contains(e.body(), "| #1 |") || e.written(2) || len(e.to.Log) != len(want) {
		t.Errorf("writes %q:\n%s", e.to.Log, e.body())
	}
}

func TestAFineIssueKeepsItsTextAndLosesTheLabels(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1)
	e.change(1, func(i *events.RefinedIssue) { i.Body = refinedBody })
	e.finishNext(func(_ int, r *protocol.Refinement) {
		r.Verdict, r.Title, r.Body, r.Blockers = protocol.RefinementFine, "t1", refinedBody, []string{"#7"}
		r.TextSHA256 = protocol.TextSHA256(r.Title, r.Body)
	})
	want := []string{"blocker #1 #7", "unlabel #1 partition:refine", "unlabel #1 needs-refinement", "unlabel #1 needs-decision"}
	if !slices.Equal(e.to.Log, want) || e.issue(1).Title != "t1" || e.issue(1).Body != refinedBody {
		t.Errorf("writes %q, %+v", e.to.Log, e.issue(1))
	}
	e.nothingAccepted()
	e.endedAs(refineAllWritten)
}

func TestWhatIsNotClearOrNotOfARunIsNotWritten(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func(*directEnv){
		"a question": func(e *directEnv) { e.finishNext(asking("Which port?")) },
		"closed":     func(e *directEnv) { e.finishNext(foundClosed) },
		"failed": func(e *directEnv) {
			for e.events(EventRefineClosed) == 0 {
				e.fail(e.take(), "no luck")
				e.ended()
			}
		},
		"discarded": func(e *directEnv) {
			job := e.take()
			if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
				e.t.Fatal(err)
			}
			e.finish(job, refinement(e.t, 1, "b"))
			e.react()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1)
			run(e)
			e.later()
			if len(e.to.Log) != 0 || e.events(EventRefineWritePlanned)+e.events(EventRefineWritten) != 0 {
				t.Errorf("writes %q", e.to.Log)
			}
		})
	}
}

func TestATaskOutsideARunWritesNothing(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1)
	if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
		t.Fatal(err)
	}
	e.react()
	if _, _, err := StartTask(e.ctx, e.store, e.reactor.flows, TaskRequest{Kind: "refine", Repo: repo, Cause: "alone", Input: "#1"}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.finishNext(nil)
	if len(e.to.Log) != 0 {
		t.Errorf("writes %q", e.to.Log)
	}
}

func TestAnIssueThatMayNotBeWrittenKeepsItsLabelsAndIsNamed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*directEnv)
		reason string
	}{
		"text":     {func(e *directEnv) { e.change(1, func(i *events.RefinedIssue) { i.Body = "mine" }) }, "its title or text is not the one its version was made from"},
		"title":    {func(e *directEnv) { e.change(1, func(i *events.RefinedIssue) { i.Title = "mine" }) }, "its title or text is not the one its version was made from"},
		"closed":   {func(e *directEnv) { e.change(1, func(i *events.RefinedIssue) { i.Open = false }) }, "it is closed"},
		"gone":     {func(e *directEnv) { delete(e.to.Issues, 1) }, "the issue is gone"},
		"accepted": {func(e *directEnv) { e.change(1, func(i *events.RefinedIssue) { i.Labels = append(i.Labels, "Ready") }) }, "it is accepted"},
		"in work": {func(e *directEnv) {
			e.put(store.Item{Ref: store.ItemRef{Repo: repo, Number: 1, Kind: store.KindIssue}, FlowName: "default", FlowVersion: 1,
				Step: "implementing", Owner: "owner"})
		}, "it is in work"},
		"a refused blocker": {func(e *directEnv) {
			e.to.Fail = func() error { return events.Refused("GitHub refuses #8 as its blocker") }
		}, "GitHub refuses #8 as its blocker"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1, 2)
			c.change(e)
			before := e.issue(1)
			e.finishNext(blocked)
			e.to.Fail = nil
			if after := e.issue(1); len(e.to.Log) != 0 || fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("writes %q, %+v", e.to.Log, after)
			}
			contains(t, e.show(), "), not written: "+c.reason+"\n")
			e.finishNext(nil)
			contains(t, e.show(), "), not written: "+c.reason+"\n")
			if !e.written(2) || len(e.to.Created) != 0 {
				t.Errorf("writes %q", e.to.Log)
			}
			e.endedAs(refineAllWritten)
			e.nothingAccepted()
		})
	}
}

func TestARepositoryThatIsOffWritesOnceItIsOn(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1)
	job := e.take()
	e.set.off = true
	e.finish(job, refinement(t, 1, "b"))
	e.react()
	e.later()
	if len(e.to.Log) != 0 {
		t.Fatalf("writes %q", e.to.Log)
	}
	// The run stays open for the write, and no one is asked.
	if len(e.to.Created) != 0 || e.events(EventRefineClosed) != 0 {
		t.Fatal("the run did not wait")
	}
	e.set.off = false
	e.later()
	if !e.written(1) || len(e.to.Created) != 0 {
		t.Errorf("writes %q", e.to.Log)
	}
	e.nothingAccepted()
	e.endedAs(refineAllWritten)
}

func TestAVersionThatWaitsInACollectingIssueIsNotWrittenDirectly(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1)
	e.set.write = false
	e.finishNext(nil)
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 |  |")
	e.set.write = true
	e.again()
	if len(e.to.Log) != 0 {
		t.Errorf("writes %q", e.to.Log)
	}
	e.answer(1, "/release all")
	if !e.written(1) || !slices.Contains(e.to.Log, "mark #1") {
		t.Errorf("writes %q", e.to.Log)
	}
}

func TestTheSettingsHoldBackEveryVersionOrOnlyTheSplits(t *testing.T) {
	t.Parallel()
	split := func(n int, r *protocol.Refinement) {
		if n == 1 {
			threeParts(n, r)
		}
	}
	for name, c := range map[string]struct {
		set     directSettings
		want    []bool
		listed  []bool
		outcome string
	}{
		"both on":       {directSettings{write: true, split: true}, []bool{true, true}, []bool{false, false}, refineAllWritten},
		"splitting off": {directSettings{write: true}, []bool{false, true}, []bool{true, false}, refineAllReleased},
		"writing off":   {directSettings{split: true}, []bool{false, false}, []bool{true, true}, refineAllReleased},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1, 2)
			*e.set = c.set
			e.finishNext(split)
			e.finishNext(split)
			if got := []bool{e.written(1), e.written(2)}; !slices.Equal(got, c.want) {
				t.Errorf("written %v, want %v", got, c.want)
			}
			if !c.want[0] && len(e.to.Parts) != 0 {
				t.Errorf("parts %v", e.to.Parts)
			}
			if c.listed[0] {
				got := []bool{strings.Contains(e.body(), "| #1 |"), strings.Contains(e.body(), "| #2 |")}
				if !slices.Equal(got, c.listed) {
					t.Errorf("listed %v, want %v", got, c.listed)
				}
				e.answer(1, "/release all")
			}
			if !e.written(1) || !e.written(2) || len(e.to.Parts) != 2 {
				t.Errorf("not released: %q", e.to.Log)
			}
			e.endedAs(c.outcome)
		})
	}
}

var directSplitLog = []string{
	"text #1",
	"create #600 pbi,interactive", "create #601 pbi,interactive",
	"sub-issue #600 of " + repo + "#105", "sub-issue #601 of " + repo + "#105",
	"blocker #1 #7", "blocker #1 " + repo + "#30",
	"blocker #600 " + repo + "#1", "blocker #600 #8",
	"blocker #601 #9", "blocker #601 #7", "blocker #601 " + repo + "#30",
	"blocker #20 " + repo + "#600", "blocker #20 " + repo + "#601",
	"unlabel #1 partition:refine", "unlabel #1 needs-refinement", "unlabel #1 needs-decision",
}

func newDirectSplit(t *testing.T) *directEnv {
	t.Helper()
	e := newDirectEnv(t, 1)
	e.to.Links = map[int]events.SplitContext{1: linked}
	return e
}

func TestAClearSplitCreatesItsPartsAndAReleaseAcceptsThemAll(t *testing.T) {
	t.Parallel()
	e := newDirectSplit(t)
	e.listedBefore()
	e.finishNext(threeParts)
	if !slices.Equal(e.to.Log, directSplitLog) {
		t.Errorf("writes\n%s", strings.Join(e.to.Log, "\n"))
	}
	e.nothingAccepted()
	if done := e.records(EventRefineWritten); len(done) != 1 || !slices.Equal(done[0].Parts, []int{600, 601}) {
		t.Errorf("done %+v", done)
	}
	contains(t, e.show(), ", written; the issues of its other parts: #600, #601\n")
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 | written |")
	contains(t, e.comments(), "Split of #1 into 3 parts, which is written: part 1 into the issue, the other parts as #600, #601.",
		"```diff\n-t1\n+[PBI] one\n")

	// A person took a blocker off: the release only accepts.
	e.to.Blockers[600] = nil
	for _, n := range []int{1, 600, 601} {
		e.change(n, func(i *events.RefinedIssue) {
			i.Labels = slices.DeleteFunc(slices.Clone(i.Labels), func(l string) bool { return l == "interactive" })
		})
	}
	before := len(e.to.Log)
	e.answer(1, "/release #1")
	want := []string{"accept #600", "mark #600", "accept #601", "mark #601", "accept #1", "mark #1"}
	if !slices.Equal(e.to.Log[before:], want) || !slices.Equal(e.to.Parts, []int{600, 601}) || !e.to.Closed[900] {
		t.Errorf("writes %q, parts %v", e.to.Log[before:], e.to.Parts)
	}
}

func TestASplitThatMayNotBeCarriedOutCreatesNothing(t *testing.T) {
	t.Parallel()
	e := newDirectSplit(t)
	delete(e.to.Issues, 8)
	e.finishNext(threeParts)
	if len(e.to.Log) != 0 || !slices.Contains(e.issue(1).Labels, config.DefaultRefineLabel) {
		t.Errorf("writes %q", e.to.Log)
	}
	contains(t, e.show(), "), not written: its blocker #8 is not found\n")
}

func TestASplitThatIsRefusedLaterNamesThePartsItCreated(t *testing.T) {
	t.Parallel()
	e := newDirectSplit(t)
	e.to.Fail = func() error {
		if len(e.to.SubIssues[repo+"#105"]) == 2 && len(e.to.Created) == 0 {
			return events.Refused("GitHub refuses #7 as its blocker")
		}
		return nil
	}
	job := e.take()
	var r protocol.Refinement
	if err := json.Unmarshal([]byte(refinement(t, 1, "b")), &r); err != nil {
		t.Fatal(err)
	}
	threeParts(1, &r)
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	e.finish(job, string(data))
	// The refusal holds for the writes of the split only.
	if err := e.refiner().advanceRefines(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.ended()
	e.to.Fail = nil
	e.later()
	done := e.records(EventRefineWritten)
	if len(done) != 1 || done[0].Reason != "GitHub refuses #7 as its blocker" || !slices.Equal(done[0].Parts, []int{600, 601}) {
		t.Fatalf("done %+v", done)
	}
	if !slices.Contains(e.issue(1).Labels, config.DefaultRefineLabel) {
		t.Errorf("labels %q", e.issue(1).Labels)
	}
	contains(t, e.show(), "), written, not finished: GitHub refuses #7 as its blocker; the issues of its other parts: #600, #601\n")
	e.nothingAccepted()
}

func TestAnInterruptedDirectWriteIsFinishedAndWritesNothingTwice(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(int, *protocol.Refinement)
		total  int
	}{
		"a version": {blocked, 6},
		"a split":   {threeParts, len(directSplitLog)},
	} {
		for k := range c.total {
			t.Run(name+", stop before write "+strconv.Itoa(k+1), func(t *testing.T) {
				t.Parallel()
				// #2 still runs, so that no write is one of the collecting issue.
				e := newDirectEnv(t, 1, 2)
				e.to.Links = map[int]events.SplitContext{1: linked}
				e.to.Fail = func() error {
					if e.to.Writes == k {
						return errors.New("down")
					}
					return nil
				}
				e.finishNext(c.change)
				if len(e.to.Log) != k || e.events(EventRefineWritten) != 0 {
					t.Fatalf("writes %q", e.to.Log)
				}
				e.to.Fail = nil
				e.again()
				seen := map[string]bool{}
				for _, w := range e.to.Log {
					if seen[w] {
						t.Errorf("wrote %q twice", w)
					}
					seen[w] = true
				}
				if len(e.to.Log) != c.total || e.to.Writes != c.total || e.events(EventRefineWritePlanned) != 1 || e.events(EventRefineWritten) != 1 {
					t.Errorf("%d writes: %q", e.to.Writes, e.to.Log)
				}
				e.nothingAccepted()
			})
		}
	}
}

func TestAPartOfADirectSplitWhoseCreationGotNoAnswerIsFoundAgain(t *testing.T) {
	t.Parallel()
	e := newDirectSplit(t)
	e.to.Lose = func() error { return errors.New("down") }
	e.finishNext(threeParts)
	e.to.Lose = nil
	e.again()
	if !slices.Equal(e.to.Parts, []int{600, 601}) || e.events(EventRefineWritten) != 1 {
		t.Errorf("parts %v, writes %q", e.to.Parts, e.to.Log)
	}
}

func TestAWriteThatKeepsFailingDoesNotHoldBackTheOthersAndKeepsTheRunOpen(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2)
	// Every write to an issue fails while it has the text of #1.
	down := true
	e.to.Fail = func() error {
		if down && e.issue(1).Body == "b" && len(e.to.Created) == 0 && !e.written(2) && e.events(EventRefineWritePlanned) == 1 {
			return errors.New("down")
		}
		return nil
	}
	e.finishNext(nil)
	e.finishNext(nil)
	if e.written(1) || !e.written(2) {
		t.Fatalf("writes %q", e.to.Log)
	}
	if len(e.to.Created) != 0 || e.events(EventRefineClosed) != 0 {
		t.Fatal("a write that is still due does not ask a person and does not end the run")
	}
	down = false
	e.later()
	if !e.written(1) {
		t.Errorf("writes %q", e.to.Log)
	}
	e.endedAs(refineAllWritten)
}

func TestAReleaseOfAWrittenIssueAcceptsIt(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2)
	e.listedBefore()
	e.finishNext(blocked)
	e.finishNext(nil)
	// A person took a blocker off and put the old text of #2 back.
	e.to.Blockers[1] = nil
	e.change(1, func(i *events.RefinedIssue) { i.Labels = []string{"pbi"} })
	e.change(2, func(i *events.RefinedIssue) { i.Title, i.Body = "t2", "b" })
	before := len(e.to.Log)
	e.answer(1, "/release all")
	if got := e.to.Log[before:]; !slices.Equal(got, []string{"accept #1", "mark #1"}) {
		t.Errorf("writes %q", got)
	}
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 | released |")
	contains(t, e.comments(), "#2 is not released: its title or text is not the one its version was made from.")
	if e.issue(2).Body != "b" {
		t.Errorf("%+v", e.issue(2))
	}
}

func TestANewerVersionOfAWrittenIssueReplacesItsTextUnlessAPersonChangedIt(t *testing.T) {
	t.Parallel()
	for name, changed := range map[string]bool{"as written": false, "changed by a person": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1)
			e.listedBefore()
			e.finishNext(nil)
			e.answer(1, "#1 should say more")
			e.wait()
			if changed {
				e.change(1, func(i *events.RefinedIssue) { i.Body = "mine" })
			}
			e.work(protocol.RefinementAnswers{Issues: []protocol.AnsweredIssue{text(1, refinedBody+"\nMore.")}})
			contains(t, e.body(), "| #1 | changed | S | 2 |")
			last := e.to.Comments[900][len(e.to.Comments[900])-1]
			if strings.Contains(last, "changed after this version was made") != changed {
				t.Errorf("the comment of version 2:\n%s", last)
			}
			if strings.Contains(e.issue(1).Body, "More.") {
				t.Fatal("version 2 was written without a release")
			}
			e.answer(2, "/release #1")
			if changed {
				contains(t, e.comments(), "#1 is not released: its title or text is not the one its version was made from.")
				if e.issue(1).Body != "mine" {
					t.Errorf("%+v", e.issue(1))
				}
				return
			}
			contains(t, e.issue(1).Body, "More.")
			if !slices.Contains(e.to.Log, "mark #1") {
				t.Errorf("writes %q", e.to.Log)
			}
		})
	}
}

func TestANewerVersionOfAWrittenSplitReplacesItsPartsAndNamesTheOnesItLacks(t *testing.T) {
	t.Parallel()
	e := newDirectSplit(t)
	e.listedBefore()
	e.finishNext(threeParts)
	e.answer(1, "#1 two parts are enough")
	e.wait()
	next := text(1, refinedBody)
	next.Parts = []protocol.RefinementPart{{Title: "[PBI] one", Body: refinedBody, Blockers: []string{}},
		{Title: "[PBI] two", Body: refinedBody + "\nAnother two.", Blockers: []string{"part 1"}}}
	e.work(protocol.RefinementAnswers{Issues: []protocol.AnsweredIssue{next}})
	e.answer(2, "/release #1")
	if !slices.Equal(e.to.Parts, []int{600, 601}) {
		t.Errorf("parts %v", e.to.Parts)
	}
	contains(t, e.issue(600).Body, "Another two.")
	contains(t, e.comments(), "#1 is released as part 1 of its split, with the other parts #600.",
		"An earlier version of #1 had more parts. Their issues stay open and are not released: #601.")
	if slices.Contains(e.to.Log, "mark #601") || !slices.Contains(e.to.Log, "mark #600") {
		t.Errorf("writes %q", e.to.Log)
	}
}
