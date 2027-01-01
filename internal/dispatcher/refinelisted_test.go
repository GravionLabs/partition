// What a collecting issue lists and when a run ends (#1389).

package dispatcher

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
)

func (e *directEnv) failAll() {
	e.t.Helper()
	for e.events(EventRefineReady) == 0 {
		e.fail(e.take(), "the harness broke")
		e.react()
	}
}

func (e *directEnv) refining(n int) bool {
	return slices.Contains(e.issue(n).Labels, config.DefaultRefineLabel)
}

// stillOpen fails unless the run and its collecting issue are open.
func (e *directEnv) stillOpen() {
	e.t.Helper()
	if e.to.Closed[900] || e.events(EventRefineClosed) != 0 {
		e.t.Fatal("the run ended")
	}
}

// answerPort answers question number of the issue and works it in.
func (e *directEnv) answerPort(id int64, number, issue int, open ...int) {
	e.t.Helper()
	e.answer(id, strconv.Itoa(number)+" yes")
	e.wait()
	result := protocol.RefinementAnswers{
		Questions: []protocol.AnsweredQuestion{said(number, "answered", "Port 80.")},
		Issues:    []protocol.AnsweredIssue{text(issue, refinedBody)},
	}
	for _, n := range open {
		result.Questions = append(result.Questions, said(n, "open", "Not said."))
	}
	e.work(result)
}

func TestARunInWhichNoIssueWaitsWritesNoCollectingIssue(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2)
	e.finishNext(nil)
	e.finishNext(nil)
	if len(e.to.Created) != 0 || len(e.to.Comments) != 0 || e.events(EventRefineShown)+e.events(EventRefineListed) != 0 {
		t.Errorf("%d collecting issues, comments %v", len(e.to.Created), e.to.Comments)
	}
	e.endedAs("written")
	e.nothingAccepted()
}

func TestTheCollectingIssueHasOnlyWhatWaitsForAPerson(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2, 3)
	e.finishNext(nil)
	if !e.written(1) {
		t.Fatal("the clear one waited")
	}
	e.finishNext(asking("Which port?"))
	e.failAll()
	e.stillOpen()
	contains(t, e.body(), "| #2 | questions | S | 1 | 1 |  |", "**Question 1**, about #2:")
	if body := e.body(); strings.Contains(body, "| #1 |") || strings.Contains(body, "| #3 |") || len(e.to.Comments[900]) != 1 {
		t.Errorf("%d comments:\n%s", len(e.to.Comments[900]), body)
	}
	contains(t, e.comments(), "Version 1 of #2")

	// An answer, /release all and a release by name leave what is not listed.
	e.answer(1, "/release all\n/release #1")
	contains(t, e.comments(), "#1 is not released: the collecting issue does not list it.",
		"#2 is not released: it has an open question.")
	if strings.Contains(e.comments(), "#3 is not released") {
		t.Error("/release all covers an issue that is not listed")
	}
	e.nothingAccepted()
}

func TestTheAnswerToTheLastQuestionWritesTheIssueAndEndsTheRun(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1)
	e.finishNext(asking("Which port?"))
	e.answerPort(1, 1, 1)
	contains(t, e.issue(1).Body, "## Decisions", "Port 80.")
	contains(t, e.body(), "| #1 | changed | S | 2 | 0 | written |")
	if !e.to.Closed[900] || e.refining(1) {
		t.Errorf("open, %q", e.issue(1).Labels)
	}
	e.endedAs("written")
	e.nothingAccepted()
}

func TestAnAnswerThatSettlesOneIssueHasThatOneWritten(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2)
	e.finishNext(asking("Which port?"))
	e.finishNext(asking("Which file?"))
	e.answerPort(1, 1, 1, 2)
	e.stillOpen()
	if !strings.Contains(e.issue(1).Body, "Port 80.") {
		t.Errorf("#1 is not written: %+v", e.issue(1))
	}
	if e.issue(2).Body != "b" {
		t.Errorf("#2 was written: %+v", e.issue(2))
	}
	contains(t, e.body(), "| #1 | changed | S | 2 | 0 | written |", "| #2 | questions | S | 1 | 1 |  |")
}

func TestACommentThatIsNotDealtWithHoldsBackTheClose(t *testing.T) {
	t.Parallel()
	for name, comment := range map[string]string{"an answer": "#1 please", "a release line": "/release #1"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1)
			e.finishNext(asking("Which port?"))
			// Off, so that the comment waits.
			e.set.off = true
			e.answer(1, comment)
			e.change(1, func(i *events.RefinedIssue) { i.Body = "mine" })
			e.later()
			contains(t, e.body(), "not written: "+refineChanged)
			e.stillOpen()
			e.set.off = false
			if comment == "#1 please" {
				e.wait()
				e.work(protocol.RefinementAnswers{Questions: []protocol.AnsweredQuestion{said(1, "open", "Not said.")}})
			}
			e.later()
			if !e.to.Closed[900] {
				t.Error("the run did not end")
			}
			e.endedAs("nothing_left")
		})
	}
}

