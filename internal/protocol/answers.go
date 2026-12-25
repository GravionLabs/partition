package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// States of a question after the answers.
const (
	// QuestionAnswered comes with the decision in one sentence.
	QuestionAnswered = "answered"
	// QuestionOpen comes with what is unclear.
	QuestionOpen = "open"
)

// RefinementAnswers is the result shape refine_answers: what the session that
// works the answers of a person into the texts of a refine run says. The limits
// are those of result-refine_answers.schema.json; ValidateResult holds the
// rules a JSON Schema cannot express and CheckScope those against the run.
type RefinementAnswers struct {
	Questions []AnsweredQuestion `json:"questions"`
	Issues    []AnsweredIssue    `json:"issues"`
	// NewQuestions are those the answers led to.
	NewQuestions []NewRefinementQuestion `json:"new_questions"`
}

// AnsweredQuestion is what became of one question; Text is the decision when it
// is answered and what is unclear when it is open.
type AnsweredQuestion struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Text   string `json:"text"`
}

// AnsweredIssue is the complete new text of one issue.
type AnsweredIssue struct {
	Issue     int              `json:"issue"`
	Title     string           `json:"title"`
	Body      string           `json:"body"`
	Blockers  []string         `json:"blockers"`
	Size      string           `json:"size"`
	SameFiles []string         `json:"same_files"`
	Parts     []RefinementPart `json:"parts,omitempty"`
}

// NewRefinementQuestion is a question about an issue of the run.
type NewRefinementQuestion struct {
	Issue int `json:"issue"`
	RefinementQuestion
}

// AnswerScope is what a session that works in answers was given, and what its
// result may say something about.
type AnswerScope struct {
	// Issues are those of the run, Named those of them an answer names.
	Issues []int `json:"issues"`
	Named  []int `json:"named,omitempty"`
	// Questions are those asked so far.
	Questions []ScopeQuestion `json:"questions,omitempty"`
	// Comments are the ids of the answers.
	Comments []int64 `json:"comments"`
}

// ScopeQuestion is a question of a run.
type ScopeQuestion struct {
	Number int  `json:"number"`
	Issue  int  `json:"issue"`
	Open   bool `json:"open,omitempty"`
}

// CheckScope refuses a result that does not say something about every open
// question, that speaks of a question that was not asked, or that changes an
// issue outside the run or one that no answered question belongs to and no
// answer names.
func (a RefinementAnswers) CheckScope(s AnswerScope) error {
	asked := map[int]ScopeQuestion{}
	for _, q := range s.Questions {
		asked[q.Number] = q
	}
	changed := map[int]bool{}
	for _, i := range a.Issues {
		changed[i.Issue] = true
	}
	said, answered := map[int]bool{}, map[int]bool{}
	for _, q := range a.Questions {
		of, ok := asked[q.Number]
		if !ok {
			return fmt.Errorf("questions: there is no question %d", q.Number)
		}
		said[q.Number] = true
		if q.State != QuestionAnswered {
			continue
		}
		answered[of.Issue] = true
		if !changed[of.Issue] {
			return fmt.Errorf("issues: question %d is answered and #%d has no text", q.Number, of.Issue)
		}
	}
	for _, q := range s.Questions {
		if q.Open && !said[q.Number] {
			return fmt.Errorf("questions: says nothing about question %d", q.Number)
		}
	}
	for _, i := range a.Issues {
		switch {
		case !slices.Contains(s.Issues, i.Issue):
			return fmt.Errorf("issues: #%d is not an issue of the run", i.Issue)
		case !answered[i.Issue] && !slices.Contains(s.Named, i.Issue):
			return fmt.Errorf("issues: #%d has no answered question and no answer names it", i.Issue)
		}
	}
	for _, q := range a.NewQuestions {
		if !slices.Contains(s.Issues, q.Issue) {
			return fmt.Errorf("new_questions: #%d is not an issue of the run", q.Issue)
		}
	}
	return nil
}

// checkAnswers holds the rules of the answers that their schema cannot express,
// those of a refinement for the texts. Every error names the field.
func checkAnswers(data []byte) error {
	var a RefinementAnswers
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	var texts, bodies [][2]string
	numbers := map[int]bool{}
	for i, q := range a.Questions {
		if numbers[q.Number] {
			return fmt.Errorf("questions/%d/number: %d is there twice", i, q.Number)
		}
		numbers[q.Number] = true
		texts = append(texts, [2]string{"questions/" + strconv.Itoa(i) + "/text", q.Text})
		if strings.TrimSpace(q.Text) == "" {
			return fmt.Errorf("questions/%d/text: is empty", i)
		}
	}
	issues := map[int]bool{}
	for i, v := range a.Issues {
		at := "issues/" + strconv.Itoa(i) + "/"
		if issues[v.Issue] {
			return fmt.Errorf("%sissue: #%d is there twice", at, v.Issue)
		}
		issues[v.Issue] = true
		texts = append(texts, [2]string{at + "title", v.Title}, [2]string{at + "body", v.Body})
		bodies = append(bodies, [2]string{at + "body", v.Body})
		for j, p := range v.Parts {
			part := at + "parts/" + strconv.Itoa(j) + "/"
			texts = append(texts, [2]string{part + "title", p.Title}, [2]string{part + "body", p.Body})
			bodies = append(bodies, [2]string{part + "body", p.Body})
			if err := checkPartBlockers(part, j, p.Blockers); err != nil {
				return err
			}
		}
	}
	for i, q := range a.NewQuestions {
		at := "new_questions/" + strconv.Itoa(i) + "/"
		texts = append(texts, [2]string{at + "question", q.Question}, [2]string{at + "reason", q.Reason})
		for j, o := range q.Options {
			texts = append(texts, [2]string{at + "options/" + strconv.Itoa(j), o})
		}
		if q.Recommendation > len(q.Options) {
			return fmt.Errorf("%srecommendation: there is no option %d", at, q.Recommendation)
		}
	}
	for _, t := range texts {
		if err := checkText(t[0], t[1]); err != nil {
			return err
		}
	}
	for _, b := range bodies {
		if missing := missingFromBody(b[1]); missing != "" {
			return errors.New(b[0] + ": lacks " + missing)
		}
	}
	return nil
}
