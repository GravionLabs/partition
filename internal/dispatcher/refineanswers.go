// The answers in a collecting issue (#513): a person answers the open questions
// of a refine run in comments, which the source records. Two minutes after the
// last one a task of the kind refine-answers works all answers not worked in
// into the texts, one session per run at a time. What it gave is one event of
// the run with the new versions and their comments, from which the collecting
// issue is written as that of the run.

package dispatcher

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// EventRefineAnswered records what one session made of the answers of a run,
// or that it failed.
const EventRefineAnswered = "refine.answered"

const (
	// answerWait is the time from the last answer to the session.
	answerWait = 2 * time.Minute
	// answerSessions is the number of sessions of a run; after them it takes
	// no more answers.
	answerSessions = 10
)

// refineAnswered is the payload of EventRefineAnswered.
type refineAnswered struct {
	Repo string `json:"repo"`
	Run  int    `json:"run"`
	// Round counts the sessions of the run from 1.
	Round  int    `json:"round"`
	Task   string `json:"task"`
	Failed bool   `json:"failed,omitempty"`
	// Comments are the answers the session was given.
	Comments  []int64                          `json:"comments"`
	Questions []answeredQuestion               `json:"questions,omitempty"`
	New       []protocol.NewRefinementQuestion `json:"new_questions,omitempty"`
	// Versions are the new texts, as those of EventRefineVersion with Text.
	Versions []refineShowRecord `json:"versions,omitempty"`
}

type answeredQuestion struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Text   string `json:"text"`
}

// runQuestion is a question of a run with what became of it.
type runQuestion struct {
	number, issue int
	question      protocol.RefinementQuestion
	// state is empty as long as no session spoke of the question.
	state, text string
}

func (q runQuestion) open() bool { return q.state != protocol.QuestionAnswered }

// runQuestions numbers the questions of the tasks through the run and then,
// with the next numbers, those the answers led to.
func runQuestions(entries []refineEntry, answered []refineAnswered) []runQuestion {
	var out []runQuestion
	add := func(issue int, q protocol.RefinementQuestion) {
		out = append(out, runQuestion{number: len(out) + 1, issue: issue, question: q})
	}
	for _, e := range entries {
		if e.first == nil {
			continue
		}
		for _, q := range e.first.Questions {
			add(e.number, q)
		}
	}
	for _, a := range answered {
		for _, q := range a.Questions {
			if q.Number >= 1 && q.Number <= len(out) {
				out[q.Number-1].state, out[q.Number-1].text = q.State, q.Text
			}
		}
		for _, q := range a.New {
			add(q.Issue, q.RefinementQuestion)
		}
	}
	return out
}

// answerComments returns the answers of a run, the comments of the collecting
// issue and those of the web app, in the order they were recorded.
func answerComments(ctx context.Context, s *store.Store, repo string, run, collecting int) ([]refineReply, error) {
	all, err := s.RepoEventsSince(ctx, events.SourceGitHub, events.RefineCommented, time.Time{})
	if err != nil {
		return nil, err
	}
	given, err := givenAnswers(ctx, s, repo, run)
	if err != nil {
		return nil, err
	}
	var out []refineReply
	for _, ev := range all {
		var c events.RefineComment
		if err := json.Unmarshal(ev.Payload, &c); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if !strings.EqualFold(c.Repo, repo) || c.Issue != collecting || !isAnswer(c.Text) {
			continue
		}
		for len(given) > 0 && given[0].position < ev.Position {
			out, given = append(out, given[0].replies()...), given[1:]
		}
		out = append(out, refineReply{RefineComment: c, typed: c.Text})
	}
	for _, g := range given {
		out = append(out, g.replies()...)
	}
	return out, nil
}

var releaseCommand = regexp.MustCompile(`^[ \t]*/release([ \t]|$)`)

// isAnswer says whether a comment holds more than release lines.
func isAnswer(text string) bool {
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) != "" && !releaseCommand.MatchString(line) {
			return true
		}
	}
	return false
}

