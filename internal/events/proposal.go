// The proposals of the dispatcher (ADR 0009): the issues it writes from the
// report of a watching session, and the line of their body by which it finds
// them again.

package events

import (
	"regexp"
	"strings"
	"time"
)

// ProposalMark is what the dispatcher records in the body of a proposal.
type ProposalMark struct {
	// Entry names the entry of the report the issue was written for.
	Entry string
	// Fingerprints are those of the evidence.
	Fingerprints []string
	// Phase names the red phase of the evidence, empty without one.
	Phase string
}

// The mark is the first line of the body. No other place counts, so a text in
// the body can not pose as it.
var proposalMark = regexp.MustCompile(`^<!-- partition:proposal entry=([A-Za-z0-9_./#-]+) fingerprints=([0-9a-f]{64}(?:,[0-9a-f]{64})*) phase=([0-9a-f]{64}|-) -->(?:\r?\n|$)`)

// String is the line of the mark.
func (m ProposalMark) String() string {
	phase := m.Phase
	if phase == "" {
		phase = "-"
	}
	return "<!-- partition:proposal entry=" + m.Entry + " fingerprints=" + strings.Join(m.Fingerprints, ",") + " phase=" + phase + " -->"
}

// ParseProposalMark reads the mark at the start of a body.
func ParseProposalMark(body string) (ProposalMark, bool) {
	found := proposalMark.FindStringSubmatch(body)
	if found == nil {
		return ProposalMark{}, false
	}
	m := ProposalMark{Entry: found[1], Fingerprints: strings.Split(found[2], ",")}
	if found[3] != "-" {
		m.Phase = found[3]
	}
	return m, true
}

// ProposalIssue is a proposal as the tracker holds it.
type ProposalIssue struct {
	Number int
	Open   bool
	// StateReason is that of a closed issue, as GitHub names it:
	// completed, not_planned or duplicate.
	StateReason string
	ClosedAt    time.Time
	Mark        ProposalMark
	// IssueTitle and CreatedAt are those of the issue; Refining says that a
	// refine run collects it.
	IssueTitle string
	CreatedAt  time.Time
	Refining   bool
}

// Declined reports whether the issue was closed without being done.
func (p ProposalIssue) Declined() bool {
	return !p.Open && (p.StateReason == "not_planned" || p.StateReason == "duplicate")
}

// NewProposal is a proposal to write. Body starts with the line of its mark.
type NewProposal struct {
	Title  string
	Body   string
	Labels []string
}
