package protocol

import (
	"fmt"
	"time"
)

// Where a reader reads, with GET, the open issues of one repository that
// partition does not have yet, and the text of one of them (docs/read.md).
// Both take repo=<owner/repo>, the second number=<n> too; the first takes
// refresh=true to have the list read from GitHub anew.
const (
	PathOpenIssues = "/v1/open-issues"
	PathOpenIssue  = "/v1/open-issue"
)

// Why the open issues are not given: the value of "error", beside
// RefusedInvalid, RefusedNoRepo, RefusedNoGitHub and RefusedGitHubRead.
// RefusedNoIssue: the repository has no such issue in the list.
const RefusedNoIssue = "no_issue"

// ReadOpenIssues is the answer of GET /v1/open-issues, by number.
type ReadOpenIssues struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	// ReadAt is when GitHub was read.
	ReadAt time.Time `json:"read_at"`
	// Refinement says whether the refinement is switched on for the repository.
	Refinement bool              `json:"refinement"`
	Issues     []ReadListedIssue `json:"issues"`
}

// ReadListedIssue is an issue of the list.
type ReadListedIssue struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Labels    []string  `json:"labels"`
	CreatedAt time.Time `json:"created_at"`
	// Refine says that the issue has the refine label of the repository.
	Refine bool `json:"refine"`
	// Refined says that the title and text are those the last refinement of the
	// issue wrote, or those it found fine.
	Refined bool `json:"refined"`
	// TextSHA256 is the hash of the title and text, see TextSHA256, which the
	// dispatcher compares. It is no part of the answer.
	TextSHA256 string `json:"-"`
}

// ReadOpenIssue is the answer of GET /v1/open-issue. BodySHA256 is that of the
// ready mark: of the body with LF line endings.
type ReadOpenIssue struct {
	Version    int       `json:"version"`
	Repo       string    `json:"repo"`
	Number     int       `json:"number"`
	Title      string    `json:"title"`
	Body       string    `json:"body"`
	BodySHA256 string    `json:"body_sha256"`
	ReadAt     time.Time `json:"read_at"`
	Refinement bool      `json:"refinement"`
	// Refined is set when the title and text of this answer are refined.
	Refined *ReadRefined `json:"refined,omitempty"`
}

// ReadRefined is the last refinement of an issue.
type ReadRefined struct {
	At time.Time `json:"at"`
	// TitleChanges and BodyChanges are the differences to the text before it,
	// line by line with "-", "+" or " " before each line and "@@" where
	// unchanged lines are left out; empty when nothing of it changed.
	TitleChanges string `json:"title_changes,omitempty"`
	BodyChanges  string `json:"body_changes,omitempty"`
	// SplitFrom is the issue a part was split from, which has no changes.
	SplitFrom int `json:"split_from,omitempty"`
}

// ValidateReadOpenIssues checks the list against its schema.
func ValidateReadOpenIssues(data []byte) error {
	if _, err := check("read-open-issues.schema.json", data); err != nil {
		return fmt.Errorf("read open issues: %w", err)
	}
	return nil
}

// ValidateReadOpenIssue checks the text of an issue against its schema.
func ValidateReadOpenIssue(data []byte) error {
	if _, err := check("read-open-issue.schema.json", data); err != nil {
		return fmt.Errorf("read open issue: %w", err)
	}
	return nil
}