var namedIssue = regexp.MustCompile(`(?:^|[^\w/#])#([1-9][0-9]{0,9})\b`)

// namedIssues are the issues of the run an answer names as #<n>.
func namedIssues(run *refineRun, answers []refineReply) []int {
	named := map[int]bool{}
	for _, a := range answers {
		for _, m := range namedIssue.FindAllStringSubmatch(a.typed, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				named[n] = true
			}
		}
	}
	var out []int
	for _, t := range run.issues {
		if named[t.Number] {
			out = append(out, t.Number)
		}
	}
	return out
}

// answerTasks returns the tasks of a run that work in answers, by their round.
func answerTasks(ctx context.Context, s *store.Store, run *refineRun) (map[int]store.CauseTask, error) {
	prefix := "run-" + strconv.Itoa(run.number) + "/answers-"
	all, err := s.CauseTasks(ctx, run.repo, flow.KindRefineAnswers, flow.EventTaskRequested, prefix)
	if err != nil {
		return nil, err
	}
	tasks := map[int]store.CauseTask{}
	for _, t := range all {
		round, err := strconv.Atoi(strings.TrimPrefix(t.Cause, prefix))
		if err != nil {
			return nil, fmt.Errorf("%s: the cause %q has no round", t.Ref, t.Cause)
		}
		tasks[round] = t
	}
	return tasks, nil
}

// dropAnswerTasks takes back the sessions of a discarded run.
func (r *Reactor) dropAnswerTasks(ctx context.Context, run *refineRun) error {
	tasks, err := answerTasks(ctx, r.store, run)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if !slices.Contains(flow.TaskSteps(), t.Step) {
			if err := DropTask(ctx, r.store, t.Ref); err != nil {
				return err
			}
		}
	}
	return nil
}

// advanceAnswers records what the sessions of the runs made of the answers and
// starts those that are due.
func (r *Reactor) advanceAnswers(ctx context.Context) error {
	if r.refinements == nil {
		return nil
	}
	runs, err := refineRuns(ctx, r.store)
	if err != nil {
		return err
	}
	var failed error
	for _, run := range runs {
		if !run.ready || run.closed || run.discarded {
			continue
		}
		// A comment that fails does not hold up the session.
		for _, step := range []struct {
			name string
			do   func(context.Context, *refineRun) error
		}{{"web answers of ", r.noteGivenAnswers}, {"answers of ", r.advanceAnswer}} {
			if err := r.tryAnswers(ctx, step.name+run.name(), run, step.do); err != nil {
				failed = errors.Join(failed, err)
			}
		}
	}
	return failed
}

// tryAnswers runs one step of a run unless its last failure on GitHub is too
// young.
func (r *Reactor) tryAnswers(ctx context.Context, name string, run *refineRun, do func(context.Context, *refineRun) error) error {
	r.mu.Lock()
	wait := r.refineRetries[name]
	r.mu.Unlock()
	if r.now().Before(wait.at) {
		return nil
	}
	err := do(ctx, run)
	var tracker *refineTrackerError
	switch {
	case errors.As(err, &tracker):
		r.log.Warn("working in the answers failed", "repo", run.repo, "run", run.number, "error", err)
		r.mu.Lock()
		next := min(max(2*wait.wait, closeRetry), closeRetryMax)
		r.refineRetries[name] = retry{at: r.now().Add(next), wait: next}
		r.mu.Unlock()
	case err != nil:
		return fmt.Errorf("the %s: %w", name, err)
	default:
		r.mu.Lock()
		delete(r.refineRetries, name)
		r.mu.Unlock()
	}
	return nil
}

