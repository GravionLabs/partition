package protocol

import (
	"fmt"
	"time"
)

// ReadFindings is the answer of GET /v1/findings: the reviews of one item,
// the oldest first.
type ReadFindings struct {
	Version int          `json:"version"`
	Repo    string       `json:"repo"`
	Number  int          `json:"number"`
	Reviews []ReadReview `json:"reviews"`
}

// ReadReview is the verdict of one review session.
type ReadReview struct {
	Job     string    `json:"job"`
	Time    time.Time `json:"time"`
	Verdict string    `json:"verdict"`
	// Commit is the reviewed commit; the lines of the findings are those of it.
	Commit   string    `json:"commit"`
	Findings []Finding `json:"findings"`
	// Evidence is what the review shows for the acceptance criteria; it is left
	// out when the review has none that can be read.
	Evidence []Evidence `json:"evidence,omitempty"`
	// Notes are what the review saw that does not block; left out without one.
	Notes Notes `json:"notes,omitempty"`
}

// ValidateReadFindings checks the findings of an item against their schema.
func ValidateReadFindings(data []byte) error {
	if _, err := check("read-findings.schema.json", data); err != nil {
		return fmt.Errorf("read findings: %w", err)
	}
	return nil
}
