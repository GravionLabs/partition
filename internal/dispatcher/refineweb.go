// The questions of refine runs in the web app (#1391): GET
// /v1/refine-questions lists them from the store alone, POST /v1/refine-answers
// records the answers of a person as one event, which the session on answers is
// given together with the comments, and the collecting issue is told which
// questions were answered, without who and what.

package dispatcher

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// EventRefineAnswerNoted records that the collecting issue was told of the
// answers of one event of the web app.
const EventRefineAnswerNoted = "refine.answer_noted"

// refineReply is an answer for a session, of a comment or of the web app.
type refineReply struct {
	events.RefineComment
	// typed is what the person wrote, in which an issue can be named.
	typed string
}

// givenEvent is an event of the answers of the web app.
type givenEvent struct {
	events.RefineAnswersGiven
	position int64
}

// replies are the answers of the event. Their ids are negative, so that none is
// that of a comment of GitHub.
func (g givenEvent) replies() []refineReply {
	var out []refineReply
	for i, a := range g.Answers {
		text := "Question " + strconv.Itoa(a.Question) + ": "
		if a.Option > 0 {
			text += "option " + string(rune('A'+a.Option-1)) + ", " + strconv.Quote(a.Chosen)
		} else {
			text += a.Text
		}
		out = append(out, refineReply{typed: a.Text, RefineComment: events.RefineComment{
			Repo: g.Repo, ID: -(g.position<<8 | int64(i)), Author: g.By, Text: text, At: g.At,
		}})
	}
	return out
}

func givenAnswers(ctx context.Context, s refineRunStore, repo string, run int) ([]givenEvent, error) {
	all, err := s.RefineRunEvents(ctx, store.SourceDispatcher, repo, run, events.RefineAnswerGiven)
	if err != nil {
		return nil, err
	}
	out := make([]givenEvent, 0, len(all))
	for _, ev := range all {
		g := givenEvent{position: ev.Position}
		if err := json.Unmarshal(ev.Payload, &g.RefineAnswersGiven); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		out = append(out, g)
	}
	return out, nil
}

// unnoted are the events of the web app the collecting issue was not told of.
func unnoted(ctx context.Context, s *store.Store, run *refineRun) ([]givenEvent, error) {
	given, err := givenAnswers(ctx, s, run.repo, run.number)
	if err != nil {
		return nil, err
	}
	var out []givenEvent
	for _, g := range given {
		done, err := s.EventByKey(ctx, store.SourceDispatcher, notedKey(run, g))
		if err != nil {
			return nil, err
		}
		if done == nil {
			out = append(out, g)
		}
	}
	return out, nil
}

func notedKey(run *refineRun, g givenEvent) string {
	return run.key("refine-answer-noted") + "/" + strconv.FormatInt(g.position, 10)
}

// noteGivenAnswers names in the collecting issue the questions answered in the
// web app. The first line of the comment keeps a second try from writing it
// twice.
func (r *Reactor) noteGivenAnswers(ctx context.Context, run *refineRun) error {
	given, err := unnoted(ctx, r.store, run)
	if err != nil || len(given) == 0 {
		return err
	}
	log, err := readRefineShown(ctx, r.store, run.repo, run.number)
	if err != nil || log.collecting == 0 {
		return err
	}
	for _, g := range given {
		var numbers []string
		for _, a := range g.Answers {
			numbers = append(numbers, strconv.Itoa(a.Question))
		}
		line := "Question " + numbers[0] + " was answered in the web app."
		if n := len(numbers); n > 1 {
			line = "Questions " + strings.Join(numbers[:n-1], ", ") + " and " + numbers[n-1] + " were answered in the web app."
		}
		for _, c := range refinementComments(run.number, "web="+strconv.FormatInt(g.position, 10), "Answers", []block{plain(line)}) {
			if err := r.refinements.CommentRefinement(ctx, run.repo, log.collecting, c); err != nil {
				return &refineTrackerError{err}
			}
		}
		data, err := json.Marshal(refineShowRecord{Repo: run.repo, Run: run.number})
		if err != nil {
			return err
		}
		if _, _, err := r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
			Source: store.SourceDispatcher, Key: notedKey(run, g), Type: EventRefineAnswerNoted, Payload: data,
		}); err != nil {
			return err
		}
	}
	return nil
}