func (r *Reactor) advanceAnswer(ctx context.Context, run *refineRun) error {
	ctx, set := r.pin(ctx)
	listed, err := r.store.RefineRunEvents(ctx, store.SourceDispatcher, run.repo, run.number, EventRefineListed)
	if err != nil || len(listed) == 0 {
		return err
	}
	var at refineShowRecord
	if err := json.Unmarshal(listed[0].Payload, &at); err != nil {
		return fmt.Errorf("event %d: %w", listed[0].Position, err)
	}
	answers, err := answerComments(ctx, r.store, run.repo, run.number, at.Collecting)
	if err != nil {
		return err
	}
	tasks, err := answerTasks(ctx, r.store, run)
	if err != nil || len(answers) == 0 && len(tasks) == 0 {
		return err
	}
	// The log of the run holds its texts: it is read only when something may
	// have changed since there was nothing to do.
	seen := strconv.Itoa(len(answers)) + "/" + strconv.Itoa(len(tasks))
	r.mu.Lock()
	idle := r.refineIdle[run.name()] == seen
	r.mu.Unlock()
	if idle {
		return nil
	}
	log, err := readRefineShown(ctx, r.store, run.repo, run.number)
	if err != nil || log.last == nil {
		return err
	}
	recorded, tried, worked := map[int]bool{}, map[int64]bool{}, map[int64]bool{}
	for _, a := range log.answered {
		recorded[a.Round] = true
		for _, id := range a.Comments {
			tried[id] = true
			if !a.Failed {
				worked[id] = true
			}
		}
	}
	for round := 1; round <= len(tasks); round++ {
		task, ok := tasks[round]
		if !ok || recorded[round] {
			continue
		}
		if !slices.Contains(flow.TaskSteps(), task.Step) {
			return nil
		}
		// The next pass looks again, with the new record.
		return r.recordAnswered(ctx, run, log, round, task)
	}

	var pending []refineReply
	fresh, last := false, time.Time{}
	for _, a := range answers {
		if worked[a.ID] {
			continue
		}
		pending = append(pending, a)
		fresh = fresh || !tried[a.ID]
		if a.At.After(last) {
			last = a.At
		}
	}
	// After a failed session only a new answer starts the next one.
	if !fresh || len(tasks) >= answerSessions {
		r.mu.Lock()
		r.refineIdle[run.name()] = seen
		r.mu.Unlock()
		return nil
	}
	// A repository that is switched off starts nothing: the answers wait.
	if r.now().Sub(last) < answerWait || !set.Accepting(run.repo) {
		return nil
	}
	entries, err := r.refineEntries(ctx, run, log)
	if err != nil {
		return err
	}
	input, scope, err := answerInput(run, listedEntries(entries), log, pending)
	if err != nil {
		return err
	}
	round := len(tasks) + 1
	ref, _, err := StartTask(ctx, r.store, r.flows, TaskRequest{
		Kind: flow.KindRefineAnswers, Repo: run.repo,
		Cause: "run-" + strconv.Itoa(run.number) + "/answers-" + strconv.Itoa(round),
		Input: input, Answers: &scope,
	})
	if err != nil {
		return err
	}
	r.log.Info("working in the answers", "repo", run.repo, "run", run.number, "task", ref.String(), "answers", len(pending))
	return nil
}

