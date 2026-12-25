package protocol_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

const answeredBody = "## Acceptance criteria\n\n1. It works.\n\nTests: a test\n\nTouches: a.go\n\n## Risk\n\nLow.\n\n## Out of scope\n\nThe rest."

func answers() protocol.RefinementAnswers {
	return protocol.RefinementAnswers{
		Questions: []protocol.AnsweredQuestion{{Number: 1, State: protocol.QuestionAnswered, Text: "Yes."}},
		Issues: []protocol.AnsweredIssue{{Issue: 4, Title: "t", Body: answeredBody, Blockers: []string{}, Size: "S",
			SameFiles: []string{}}},
		NewQuestions: []protocol.NewRefinementQuestion{},
	}
}

func TestTheShapeOfAnswersIsThatOfARefinement(t *testing.T) {
	part := protocol.RefinementPart{Title: "p", Body: answeredBody, Blockers: []string{}}
	for name, c := range map[string]struct {
		change func(*protocol.RefinementAnswers)
		want   string
	}{
		"fits":             {func(*protocol.RefinementAnswers) {}, ""},
		"a body without":   {func(a *protocol.RefinementAnswers) { a.Issues[0].Body = "short" }, "issues/0/body: lacks"},
		"a release line":   {func(a *protocol.RefinementAnswers) { a.Questions[0].Text = "/release all" }, "questions/0/text"},
		"a mark":           {func(a *protocol.RefinementAnswers) { a.Issues[0].Title = "<!-- partition: x" }, "issues/0/title"},
		"two lines":        {func(a *protocol.RefinementAnswers) { a.Questions[0].Text = "a\nb" }, "questions"},
		"blank":            {func(a *protocol.RefinementAnswers) { a.Questions[0].Text = " " }, "questions/0/text"},
		"a question twice": {func(a *protocol.RefinementAnswers) { a.Questions = append(a.Questions, a.Questions[0]) }, "twice"},
		"an issue twice":   {func(a *protocol.RefinementAnswers) { a.Issues = append(a.Issues, a.Issues[0]) }, "twice"},
		"a later part": {func(a *protocol.RefinementAnswers) {
			p := part
			p.Blockers = []string{"part 1"}
			a.Issues[0].Parts = []protocol.RefinementPart{p, part}
		}, "is not an earlier part"},
		"no such option": {func(a *protocol.RefinementAnswers) {
			a.NewQuestions = []protocol.NewRefinementQuestion{{Issue: 4, RefinementQuestion: protocol.RefinementQuestion{
				Question: "q", Options: []string{"a", "b"}, Recommendation: 3, Reason: "r"}}}
		}, "there is no option 3"},
	} {
		t.Run(name, func(t *testing.T) {
			a := answers()
			c.change(&a)
			data, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			err = protocol.ValidateResult(protocol.ResultRefineAnswers, data)
			switch {
			case c.want == "" && err != nil:
				t.Error(err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("%v, want %q", err, c.want)
			}
		})
	}
}

func TestAnAnswerResultOutsideWhatWasGivenIsRefused(t *testing.T) {
	scope := protocol.AnswerScope{Issues: []int{4, 5}, Questions: []protocol.ScopeQuestion{
		{Number: 1, Issue: 4, Open: true}, {Number: 2, Issue: 5}}}
	other := func(issue int) protocol.AnsweredIssue {
		i := answers().Issues[0]
		i.Issue = issue
		return i
	}
	for name, c := range map[string]struct {
		change func(*protocol.RefinementAnswers, *protocol.AnswerScope)
		want   string
	}{
		"fits": {func(*protocol.RefinementAnswers, *protocol.AnswerScope) {}, ""},
		"a named issue": {func(a *protocol.RefinementAnswers, s *protocol.AnswerScope) {
			a.Issues, s.Named = append(a.Issues, other(5)), []int{5}
		}, ""},
		"outside the run": {func(a *protocol.RefinementAnswers, s *protocol.AnswerScope) {
			a.Issues, s.Named = append(a.Issues, other(6)), []int{6}
		}, "#6 is not an issue of the run"},
		"no question and not named": {func(a *protocol.RefinementAnswers, _ *protocol.AnswerScope) {
			a.Issues = append(a.Issues, other(5))
		}, "#5 has no answered question"},
		"a question that stays open": {func(a *protocol.RefinementAnswers, _ *protocol.AnswerScope) {
			a.Questions[0].State = protocol.QuestionOpen
		}, "#4 has no answered question"},
		"answered without text": {func(a *protocol.RefinementAnswers, _ *protocol.AnswerScope) {
			a.Issues = nil
		}, "#4 has no text"},
		"an open question left out": {func(a *protocol.RefinementAnswers, _ *protocol.AnswerScope) {
			a.Questions, a.Issues = nil, nil
		}, "nothing about question 1"},
		"a question never asked": {func(a *protocol.RefinementAnswers, _ *protocol.AnswerScope) {
			a.Questions = append(a.Questions, protocol.AnsweredQuestion{Number: 3})
		}, "no question 3"},
		"a new question elsewhere": {func(a *protocol.RefinementAnswers, _ *protocol.AnswerScope) {
			a.NewQuestions = []protocol.NewRefinementQuestion{{Issue: 6}}
		}, "new_questions: #6"},
	} {
		t.Run(name, func(t *testing.T) {
			a, s := answers(), scope
			c.change(&a, &s)
			err := a.CheckScope(s)
			switch {
			case c.want == "" && err != nil:
				t.Error(err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("%v, want %q", err, c.want)
			}
		})
	}
}
