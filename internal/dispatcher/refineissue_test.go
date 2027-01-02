package dispatcher

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

type shownEnv struct {
	*refineEnv
	to *fake.Refinements
	// marks writes the releases; nil releases nothing.
	marks MarkTracker
	// clears are the labels of others a release takes off.
	clears []string
}

// newShownEnv is a run over PBIs of the numbers, started and not yet worked on.
func newShownEnv(t *testing.T, numbers ...int) *shownEnv {
	t.Helper()
	to := &fake.Refinements{Issues: map[int]events.RefinedIssue{}}
	var source issues
	for _, n := range numbers {
		i := labeled(n, "pbi")
		source = append(source, i)
		to.Issues[n] = events.RefinedIssue{Title: i.Title, Body: i.Body, Open: true}
	}
	file, err := new(config.File).WithStored(config.Stored{Repos: []config.Repo{
		{Repo: repo, Base: "main", User: "owner", RefineIssues: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e := &shownEnv{refineEnv: &refineEnv{file: file, source: source}, to: to}
	e.reactEnv = newReactEnv(t, ReactorOptions{TaskPolicy: configured, Refinements: to})
	e.start()
	return e
}

func (e *shownEnv) closedPayload() []byte {
	e.t.Helper()
	all, err := e.store.RepoEventsSince(e.ctx, store.SourceDispatcher, EventRefineClosed, time.Time{})
	if err != nil || len(all) != 1 {
		e.t.Fatalf("%d closed, %v", len(all), err)
	}
	return all[0].Payload
}

// restart replaces the reaction loop, as a restart of the dispatcher does.
func (e *shownEnv) restart() {
	e.t.Helper()
	r, err := NewReactor(ReactorOptions{Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")),
		Tracker: e.tracker, CodeHost: e.host, Now: e.clock.Now, TaskPolicy: configured, Refinements: e.to, Marks: e.marks}, RoutineOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
	if e.marks != nil {
		e.releasing(e.clears...)
	}
	e.react()
}

// finishNext ends the next session with the result change makes of a new text
// of the issue it is for.
func (e *shownEnv) finishNext(change func(number int, r *protocol.Refinement)) {
	e.t.Helper()
	job := e.take()
	history, err := e.store.EventsAfter(e.ctx, job.Item, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	number := 0
	for _, ev := range history {
		var p struct {
			Input string `json:"input"`
		}
		if ev.Type == flow.EventTaskRequested && json.Unmarshal(ev.Payload, &p) == nil {
			number = int(p.Input[1] - '0')
		}
	}
	var r protocol.Refinement
	if err := json.Unmarshal([]byte(refinement(e.t, number, "b")), &r); err != nil {
		e.t.Fatal(err)
	}
	if change != nil {
		change(number, &r)
	}
	data, err := json.Marshal(r)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := protocol.ValidateResult(protocol.ResultRefinement, data); err != nil {
		e.t.Fatal(err)
	}
	e.finish(job, string(data))
	e.ended()
}

// ended runs the pass that ends the task and the one whose routines follow it.
func (e *reactEnv) ended() {
	e.t.Helper()
	e.react()
	e.react()
}

func (e *shownEnv) body() string {
	e.t.Helper()
	if len(e.to.Created) != 1 {
		e.t.Fatalf("%d collecting issues", len(e.to.Created))
	}
	return e.to.Created[0].Body
}

func asking(questions ...string) func(int, *protocol.Refinement) {
	return func(_ int, r *protocol.Refinement) {
		r.Verdict = protocol.RefinementQuestions
		for _, q := range questions {
			r.Questions = append(r.Questions, protocol.RefinementQuestion{
				Question: q, Options: []string{"one way", "another way"}, Recommendation: 2, Reason: "it is shorter"})
		}
	}
}

func contains(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("lacks %q:\n%s", w, text)
		}
	}
}

func TestOneCollectingIssueShowsARunAndRestartsAddNone(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1, 2, 3)
	e.finishNext(asking("Which port?", "Which name?"))
	if len(e.to.Created) != 0 {
		t.Fatal("written before all tasks ended")
	}
	// The result of #2 asks too; #3 fails in all its sessions.
	e.finishNext(asking("Which file?"))
	for e.events(EventRefineReady) == 0 {
		e.fail(e.take(), "the harness broke")
		e.ended()
	}
	body := e.body()
	contains(t, body,
		"<!-- partition:refinement run=1 of=",
		"| #1 | questions | S | 1 | 2 |  |",
		"| #2 | questions | S | 1 | 1 |  |",
		"**Question 1**, about #1:", "Which port?", "**Question 2**, about #1:",
		"**Question 3**, about #2:", "Which file?",
		"A) one way", "B) another way", "Recommended: B. it is shorter",
		"`/release all`", "Answer in a comment", "lost and not read")
	// A failed task is named by partition refine show, not here.
	contains(t, e.show(), "#3  failed: ", "the harness broke")
	created := e.to.Created[0]
	if strings.Contains(body, "#3") || created.Title != "Refinement run 1: 2 issues" {
		t.Errorf("%q lists a failed issue:\n%s", created.Title, body)
	}
	if !slices.Equal(created.Labels, []string{"partition:refinement"}) || strings.Contains(body, "ready: sha256") {
		t.Errorf("labels %q", created.Labels)
	}
	if got := len(e.to.Comments[900]); got != 2 {
		t.Errorf("%d comments", got)
	}
	contains(t, e.show(), "shown in #900")

	writes := e.to.Writes
	e.react()
	e.restart()
	e.clock.Advance(refineStates)
	e.restart()
	if len(e.to.Created) != 1 || e.to.Writes != writes || e.events(EventRefineShown) != 1 {
		t.Errorf("%d issues, %d writes after %d", len(e.to.Created), e.to.Writes, writes)
	}
}

func TestAStoppedOrFailedWriteOfACollectingIssueWritesNothingTwice(t *testing.T) {
	t.Parallel()
	for name, allowed := range map[string]int{"before the issue": 0, "after the issue": 1, "between the comments": 2} {
		t.Run(name, func(t *testing.T) {
			e := newShownEnv(t, 1, 2)
			left := allowed
			e.to.Fail = func() error {
				if left == 0 {
					return errors.New("GitHub is down")
				}
				left--
				return nil
			}
			e.finishNext(nil)
			e.finishNext(nil)
			if e.events(EventRefineShown) != 0 {
				t.Fatal("recorded as shown")
			}
			e.to.Fail = nil
			// The wait is not over.
			e.react()
			if e.events(EventRefineShown) != 0 {
				t.Fatal("tried at once")
			}
			e.restart()
			if len(e.to.Created) != 1 || len(e.to.Comments[900]) != 2 || e.events(EventRefineShown) != 1 {
				t.Errorf("%d issues, %d comments", len(e.to.Created), len(e.to.Comments[900]))
			}
		})
	}
}

func TestACollectingIssueIsFoundByItsMarkWhenItsRecordIsMissing(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	e.to.Fail = func() error { return errors.New("down") }
	e.finishNext(nil)
	e.to.Fail = nil
	// The issue was created, and a stop came before its record.
	runs, err := refineRuns(e.ctx, e.store)
	if err != nil {
		t.Fatal(err)
	}
	mark := refinementMark(runs[0])
	e.to.Created = []events.NewProposal{{Body: mark + "\nold"}}
	e.restart()
	contains(t, e.body(), "## Issues")
	if len(e.to.Comments[900]) != 1 {
		t.Errorf("%d comments", len(e.to.Comments[900]))
	}
}

func TestARunWithoutAResultWritesNoCollectingIssueAndSaysWhy(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	for e.events(EventRefineClosed) == 0 {
		e.fail(e.take(), "no luck")
		e.ended()
	}
	if len(e.to.Created) != 0 || e.to.Writes != 0 {
		t.Errorf("%d writes", e.to.Writes)
	}
	var p refineRecord
	if err := json.Unmarshal(e.closedPayload(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Outcome != "nothing_left" || !strings.Contains(p.Reasons[1], "no luck") {
		t.Errorf("%+v", p)
	}
}

func TestEachNewTextHasACommentWithDiffAndCompleteText(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1, 2)
	e.finishNext(func(_ int, r *protocol.Refinement) {
		r.Blockers = []string{"#7"}
	})
	// #2 is fine as it is: no comment.
	e.to.Issues[2] = events.RefinedIssue{Title: "t2", Body: refinedBody, Open: true}
	e.finishNext(func(_ int, r *protocol.Refinement) {
		r.Verdict, r.Title, r.Body = protocol.RefinementFine, "t2", refinedBody
		r.TextSHA256 = protocol.TextSHA256(r.Title, r.Body)
	})
	comments := e.to.Comments[900]
	if len(comments) != 1 {
		t.Fatalf("%d comments", len(comments))
	}
	contains(t, comments[0], "**Version 1 of #1**", "Title:\n```text\nt\n```", "Blockers: #7",
		"```diff\n-t1\n+t\n \n-b\n+## Acceptance criteria",
		"<details><summary>The complete text</summary>\n\n```text\n"+refinedBody+"\n```", "</details>")
	contains(t, e.body(), "| #2 | fine | S | 1 | 0 |  |", "## Questions\n\nNone.")
}

func TestALongTextGoesOnInFurtherCommentsAndNoneIsCut(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	lines := make([]string, 3000)
	for i := range lines {
		lines[i] = "line " + strings.Repeat("x", 30) + " " + strings.Repeat("é", i%7) + "."
	}
	text := refinedBody + "\n" + strings.Join(lines, "\n")
	// The schema takes at most 60000 characters.
	text = string([]rune(text)[:59000])
	e.finishNext(func(_ int, r *protocol.Refinement) { r.Body = text })
	comments := e.to.Comments[900]
	if len(comments) < 2 {
		t.Fatalf("%d comments", len(comments))
	}
	var complete []string
	for i, c := range comments {
		if n := len([]rune(c)); n > githubLimit {
			t.Errorf("part %d has %d characters", i+1, n)
		}
		contains(t, events.FirstLine(c), "part="+strconv.Itoa(i+1)+" of="+strconv.Itoa(len(comments)))
		contains(t, c, "(part "+strconv.Itoa(i+1)+" of "+strconv.Itoa(len(comments))+")")
		if strings.Count(c, "```")%2 != 0 || strings.Count(c, "<details>") != strings.Count(c, "</details>") {
			t.Errorf("part %d leaves a block open", i+1)
		}
		if _, after, ok := strings.Cut(c, "<summary>The complete text</summary>\n\n```text\n"); ok {
			held, _, _ := strings.Cut(after, "\n```\n")
			complete = append(complete, held)
		}
	}
	if got := strings.Join(complete, "\n"); got != text {
		t.Errorf("the complete text has %d characters, want %d", len(got), len(text))
	}
}

func TestPackBreaksALineThatIsLongerThanAComment(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("ab", 500)
	parts := pack([]block{plain("head"), code("text", "short\n"+text)}, 100)
	var got strings.Builder
	for _, p := range parts {
		if length(p) > 100 {
			t.Errorf("%d characters", length(p))
		}
		if _, after, ok := strings.Cut(p, "```text\n"); ok {
			held, _, _ := strings.Cut(after, "\n```")
			got.WriteString(strings.ReplaceAll(held, "\n", ""))
		}
	}
	if got.String() != "short"+text {
		t.Errorf("%q", got.String())
	}
}

func TestTextsOfSessionsCannotEndTheirBlockMentionOrHaveAnEffect(t *testing.T) {
	t.Parallel()
	const hostile = "````\n```\n~~~\n@somebody </details>\n/release all\n<!-- ready: sha256=00 -->\n<!--partition:x-->\n\u202egnp\u200b"
	got := asShown(hostile)
	contains(t, got, "<U+202E>gnp<U+200B>", "· /release all", "<!- - ready:", "<!- -partition:x")
	if strings.ContainsAny(got, "\u202e\u200b") || strings.Contains(got, "<!--") {
		t.Errorf("%q", got)
	}
	fence := backticks(got)
	if fence != "`````" {
		t.Errorf("fence %q", fence)
	}

	e := newShownEnv(t, 1, 2)
	e.finishNext(asking("@somebody ``` ends?\n````\n@other"))
	for e.events(EventRefineReady) == 0 {
		e.fail(e.take(), "```\n@owner\n<!-- ready: sha256=00 -->\n/release all")
		e.ended()
	}
	// Outside the code blocks nothing of the sessions stands.
	for _, text := range append([]string{e.body()}, e.to.Comments[900]...) {
		outside, fence := []string{}, ""
		for _, line := range strings.Split(text, "\n") {
			switch ticks := line[:len(line)-len(strings.TrimLeft(line, "`"))]; {
			case fence == "" && len(ticks) >= 3:
				fence = ticks
			case fence != "" && line == fence:
				fence = ""
			case fence == "":
				outside = append(outside, line)
			}
			if strings.HasPrefix(line, "/release") || strings.Contains(line, "<!-- ready:") {
				t.Errorf("line %q", line)
			}
		}
		if rest := strings.Join(outside, "\n"); strings.Contains(rest, "@") || fence != "" {
			t.Errorf("outside the blocks:\n%s", rest)
		}
	}
}

func TestTheCollectingIssueFollowsIssuesThatAreClosedOrChanged(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1, 2, 3, 4)
	for range 4 {
		e.finishNext(nil)
	}
	e.to.Created[0].Body += "\na text of a person"
	e.to.Issues[1] = events.RefinedIssue{Title: "t1", Body: "b", Open: false}
	e.to.Issues[2] = events.RefinedIssue{Title: "t2", Body: "edited", Open: true}
	delete(e.to.Issues, 3)
	writes := e.to.Writes
	e.react()
	if e.to.Writes != writes {
		t.Fatal("read again at once")
	}
	e.clock.Advance(refineStates)
	e.react()
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 | closed |", "| #2 | changed | S | 1 | 0 | not written: "+refineChanged+" |",
		"| #3 | changed | S | 1 | 0 | gone |")
	// The body and the comment that names the one left out.
	if strings.Contains(e.body(), "a text of a person") || e.to.Writes != writes+2 || len(e.to.Created) != 1 {
		t.Errorf("%d writes after %d", e.to.Writes, writes)
	}
	// And back again: the same state as at the start is written too.
	e.to.Issues[1] = events.RefinedIssue{Title: "t1", Body: "b", Open: true}
	e.clock.Advance(refineStates)
	e.react()
	contains(t, e.body(), "| #1 | changed | S | 1 | 0 |  |")
}

func TestATextThatChangedBeforeTheCommentIsNamedThere(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	e.to.Issues[1] = events.RefinedIssue{Title: "t1", Body: "edited", Open: true}
	e.finishNext(nil)
	contains(t, e.to.Comments[900][0], "changed after this version was made", "-edited")
	contains(t, e.body(), "not written: "+refineChanged)
}

func TestADiscardedRunSaysSoOnceInItsCollectingIssue(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	e.finishNext(nil)
	if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
		t.Fatal(err)
	}
	writes := e.to.Writes
	e.react()
	e.clock.Advance(refineStates)
	e.react()
	contains(t, e.body(), "**This run was discarded.**")
	if e.to.Writes != writes+1 {
		t.Errorf("%d writes after %d", e.to.Writes, writes)
	}
}

func TestQuestionsThatDoNotFitIntoTheBodyStandInComments(t *testing.T) {
	t.Parallel()
	run := &refineRun{repo: repo, number: 1}
	var entries []refineEntry
	long := strings.Repeat("q", 500)
	for n := 1; n <= 30; n++ {
		r := &protocol.Refinement{}
		for range 10 {
			r.Questions = append(r.Questions, protocol.RefinementQuestion{Question: long,
				Options: []string{long, long}, Recommendation: 1, Reason: long})
		}
		run.issues = append(run.issues, RefineTaken{Number: n})
		entries = append(entries, refineEntry{number: n, first: r, result: r, now: events.RefinedIssue{Open: true}})
	}
	body, questions, more := refinementBody("<!-- m -->", run, entries, refineShown{versions: map[int]refineShowRecord{}}, "")
	all := body + strings.Join(more, "")
	if questions != 300 || length(body) > githubLimit || len(more) == 0 || !strings.Contains(body, "stand in comments below") {
		t.Fatalf("%d questions, %d characters, %d comments", questions, length(body), len(more))
	}
	for _, c := range more {
		if length(c) > githubLimit {
			t.Errorf("%d characters", length(c))
		}
	}
	for n := 1; n <= 300; n++ {
		if strings.Count(all, "**Question "+strconv.Itoa(n)+"**,") != 1 {
			t.Errorf("question %d", n)
		}
	}
}

// Which questions stand in the body does not change with what is above them,
// and the comments, written once, hold all others.
func TestAnOverflowingBodyKeepsEveryQuestionWhenItIsRewritten(t *testing.T) {
	t.Parallel()
	numbers := []int{1, 2, 3, 4, 5, 6, 7, 8, 9}
	e := newShownEnv(t, numbers...)
	// Questions shorter than what the table grows by, so one stands at the border.
	short := make([]string, 10)
	for i := range short {
		short[i] = "q"
	}
	for range numbers {
		e.finishNext(asking(short...))
	}
	run := &refineRun{repo: repo, number: 1}
	var entries []refineEntry
	for n := 1; n <= 100; n++ {
		r := &protocol.Refinement{TextSHA256: protocol.TextSHA256("t", "b")}
		asking(short...)(n, r)
		run.issues = append(run.issues, RefineTaken{Number: n})
		entries = append(entries, refineEntry{number: n, first: r, result: r, now: events.RefinedIssue{Title: "t", Body: "b", Open: true}})
	}
	render := func() (string, []string) {
		body, _, more := refinementBody("<!-- m -->", run, entries, refineShown{versions: map[int]refineShowRecord{}}, "")
		if length(body) > githubLimit {
			t.Errorf("%d characters", length(body))
		}
		return body, more
	}
	questionsOf := func(body string) string {
		_, after, _ := strings.Cut(body, "\n## Questions\n")
		return after
	}
	body, more := render()
	if len(more) == 0 {
		t.Fatal("nothing overflows")
	}
	for i := range entries {
		entries[i].now = events.RefinedIssue{Title: "t", Body: "edited"}
	}
	run.discarded = true
	later, moreLater := render()
	if questionsOf(later) != questionsOf(body) || !slices.Equal(moreLater, more) {
		t.Error("the split moved")
	}
}

// The same with the fake of GitHub: every question is still in the body or in a
// comment after the issues were closed and changed.
func TestARewriteOfAnOverflowingCollectingIssueLosesNoQuestion(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1, 2, 3, 4, 5, 6, 7, 8, 9)
	long := make([]string, 10)
	for i := range long {
		long[i] = strings.Repeat("q", 500)
	}
	for range 9 {
		e.finishNext(func(n int, r *protocol.Refinement) {
			asking(long...)(n, r)
			for i := range r.Questions {
				r.Questions[i].Reason = strings.Repeat("r", 195)
			}
		})
	}
	all := func() {
		t.Helper()
		text := e.body() + strings.Join(e.to.Comments[900], "")
		for n := 1; n <= 90; n++ {
			if got := strings.Count(text, "**Question "+strconv.Itoa(n)+"**,"); got != 1 {
				t.Errorf("question %d stands %d times", n, got)
			}
		}
	}
	contains(t, e.body(), "stand in comments below")
	all()
	for n := 1; n <= 9; n++ {
		e.to.Issues[n] = events.RefinedIssue{Title: "t", Body: "edited"}
	}
	e.clock.Advance(refineStates)
	e.react()
	contains(t, e.body(), "closed, text changed")
	all()
}