// answerInput is what the session is given, as JSON, in which a text cannot
// hold the marks around it since < and > are escaped, and what its result is
// held to.
func answerInput(run *refineRun, entries []refineEntry, log refineShown, pending []refineReply) (string, protocol.AnswerScope, error) {
	type question struct {
		Number int `json:"number"`
		Issue  int `json:"issue"`
		protocol.RefinementQuestion
		State    string `json:"state"`
		Decision string `json:"decision,omitempty"`
		Unclear  string `json:"unclear,omitempty"`
	}
	type version struct {
		Issue int `json:"issue"`
		// Missing says that there is no version: the task of the issue failed.
		Missing   bool                      `json:"missing,omitempty"`
		Title     string                    `json:"title,omitempty"`
		Body      string                    `json:"body,omitempty"`
		Blockers  []string                  `json:"blockers,omitempty"`
		Size      string                    `json:"size,omitempty"`
		SameFiles []string                  `json:"same_files,omitempty"`
		Parts     []protocol.RefinementPart `json:"parts,omitempty"`
	}
	type answer struct {
		At   time.Time `json:"at"`
		Text string    `json:"text"`
	}
	data := struct {
		Questions []question `json:"questions"`
		Versions  []version  `json:"versions"`
		Answers   []answer   `json:"answers"`
	}{Questions: []question{}}
	// An issue the collecting issue does not list takes no answer.
	var scope protocol.AnswerScope
	for _, n := range namedIssues(run, pending) {
		if log.lists(n) {
			scope.Named = append(scope.Named, n)
		}
	}
	for _, q := range runQuestions(entries, log.answered) {
		out := question{Number: q.number, Issue: q.issue, RefinementQuestion: q.question, State: protocol.QuestionOpen}
		switch q.state {
		case protocol.QuestionAnswered:
			out.State, out.Decision = q.state, q.text
		case protocol.QuestionOpen:
			out.Unclear = q.text
		}
		data.Questions = append(data.Questions, out)
		scope.Questions = append(scope.Questions, protocol.ScopeQuestion{Number: q.number, Issue: q.issue, Open: q.open()})
	}
	for _, e := range entries {
		scope.Issues = append(scope.Issues, e.number)
		v := version{Issue: e.number, Missing: e.result == nil}
		if r := e.result; r != nil {
			v.Title, v.Body, v.Blockers, v.Size, v.SameFiles, v.Parts = r.Title, r.Body, r.Blockers, r.Size, r.SameFiles, r.Parts
		}
		data.Versions = append(data.Versions, v)
	}
	for _, a := range pending {
		scope.Comments = append(scope.Comments, a.ID)
		data.Answers = append(data.Answers, answer{At: a.At, Text: a.Text})
	}
	out, err := json.MarshalIndent(data, "", " ")
	if err != nil {
		return "", scope, err
	}
	return "<data>\n" + string(out) + "\n</data>", scope, nil
}

// answerResult reads what a task was given and, when it is done, its result.
func answerResult(ctx context.Context, s *store.Store, task store.CauseTask) (protocol.AnswerScope, *protocol.RefinementAnswers, string, error) {
	var scope protocol.AnswerScope
	var result *protocol.RefinementAnswers
	reason := ""
	all, err := s.EventsAfter(ctx, task.Ref, 0)
	if err != nil {
		return scope, nil, "", err
	}
	for _, ev := range all {
		if ev.Source != store.SourceDispatcher {
			continue
		}
		var p struct {
			Answers *protocol.AnswerScope `json:"answers"`
			Reason  string                `json:"reason"`
			Result  json.RawMessage       `json:"result"`
		}
		switch ev.Type {
		case flow.EventTaskRequested, flow.EventStepChanged, store.EventJobResult:
		default:
			continue
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return scope, nil, "", fmt.Errorf("event %d: %w", ev.Position, err)
		}
		switch {
		case ev.Type == flow.EventTaskRequested && p.Answers != nil:
			scope = *p.Answers
		case ev.Type == flow.EventStepChanged:
			reason = p.Reason
		case ev.Type == store.EventJobResult && task.Step == flow.StepDone:
			// Only the result the flow took counts: the last one.
			result = &protocol.RefinementAnswers{}
			if err := json.Unmarshal(p.Result, result); err != nil {
				result = nil
			}
		}
	}
	if task.Step == flow.StepDone && result == nil {
		return scope, nil, "", fmt.Errorf("%s is done and has no result", task.Ref)
	}
	return scope, result, reason, nil
}

