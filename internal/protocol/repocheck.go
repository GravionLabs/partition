package protocol

import (
	"fmt"
	"time"
)

// PathRepositoryCheck is where an admin reads, with GET on the web listener
// only, what a repository lacks to be delivered (docs/read.md). The query
// parameter repo names it as owner/repo; refresh=true has GitHub read anew. It
// is refused with the codes of PathRepositories.
const PathRepositoryCheck = "/v1/github/repository-check"

// RepositoryCheck answers GET /v1/github/repository-check.
type RepositoryCheck struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	// Base is the branch that was checked; empty when the store holds no base
	// and the default branch was not read.
	Base string `json:"base"`
	// Lines are those of partition repo check, the required ones first.
	Lines []RepositoryCheckLine `json:"lines"`
	// ReadAt is when GitHub was read.
	ReadAt time.Time `json:"read_at"`
}

// RepositoryCheckLine is one line of the list.
type RepositoryCheckLine struct {
	Requirement string `json:"requirement"`
	// Required says that delivery needs it; else the line is advice.
	Required bool `json:"required"`
	// State is yes, no or unknown.
	State string `json:"state"`
	// Reason says why the state is not yes, Do what to do and Doc links the
	// documentation; all three are absent on a yes.
	Reason string `json:"reason,omitempty"`
	Do     string `json:"do,omitempty"`
	Doc    string `json:"doc,omitempty"`
}

// ValidateRepositoryCheck checks the answer against its schema.
func ValidateRepositoryCheck(data []byte) error {
	if _, err := check("read-repository-check.schema.json", data); err != nil {
		return fmt.Errorf("read repository check: %w", err)
	}
	return nil
}
