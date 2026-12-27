package protocol

import "slices"

// The parts of a finding of a project review.
const (
	PartState       = "state"
	PartGap         = "gap"
	PartImprovement = "improvement"
	PartComparison  = "comparison"
	// PartStructure is where the structure of the code gets worse. A report
	// has at most 5 findings of it.
	PartStructure = "structure"
)

// ProjectReport is what the review of a project found. The limits of its texts
// are those of result-project_review.schema.json. Security, SecurityLost,
// Unconfirmed and Note are set by the flow; the schema refuses them from a
// session.
type ProjectReport struct {
	Summary  string           `json:"summary"`
	Findings []ProjectFinding `json:"findings"`
	// Projects are the comparable projects.
	Projects []ComparableProject `json:"projects"`
	Sources  []string            `json:"sources"`
	// Untried is what could not be tried.
	Untried []string `json:"untried"`
	// Security and SecurityLost are those of Report.
	Security     bool `json:"security,omitempty"`
	SecurityLost bool `json:"security_lost,omitempty"`
}

// ProjectFinding is one finding of a ProjectReport. One of the part
// comparison names a URL, every other one is about the code and names a path
// and a commit.
type ProjectFinding struct {
	Part     string `json:"part"`
	Severity string `json:"severity"`
	Security bool   `json:"security"`
	Title    string `json:"title"`
	Evidence string `json:"evidence"`
	Proposal string `json:"proposal"`
	Size     string `json:"size"`
	URL      string `json:"url,omitempty"`
	Path     string `json:"path,omitempty"`
	Commit   string `json:"commit,omitempty"`
	// Unconfirmed says that the check did not confirm the finding, Note why.
	Unconfirmed bool   `json:"unconfirmed,omitempty"`
	Note        string `json:"note,omitempty"`
}

// ComparableProject is a project the reviewed one is compared with.
type ComparableProject struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ProjectReviewResult is the result shape project_review.
type ProjectReviewResult struct {
	Report ProjectReport `json:"report"`
}

// HasSecurity says whether the report names a security flaw.
func (r ProjectReport) HasSecurity() bool {
	return r.Security || slices.ContainsFunc(r.Findings, func(f ProjectFinding) bool { return f.Security })
}
