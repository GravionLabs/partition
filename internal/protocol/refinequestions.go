package protocol

import (
	"fmt"
)

// Where a person reads the open questions of the refine runs, with GET, and
// answers them, with POST, both on the web listener only (docs/read.md).
const (
	PathRefineQuestions = "/v1/refine-questions"
	PathRefineAnswers   = "/v1/refine-answers"
)

// Why answers are refused, beside RefusedNoRight, RefusedInvalid,
// RefusedTooLarge and RefusedNoRepo.
const (
	// RefusedNoRun: the repository has no such refine run.
	RefusedNoRun = "no_run"
	// RefusedRunOver: the run is closed or discarded.
	RefusedRunOver = "run_over"
	// RefusedQuestionNotOpen: a question does not exist, is answered or the run
	// has no collecting issue yet.
	RefusedQuestionNotOpen = "question_not_open"
	// RefusedNoMoreAnswers: the run has had all its sessions on answers.
	RefusedNoMoreAnswers = "no_more_answers"
)

// MaxRefineAnswerBytes is the largest body of a RefineAnswersRequest: 50 texts
// of 2000 characters, each escaped.
const MaxRefineAnswerBytes = 640 << 10

// RefineAnswersRequest answers questions of one run.
type RefineAnswersRequest struct {
	Repo    string         `json:"repo"`
	Run     int            `json:"run"`
	Answers []RefineAnswer `json:"answers"`
}

// RefineAnswer is the answer of one question: the number of an option, from 1,
// or a text.
type RefineAnswer struct {
	Question int    `json:"question"`
	Option   int    `json:"option,omitempty"`
	Text     string `json:"text,omitempty"`
}

// RefineAnswersResponse says which questions were answered.
type RefineAnswersResponse struct {
	Version   int    `json:"version"`
	Repo      string `json:"repo"`
	Run       int    `json:"run"`
	Questions []int  `json:"questions"`
}

// ReadRefineQuestions is the answer of GET /v1/refine-questions.
type ReadRefineQuestions struct {
	Version int             `json:"version"`
	Runs    []ReadRefineRun `json:"runs"`
}

// ReadRefineRun is an open run with an open question.
type ReadRefineRun struct {
	Repo       string `json:"repo"`
	Run        int    `json:"run"`
	Collecting int    `json:"collecting"`
	// NoMoreAnswers says that the run takes no more answers.
	NoMoreAnswers bool `json:"no_more_answers"`
	// CommentPending says that a comment of the collecting issue is not worked
	// in yet; it may answer any of the questions.
	CommentPending bool                 `json:"comment_pending"`
	Issues         []ReadRefineIssue    `json:"issues"`
	Questions      []ReadRefineQuestion `json:"questions"`
}

// ReadRefineIssue is an issue with a question, with its latest proposal.
type ReadRefineIssue struct {
	Issue int              `json:"issue"`
	Title string           `json:"title"`
	Body  string           `json:"body"`
	Parts []RefinementPart `json:"parts,omitempty"`
}

// ReadRefineQuestion is an open question.
type ReadRefineQuestion struct {
	Number int `json:"number"`
	Issue  int `json:"issue"`
	RefinementQuestion
	// Unclear is what an answer left unclear.
	Unclear string `json:"unclear,omitempty"`
	// Pending says that an answer of the web app is not worked in yet.
	Pending bool `json:"pending"`
}

// DecodeRefineAnswers reads the body of answers; a question is answered once.
func DecodeRefineAnswers(data []byte) (RefineAnswersRequest, error) {
	request, err := decodeWrite[RefineAnswersRequest]("refine-answers.schema.json", data)
	if err != nil {
		return request, err
	}
	seen := map[int]bool{}
	for _, a := range request.Answers {
		if seen[a.Question] {
			return RefineAnswersRequest{}, fmt.Errorf("refine answers: question %d is answered twice", a.Question)
		}
		seen[a.Question] = true
	}
	return request, nil
}

// ValidateRefineAnswersResponse checks the answer of answers.
func ValidateRefineAnswersResponse(data []byte) error {
	_, err := check("refine-answers-response.schema.json", data)
	return err
}

// ValidateReadRefineQuestions checks the list against its schema.
func ValidateReadRefineQuestions(data []byte) error {
	if _, err := check("read-refine-questions.schema.json", data); err != nil {
		return fmt.Errorf("read refine questions: %w", err)
	}
	return nil
}