// recordAnswered records one ended session with the new versions, after the
// comment that says that it failed or that it was the last one.
func (r *Reactor) recordAnswered(ctx context.Context, run *refineRun, log refineShown, round int, task store.CauseTask) error {
	scope, result, reason, err := answerResult(ctx, r.store, task)
	if err != nil {
		return err
	}
	record := refineAnswered{Repo: run.repo, Run: run.number, Round: round, Task: task.Ref.String(),
		Failed: result == nil, Comments: scope.Comments}
	if result != nil {
		if err := r.answeredVersions(ctx, run, log, scope, *result, &record); err != nil {
			return err
		}
	}
	var say []block
	if record.Failed {
		say = append(say, plain("The session that worked in the answers failed: the versions before stay."),
			code("text", cut(cmp.Or(oneLine(reason), "no reason was given"), refineReason)))
		if round < answerSessions {
			say = append(say, plain("The next answer tries again, with these answers too."))
		}
	}
	if round >= answerSessions {
		say = append(say, plain("This run takes no more answers: "+strconv.Itoa(answerSessions)+
			" sessions have worked on them. Release what is good, or end the run with `partition refine discard`."))
	}
	if len(say) > 0 {
		for _, c := range refinementComments(run.number, "answers="+strconv.Itoa(round), "Answers", say) {
			if err := r.refinements.CommentRefinement(ctx, run.repo, log.collecting, c); err != nil {
				return &refineTrackerError{err}
			}
		}
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if _, _, err := r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: run.key("refine-answered") + "/" + strconv.Itoa(round),
		Type: EventRefineAnswered, Payload: data,
	}); err != nil {
		return err
	}
	// The collecting issue is written at once, and what is clear now.
	r.mu.Lock()
	delete(r.refineIdle, "the writes of "+run.name())
	delete(r.refineRead, run.name())
	r.mu.Unlock()
	return nil
}

// answeredVersions fills the record with what the result says about the
// questions and with the next version of each text it changes. The decisions
// are written into the texts by the dispatcher, not taken from the session.
func (r *Reactor) answeredVersions(ctx context.Context, run *refineRun, log refineShown, scope protocol.AnswerScope,
	result protocol.RefinementAnswers, record *refineAnswered) error {
	ctx, set := r.pin(ctx)
	write, split := set.RefineWrites(run.repo)
	entries, err := r.refineEntries(ctx, run, log)
	if err != nil {
		return err
	}
	entries = listedEntries(entries)
	answers, err := answerComments(ctx, r.store, run.repo, run.number, log.collecting)
	if err != nil {
		return err
	}
	var authors []string
	for _, a := range answers {
		authors = append(authors, a.Author)
	}
	before := runQuestions(entries, log.answered)
	date := r.now().UTC().Format(time.DateOnly)
	decisions := map[int][]string{}
	for _, q := range result.Questions {
		record.Questions = append(record.Questions, answeredQuestion(q))
		if q.State != protocol.QuestionAnswered || q.Number < 1 || q.Number > len(before) {
			continue
		}
		was := before[q.Number-1]
		if !was.open() && was.text == q.Text {
			continue
		}
		decisions[was.issue] = append(decisions[was.issue], "- "+date+": "+nameless(q.Text, authors))
	}
	for _, q := range result.NewQuestions {
		if !log.released[q.Issue] && !log.asked[q.Issue] {
			record.New = append(record.New, q)
		}
	}
	for _, v := range result.Issues {
		i := slices.IndexFunc(entries, func(e refineEntry) bool { return e.number == v.Issue })
		if i < 0 {
			continue
		}
		// A released issue, or one about to be, gets no new version.
		if log.released[v.Issue] || log.asked[v.Issue] {
			continue
		}
		e := entries[i]
		previous, read := e.now.Body, e.taken
		if e.result != nil {
			previous, read = e.result.Body, e.result.TextSHA256
		}
		next := protocol.Refinement{Verdict: protocol.RefinementChanged, TextSHA256: read, Title: v.Title,
			Body: withDecisions(previous, v.Body, decisions[v.Issue]), Blockers: v.Blockers, Size: v.Size,
			SameFiles: v.SameFiles, Parts: v.Parts, Questions: []protocol.RefinementQuestion{}}
		// Part 1 is what a release writes into the issue, so it keeps the
		// decisions too.
		if len(next.Parts) > 0 {
			held := previous
			if e.result != nil && len(e.result.Parts) > 0 {
				held = e.result.Parts[0].Body
			}
			next.Parts = slices.Clone(next.Parts)
			next.Parts[0].Body = withDecisions(held, next.Parts[0].Body, decisions[v.Issue])
		}
		if e.result != nil && sameText(next, *e.result) {
			continue
		}
		e.result = &next
		number := log.versions[v.Issue].Version + 1
		record.Versions = append(record.Versions, refineShowRecord{Repo: run.repo, Run: run.number, Issue: v.Issue,
			Direct:  write && (len(next.Parts) == 0 || split) && e.writing.done == nil,
			Version: number, SHA256: versionSHA256(next), Comments: versionComments(run.number, number, e), Text: &next})
	}
	return nil
}