// answerRefine records the answers of the user by to questions of a run, all or
// none. A refusal is an *IssueRefusal. The item is the collecting issue.
func (p *issueRequests) answerRefine(ctx context.Context, request protocol.RefineAnswersRequest, by string) (protocol.RefineAnswersResponse, store.ItemRef, error) {
	var out protocol.RefineAnswersResponse
	var item store.ItemRef
	runs, err := refineRuns(ctx, p.store)
	if err != nil {
		return out, item, err
	}
	i := slices.IndexFunc(runs, func(r *refineRun) bool { return strings.EqualFold(r.repo, request.Repo) && r.number == request.Run })
	if i < 0 {
		return out, item, refuseIssue(http.StatusNotFound, protocol.RefusedNoRun)
	}
	run := runs[i]
	if !run.open() {
		return out, item, refuseIssue(http.StatusConflict, protocol.RefusedRunOver)
	}
	log, err := readRefineShown(ctx, p.store, run.repo, run.number)
	if err != nil {
		return out, item, err
	}
	tasks, err := answerTasks(ctx, p.store, run)
	if err != nil {
		return out, item, err
	}
	if len(tasks) >= answerSessions {
		return out, item, refuseIssue(http.StatusConflict, protocol.RefusedNoMoreAnswers)
	}
	entries, err := storedEntries(ctx, p.store, run, log)
	if err != nil {
		return out, item, err
	}
	questions := runQuestions(listedEntries(entries), log.answered)
	given := events.RefineAnswersGiven{Repo: run.repo, Run: run.number, By: by, At: p.now().UTC()}
	out = protocol.RefineAnswersResponse{Version: protocol.ReadVersion, Repo: run.repo, Run: run.number}
	for _, a := range request.Answers {
		if !run.ready || log.collecting == 0 || a.Question > len(questions) || !questions[a.Question-1].open() {
			return out, item, refuseIssue(http.StatusConflict, protocol.RefusedQuestionNotOpen)
		}
		q := questions[a.Question-1]
		answer := events.RefineGivenAnswer{Question: q.number, Issue: q.issue, Option: a.Option, Text: a.Text}
		if a.Option > 0 {
			if a.Option > len(q.question.Options) {
				return out, item, refuseIssue(http.StatusBadRequest, protocol.RefusedInvalid)
			}
			answer.Chosen = q.question.Options[a.Option-1]
		}
		given.Answers = append(given.Answers, answer)
		out.Questions = append(out.Questions, q.number)
	}
	data, err := json.Marshal(given)
	if err != nil {
		return out, item, err
	}
	// Two requests of the same time are two events.
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return out, item, err
	}
	if _, _, err := p.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: run.key("refine-answer-given") + "/" + hex.EncodeToString(id[:]),
		Type: events.RefineAnswerGiven, Payload: data,
	}); err != nil {
		return out, item, err
	}
	return out, store.ItemRef{Repo: run.repo, Number: log.collecting}, nil
}

// refineAnswersHandler serves POST /v1/refine-answers, with the rights of the
// writes on an issue.
func (p *issueRequests) refineAnswersHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return issueHandlerUpTo(p, verifier, protocol.MaxRefineAnswerBytes, protocol.DecodeRefineAnswers,
		func(r protocol.RefineAnswersRequest) string { return r.Repo }, p.answerRefine)
}

// writeRefineQuestions answers GET /v1/refine-questions: the open runs with an
// open question of the repositories whose open issues the reader may read.
func (p *issueRequests) writeRefineQuestions(w http.ResponseWriter, r *http.Request, reader store.Reader, operator bool) {
	out, err := p.refineQuestions(r.Context(), reader, operator)
	if err != nil {
		p.callers.internal(w, r, err)
		return
	}
	writeFresh(w, r, out)
}

func (p *issueRequests) refineQuestions(ctx context.Context, reader store.Reader, operator bool) (protocol.ReadRefineQuestions, error) {
	out := protocol.ReadRefineQuestions{Version: protocol.ReadVersion, Runs: []protocol.ReadRefineRun{}}
	runs, err := refineRuns(ctx, p.store)
	if err != nil {
		return out, err
	}
	set := p.repositories()
	for _, run := range runs {
		if !run.ready || !run.open() {
			continue
		}
		name, err := openRepo(ctx, p.store, set, reader, operator, run.repo)
		if err != nil {
			return out, err
		}
		if name == "" {
			continue
		}
		read, err := p.refineRunQuestions(ctx, run)
		if err != nil {
			return out, err
		}
		if len(read.Questions) > 0 {
			read.Repo = name
			out.Runs = append(out.Runs, read)
		}
	}
	slices.SortFunc(out.Runs, func(a, b protocol.ReadRefineRun) int {
		return cmp.Or(strings.Compare(a.Repo, b.Repo), cmp.Compare(a.Run, b.Run))
	})
	return out, nil
}

func (p *issueRequests) refineRunQuestions(ctx context.Context, run *refineRun) (protocol.ReadRefineRun, error) {
	out := protocol.ReadRefineRun{Run: run.number, Issues: []protocol.ReadRefineIssue{}}
	log, err := readRefineShown(ctx, p.store, run.repo, run.number)
	if err != nil || log.collecting == 0 {
		return out, err
	}
	out.Collecting = log.collecting
	entries, err := storedEntries(ctx, p.store, run, log)
	if err != nil {
		return out, err
	}
	entries = listedEntries(entries)
	tasks, err := answerTasks(ctx, p.store, run)
	if err != nil {
		return out, err
	}
	out.NoMoreAnswers = len(tasks) >= answerSessions
	answers, err := answerComments(ctx, p.store, run.repo, run.number, log.collecting)
	if err != nil {
		return out, err
	}
	worked := map[int64]bool{}
	for _, a := range log.answered {
		for _, id := range a.Comments {
			worked[id] = worked[id] || !a.Failed
		}
	}
	out.CommentPending = slices.ContainsFunc(answers, func(a refineReply) bool { return a.ID > 0 && !worked[a.ID] })
	given, err := givenAnswers(ctx, p.store, run.repo, run.number)
	if err != nil {
		return out, err
	}
	pending := map[int]bool{}
	for _, g := range given {
		for i, reply := range g.replies() {
			if !worked[reply.ID] {
				pending[g.Answers[i].Question] = true
			}
		}
	}
	asked := map[int]bool{}
	for _, q := range runQuestions(entries, log.answered) {
		if !q.open() {
			continue
		}
		read := protocol.ReadRefineQuestion{Number: q.number, Issue: q.issue, RefinementQuestion: q.question, Pending: pending[q.number]}
		if q.state == protocol.QuestionOpen {
			read.Unclear = q.text
		}
		out.Questions = append(out.Questions, read)
		asked[q.issue] = true
	}
	for _, e := range entries {
		if asked[e.number] && e.result != nil {
			out.Issues = append(out.Issues, protocol.ReadRefineIssue{
				Issue: e.number, Title: e.result.Title, Body: e.result.Body, Parts: e.result.Parts,
			})
		}
	}
	return out, nil
}