func TestARunDiscardedBeforeItsIssueWasShownSaysSoThere(t *testing.T) {
	t.Parallel()
	for name, allowed := range map[string]int{"no issue": 0, "after the issue": 1, "between the comments": 2} {
		t.Run(name, func(t *testing.T) {
			e := newShownEnv(t, 1, 2)
			left := allowed
			e.to.Fail = func() error {
				if left == 0 {
					return errors.New("GitHub is down")
				}
				left--
				return nil
			}
			e.finishNext(nil)
			e.finishNext(nil)
			if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
				t.Fatal(err)
			}
			e.to.Fail = nil
			writes := e.to.Writes
			e.restart()
			if allowed == 0 {
				if len(e.to.Created) != 0 || e.to.Writes != writes {
					t.Errorf("%d issues, %d writes after %d", len(e.to.Created), e.to.Writes, writes)
				}
			} else {
				contains(t, e.body(), "**This run was discarded.**")
				if e.to.Writes != writes+1 {
					t.Errorf("%d writes after %d", e.to.Writes, writes)
				}
			}
			writes = e.to.Writes
			e.clock.Advance(refineStates)
			e.restart()
			if e.events(EventRefineClosed) != 1 || e.to.Writes != writes {
				t.Errorf("%d closed, %d writes after %d", e.events(EventRefineClosed), e.to.Writes, writes)
			}
		})
	}
}

func TestTheOwnerIsToldOnceOfACollectingIssue(t *testing.T) {
	t.Parallel()
	e := newShownEnv(t, 1)
	sender := &fakeSender{}
	n, err := NewNotifier(NotifierOptions{Store: e.store, Sender: sender, Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	once := func() {
		t.Helper()
		if err := n.Once(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	once()
	e.finishNext(asking("Which port?", "Which name?"))
	once()
	// A later change of the body tells nobody.
	e.to.Issues[1] = events.RefinedIssue{Title: "t1", Body: "b"}
	e.clock.Advance(refineStates)
	e.react()
	once()
	if e.events(EventRefineShown) != 2 || len(sender.sent) != 1 {
		t.Fatalf("%+v", sender.sent)
	}
	m := sender.sent[0]
	if m.Reason != "refinement" || m.Number != 900 || m.URL != "https://github.com/"+repo+"/issues/900" ||
		m.Questions == nil || *m.Questions != 2 || !strings.HasSuffix(m.Text, "/issues/900 questions 2") {
		t.Errorf("%+v", m)
	}
}