// sameText says whether two versions have the same title, body, blockers,
// size, issues with the same files and parts. The form of the line ends of the
// body and those at its end do not count.
func sameText(a, b protocol.Refinement) bool {
	body := func(s string) string { return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n") }
	return a.Title == b.Title && body(a.Body) == body(b.Body) && slices.Equal(a.Blockers, b.Blockers) &&
		a.Size == b.Size && slices.Equal(a.SameFiles, b.SameFiles) && slices.EqualFunc(a.Parts, b.Parts, samePart)
}

func samePart(a, b protocol.RefinementPart) bool {
	return a.Title == b.Title && strings.TrimRight(strings.ReplaceAll(a.Body, "\r\n", "\n"), "\n") ==
		strings.TrimRight(strings.ReplaceAll(b.Body, "\r\n", "\n"), "\n") && slices.Equal(a.Blockers, b.Blockers)
}

var (
	// The last label of an address is of letters, so that a version as in
	// checkout@v4.1.2 is none.
	mailAddress = regexp.MustCompile(`[\p{L}\p{N}._%+-]+@([\p{L}\p{N}-]+\.)+(xn--[A-Za-z0-9-]+|\p{L}{2,})`)
	// A version as in checkout@v4 is no mention. A name with a slash is taken
	// for a scoped package, which looks like a team.
	mention = regexp.MustCompile(`(^|[^A-Za-z0-9_./-])@[A-Za-z0-9][A-Za-z0-9-]*(/[A-Za-z0-9_.-]*[A-Za-z0-9_-])?`)
)

// nameless takes the addresses, the mentions and the logins of the persons who
// answered out of a decision.
func nameless(text string, logins []string) string {
	text = mailAddress.ReplaceAllString(text, "an address")
	text = mention.ReplaceAllStringFunc(text, func(m string) string {
		if strings.Contains(m[strings.Index(m, "@"):], "/") {
			return m
		}
		return mention.ReplaceAllString(m, "${1}a person")
	})
	for _, l := range logins {
		if l != "" {
			text = regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(l)+`\b`).ReplaceAllString(text, "a person")
		}
	}
	return text
}

var (
	decisionsHeading = regexp.MustCompile(`(?i)^##[ \t]+Decisions[ \t]*:?[ \t]*$`)
	sectionHeading   = regexp.MustCompile(`^#{1,2}[ \t]`)
)

// splitDecisions separates the lines of the sections `## Decisions` from the
// rest of a body; a heading in a code block is none.
func splitDecisions(body string) (rest, decisions string) {
	var out, in []string
	inside, fence := false, ""
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case fence != "":
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
		case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
			fence = trimmed[:3]
		case decisionsHeading.MatchString(line):
			inside = true
			continue
		case sectionHeading.MatchString(line):
			inside = false
		}
		if inside {
			in = append(in, line)
		} else {
			out = append(out, line)
		}
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n"), strings.Trim(strings.Join(in, "\n"), "\n")
}

// withDecisions is the next body with the decisions of the previous one and the
// new lines under `## Decisions`, whatever the next one says there.
func withDecisions(previous, next string, lines []string) string {
	rest, _ := splitDecisions(next)
	_, held := splitDecisions(previous)
	if held != "" {
		lines = append([]string{held}, lines...)
	}
	if len(lines) == 0 {
		return rest + "\n"
	}
	return rest + "\n\n## Decisions\n\n" + strings.Join(lines, "\n") + "\n"
}

// CollectingIssues returns the collecting issues of a repository whose comments
// are read: those of the runs that are not closed.
func CollectingIssues(ctx context.Context, s *store.Store, repo string) ([]int, error) {
	return s.CollectingIssues(ctx, store.SourceDispatcher, repo, EventRefineListed, EventRefineClosed)
}
