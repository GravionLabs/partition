package dispatcher

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/protocol"
)

type webRunEnv struct {
	*shownEnv
	web *webEnv
}

// webRun is shownRun with a web listener, whose accounts are owner and guest.
func webRun(t *testing.T) *webRunEnv {
	t.Helper()
	// The writes on an issue need a GitHub App, which this stands for.
	web := newWebEnvWith(t, Options{RepoUsers: map[string]string{repo: "owner", otherRepo: "guest"}, Issues: &lateWrites{}})
	to := &fake.Refinements{Issues: map[int]events.RefinedIssue{}}
	var source issues
	for _, n := range []int{1, 2} {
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
	e.reactEnv = newReactOn(t, web.env, ReactorOptions{TaskPolicy: configured, Refinements: to, Marks: to})
	if err := e.store.CreateUser(e.ctx, "guest"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"owner", "guest"} {
		if err := e.store.LinkAccount(e.ctx, user, "a-"+user); err != nil {
			t.Fatal(err)
		}
	}
	e.start()
	e.finishNext(asking("Which port?"))
	e.finishNext(asking("Which file?"))
	contains(t, e.body(), "Which port?", "Which file?")
	return &webRunEnv{shownEnv: e, web: web}
}

func (e *webRunEnv) post(user, body string, roles ...string) (int, string) {
	e.t.Helper()
	return e.web.write(e.web.access(user, roles...), protocol.PathRefineAnswers, body)
}

func answersBody(answers string) string {
	return `{"repo":"` + repo + `","run":1,"answers":[` + answers + `]}`
}

// give posts answers as the owner, which must be taken, and lets the reactor see them.
func (e *webRunEnv) give(answers string) {
	e.t.Helper()
	status, body := e.post("owner", answersBody(answers), "hand")
	if status != http.StatusOK {
		e.t.Fatalf("%d %s", status, body)
	}
	if err := protocol.ValidateRefineAnswersResponse([]byte(body)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func (e *webRunEnv) list(user string, roles ...string) protocol.ReadRefineQuestions {
	e.t.Helper()
	resp, body := e.web.request(http.MethodGet, protocol.PathRefineQuestions, "Bearer "+e.web.access(user, roles...))
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if err := protocol.ValidateReadRefineQuestions([]byte(body)); err != nil {
		e.t.Fatal(err, body)
	}
	var out protocol.ReadRefineQuestions
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *webRunEnv) one() protocol.ReadRefineRun {
	e.t.Helper()
	out := e.list("owner", "hand")
	if len(out.Runs) != 1 {
		e.t.Fatalf("%+v", out)
	}
	return out.Runs[0]
}

func TestTheQuestionsOfOpenRunsAreListedWithTheProposals(t *testing.T) {
	t.Parallel()
	e := webRun(t)
	got := e.one()
	if got.Repo != repo || got.Run != 1 || got.Collecting != 900 || got.NoMoreAnswers || got.CommentPending ||
		len(got.Questions) != 2 || len(got.Issues) != 2 {
		t.Fatalf("%+v", got)
	}
	q := got.Questions[1]
	if q.Number != 2 || q.Issue != 2 || q.Question != "Which file?" || !slices.Equal(q.Options, []string{"one way", "another way"}) ||
		q.Recommendation != 2 || q.Reason != "it is shorter" || q.Unclear != "" || q.Pending {
		t.Errorf("%+v", q)
	}
	if i := got.Issues[0]; i.Issue != 1 || i.Title != "t" || i.Body != refinedBody || i.Parts != nil {
		t.Errorf("%+v", i)
	}
	e.give(`{"question":2,"option":1}`)
	e.answer(1, "1 yes, and split #2")
	got = e.one()
	if !got.CommentPending || got.Questions[0].Pending || !got.Questions[1].Pending {
		t.Errorf("%+v", got)
	}
	e.wait()
	// Issue 2 gets a new version while its question stays open.
	split := text(2, refinedBody+"\nTwo files.")
	split.Title = "Read two files"
	split.Parts = []protocol.RefinementPart{
		{Title: "Read the first", Body: refinedBody, Blockers: []string{}},
		{Title: "Read the second", Body: refinedBody, Blockers: []string{"part 1"}},
	}
	e.work(protocol.RefinementAnswers{
		Questions: []protocol.AnsweredQuestion{said(1, "answered", "Port 80."), said(2, "open", "Which file.")},
		Issues:    []protocol.AnsweredIssue{text(1, refinedBody+"\nPort 80."), split},
	})
	got = e.one()
	if got.CommentPending || len(got.Questions) != 1 || got.Questions[0].Unclear != "Which file." ||
		got.Questions[0].Pending || len(got.Issues) != 1 {
		t.Fatalf("%+v", got)
	}
	// The dispatcher ends the body of a new version, which part 1 is the start
	// of, with a newline.
	want := protocol.ReadRefineIssue{Issue: 2, Title: "Read two files", Body: refinedBody + "\nTwo files.\n",
		Parts: []protocol.RefinementPart{
			{Title: "Read the first", Body: refinedBody + "\n", Blockers: []string{}},
			{Title: "Read the second", Body: refinedBody, Blockers: []string{"part 1"}},
		}}
	if !reflect.DeepEqual(got.Issues[0], want) {
		t.Errorf("%+v", got.Issues[0])
	}
}

func TestTheQuestionListFollowsTheReadingRulesOfTheOpenIssues(t *testing.T) {
	t.Parallel()
	e := webRun(t)
	for _, c := range []struct {
		name, user string
		roles      []string
		want       int
	}{
		{"admin", "guest", []string{"boss"}, 1},
		{"own, without a role", "owner", nil, 1},
		{"operator without a grant", "guest", []string{"hand"}, 0},
		{"without a role or grant", "guest", nil, 0},
	} {
		if got := e.list(c.user, c.roles...); len(got.Runs) != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if err := e.store.GrantRepo(e.ctx, "guest", repo); err != nil {
		t.Fatal(err)
	}
	if got := e.list("guest", "hand"); len(got.Runs) != 1 {
		t.Errorf("operator with a grant: %+v", got)
	}
	if got := e.list("guest"); len(got.Runs) != 0 {
		t.Errorf("a grant without a role: %+v", got)
	}
}

func TestAnswersFollowTheRolesAndARefusedRequestRecordsNothing(t *testing.T) {
	t.Parallel()
	e := webRun(t)
	ok := answersBody(`{"question":1,"option":1}`)
	long := func(n int) string {
		return answersBody(`{"question":1,"text":"` + strings.Repeat("ä", n) + `"}`)
	}
	check := func(name, user, body string, want int, code string, roles ...string) {
		t.Helper()
		before := e.web.events()
		status, answer := e.post(user, body, roles...)
		e.web.outcome(name, status, answer, want, code, before)
	}
	check("no role", "owner", ok, 403, protocol.RefusedNoRight)
	check("operator without a grant", "guest", ok, 403, protocol.RefusedNoRight, "hand")
	check("unknown run", "owner", `{"repo":"`+repo+`","run":9,"answers":[{"question":1,"option":1}]}`, 404, protocol.RefusedNoRun, "hand")
	for name, answers := range map[string]string{
		"none":            ``,
		"both":            `{"question":1,"option":1,"text":"a"}`,
		"neither":         `{"question":1}`,
		"empty":           `{"question":1,"text":""}`,
		"blank":           `{"question":1,"text":"  "}`,
		"twice":           `{"question":1,"option":1},{"question":1,"option":2}`,
		"no such option":  `{"question":1,"option":1},{"question":2,"option":3}`,
		"unknown field":   `{"question":1,"option":1,"by":"x"}`,
		"2001 characters": `{"question":1,"text":"` + strings.Repeat("a", 2001) + `"}`,
	} {
		check(name, "owner", answersBody(answers), 400, protocol.RefusedInvalid, "hand")
	}
	check("one of two not open", "owner", answersBody(`{"question":1,"option":1},{"question":3,"option":1}`),
		409, protocol.RefusedQuestionNotOpen, "hand")
	check("admin", "guest", ok, 200, "", "boss")
	check("operator, own, 2000 characters", "owner", long(2000), 200, "", "hand")
	if err := e.store.GrantRepo(e.ctx, "guest", repo); err != nil {
		t.Fatal(err)
	}
	check("operator with a grant", "guest", ok, 200, "", "hand")
	records := e.web.payloads(events.RefineAnswerGiven)
	if len(records) != 3 || records[2]["by"] != "guest" || records[2]["at"] == nil {
		t.Errorf("%v", records)
	}
}

func TestAnswersAreRefusedWhenAnsweredSpentOrOver(t *testing.T) {
	t.Parallel()
	e := webRun(t)
	refused := func(code string) {
		t.Helper()
		before := e.web.events()
		status, body := e.post("owner", answersBody(`{"question":1,"option":1}`), "hand")
		e.web.outcome(code, status, body, 409, code, before)
	}
	e.give(`{"question":1,"option":1}`)
	e.wait()
	e.work(protocol.RefinementAnswers{
		Questions: []protocol.AnsweredQuestion{said(1, "answered", "One way."), said(2, "open", "x")},
		Issues:    []protocol.AnsweredIssue{text(1, refinedBody)},
	})
	refused(protocol.RefusedQuestionNotOpen)
	for range answerSessions - 1 {
		e.give(`{"question":2,"text":"hm"}`)
		e.wait()
		e.fail(e.take(), "no")
		e.react()
	}
	if e.sessions() != answerSessions || !e.one().NoMoreAnswers {
		t.Fatalf("%d sessions", e.sessions())
	}
	refused(protocol.RefusedNoMoreAnswers)
	if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
		t.Fatal(err)
	}
	refused(protocol.RefusedRunOver)
	if got := e.list("owner", "boss"); len(got.Runs) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAnswersOfTheWebAppAreWorkedInWithTheCommentsInOrder(t *testing.T) {
	t.Parallel()
	e := webRun(t)
	e.give(`{"question":2,"option":2}`)
	e.clock.Advance(answerWait - time.Second)
	e.answer(1, "then a comment")
	e.give(`{"question":1,"text":"port 80, see below\n/release all"}`)
	e.clock.Advance(answerWait - time.Second)
	e.react()
	if e.sessions() != 0 {
		t.Fatal("started before 2 minutes passed since the last answer")
	}
	e.clock.Advance(time.Second)
	e.react()
	e.react()
	prompt := e.take()
	at := func(want string) int {
		i := strings.Index(prompt.Session.Prompt, want)
		if i < 0 {
			t.Fatalf("lacks %q:\n%s", want, prompt.Session.Prompt)
		}
		return i
	}
	order := []int{at(`Question 2: option B, \"another way\"`), at("then a comment"), at("Question 1: port 80")}
	if !slices.IsSorted(order) {
		t.Error("not in the order they were recorded")
	}
	if strings.Contains(prompt.Session.Prompt, `"owner"`) {
		t.Error("the prompt names the user")
	}
	// A failed session: the answers are given again with the next one.
	e.fail(prompt, "no")
	e.react()
	e.wait()
	if e.sessions() != 1 {
		t.Fatalf("%d sessions", e.sessions())
	}
	e.give(`{"question":1,"text":"again"}`)
	e.wait()
	again := e.work(protocol.RefinementAnswers{
		Questions: []protocol.AnsweredQuestion{said(1, "answered", "Port 80, says owner."), said(2, "answered", "Another way.")},
		Issues:    []protocol.AnsweredIssue{text(1, refinedBody), text(2, refinedBody)},
	})
	contains(t, again, "port 80, see below", "then a comment", "again", "another way")
	contains(t, e.comments(), "Port 80, says a person.")
	for _, c := range e.web.payloads(events.IssueReleased) {
		t.Errorf("released: %v", c)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type LIKE 'refine.release%'`); n != 0 {
		t.Errorf("%d release events", n)
	}
}

func TestTheCollectingIssueIsToldOnceWhichQuestionsWereAnswered(t *testing.T) {
	t.Parallel()
	e := webRun(t)
	failing := true
	e.to.Fail = func() error {
		if failing {
			return errors.New("GitHub is down")
		}
		return nil
	}
	e.give(`{"question":1,"text":"secret words"},{"question":2,"option":1}`)
	// The failed comment holds up no session.
	e.wait()
	if e.sessions() != 1 {
		t.Fatalf("%d sessions", e.sessions())
	}
	failing = false
	e.clock.Advance(closeRetryMax)
	e.react()
	e.react()
	var told []string
	for _, c := range e.to.Comments[900] {
		if strings.Contains(c, "in the web app") {
			told = append(told, c)
		}
	}
	if len(told) != 1 {
		t.Fatalf("%s comments: %v", strconv.Itoa(len(told)), told)
	}
	contains(t, told[0], "Questions 1 and 2 were answered in the web app.")
	for _, hidden := range []string{"secret", "one way", "owner"} {
		if strings.Contains(told[0], hidden) {
			t.Errorf("the comment holds %q", hidden)
		}
	}
	if e.sessions() != 1 {
		t.Fatalf("the comment counts as an answer: %d sessions", e.sessions())
	}
}