func TestAListedIssueWhoseTextChangedIsLeftOut(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*events.RefinedIssue){
		"title": func(i *events.RefinedIssue) { i.Title = "mine" },
		"text":  func(i *events.RefinedIssue) { i.Body = "mine" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1)
			e.finishNext(asking("Which port?"))
			e.change(1, change)
			before := e.issue(1)
			e.later()
			if now := e.issue(1); now.Title != before.Title || now.Body != before.Body || !e.refining(1) || len(e.to.Log) != 0 {
				t.Errorf("writes %q, %+v", e.to.Log, now)
			}
			contains(t, e.comments(), "#1 is left out, not written.", refineChanged)
			if !e.to.Closed[900] {
				t.Error("the run stays open")
			}
			e.endedAs("nothing_left")
		})
	}
}

func TestAPersonWhoClosesTheCollectingIssueDiscardsWhatIsListedAndOpen(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2, 3)
	e.finishNext(asking("Which port?"))
	e.finishNext(asking("Which file?"))
	e.failAll()
	e.answerPort(1, 1, 1, 2)
	e.stillOpen()
	// A person may set the label on a written issue again.
	e.change(1, func(i *events.RefinedIssue) { i.Labels = append(i.Labels, config.DefaultRefineLabel) })
	e.to.Closed = map[int]bool{900: true}
	e.later()
	if !e.refining(1) || e.refining(2) || !e.refining(3) {
		t.Errorf("%q, %q, %q", e.issue(1).Labels, e.issue(2).Labels, e.issue(3).Labels)
	}
	e.endedAs("discarded")
}

func TestShowNamesTheLastRunAndWhyItsTaskFailed(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2)
	e.finishNext(nil)
	e.failAll()
	e.react()
	e.endedAs("written")
	contains(t, e.show(), "No refine run of "+repo+" is open.\n", "The last run:\nRefine run 1 of "+repo+": ended: written\n",
		"#1  done: changed (", "), written\n", "#2  failed: ", "the harness broke")
}

func TestARestartAroundTheEndWritesNothingTwice(t *testing.T) {
	t.Parallel()
	// The writes after the session: the comment of the version, the text, three
	// labels, the table and the close. lost says that the close was done and
	// its answer was lost.
	for k := range 8 {
		lost := k == 7
		t.Run("stop "+strconv.Itoa(k), func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t, 1)
			e.finishNext(asking("Which port?"))
			at := -1
			e.to.Fail = func() error {
				switch {
				case at < 0:
					return nil
				case !lost && e.to.Writes == at+k:
					return errors.New("down")
				case lost && e.to.Writes == at+6:
					e.to.Closed = map[int]bool{900: true}
					return errors.New("the answer is lost")
				}
				return nil
			}
			e.answer(1, "1 yes")
			e.wait()
			at = e.to.Writes
			e.work(protocol.RefinementAnswers{
				Questions: []protocol.AnsweredQuestion{said(1, "answered", "Port 80.")},
				Issues:    []protocol.AnsweredIssue{text(1, refinedBody)},
			})
			e.to.Fail = nil
			e.again()
			seen := map[string]bool{}
			for _, w := range append(slices.Clone(e.to.Log), e.to.Comments[900]...) {
				if seen[w] {
					t.Errorf("wrote %q twice", w)
				}
				seen[w] = true
			}
			if !e.to.Closed[900] || e.events(EventRefineClosed) != 1 || e.events(EventRefineWritten) != 1 || len(e.to.Comments[900]) != 2 {
				t.Errorf("closed %v, %d comments, writes %q", e.to.Closed, len(e.to.Comments[900]), e.to.Log)
			}
			contains(t, e.body(), "| #1 | changed | S | 2 | 0 | written |")
			e.endedAs("written")
		})
	}
}

func TestARunListedBeforeKeepsItsRowsAndTakesReleasesAndDiscards(t *testing.T) {
	t.Parallel()
	e := newDirectEnv(t, 1, 2, 3)
	e.listedBefore()
	e.finishNext(nil)
	e.finishNext(asking("Which port?"))
	e.failAll()
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 | written |", "| #2 | questions | S | 1 | 1 |  |", "| #3 | failed | | | |  |")
	e.answer(1, "/release #1")
	if !slices.Contains(e.to.Log, "mark #1") {
		t.Errorf("writes %q", e.to.Log)
	}
	e.stillOpen()
	e.to.Closed = map[int]bool{900: true}
	e.later()
	if e.refining(2) || e.refining(3) {
		t.Errorf("%q, %q", e.issue(2).Labels, e.issue(3).Labels)
	}
	e.endedAs("discarded")
}
