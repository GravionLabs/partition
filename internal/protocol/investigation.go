package protocol

import (
	"fmt"
	"slices"
	"strings"
)

// Report is what a session of the report flow found. The limits of its texts
// are those of result-investigation.schema.json; with them the comment fits
// into one issue comment. Security, SecurityLost, Unconfirmed and Note are
// set by the flow; the schema refuses them from a session.
type Report struct {
	Summary  string          `json:"summary"`
	Sections []ReportSection `json:"sections"`
	Findings []ReportFinding `json:"findings"`
	Sources  []string        `json:"sources"`
	// Untried is what could not be tried.
	Untried []string `json:"untried"`
	// Security says that a session marked a finding as a security flaw, also
	// one a later report no longer has.
	Security bool `json:"security,omitempty"`
	// SecurityLost says that a mark is not on its finding any more: any finding
	// without one may be the flaw.
	SecurityLost bool `json:"security_lost,omitempty"`
}

// ReportSection is one section of a Report.
type ReportSection struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// ReportFinding is one finding of a Report.
type ReportFinding struct {
	Severity string `json:"severity"`
	Security bool   `json:"security"`
	Title    string `json:"title"`
	Place    string `json:"place"`
	Evidence string `json:"evidence"`
	Proposal string `json:"proposal"`
	// Unconfirmed says that the check did not confirm the finding, Note why.
	Unconfirmed bool   `json:"unconfirmed,omitempty"`
	Note        string `json:"note,omitempty"`
}

// InvestigationResult is the result shape investigation.
type InvestigationResult struct {
	Report Report `json:"report"`
}

// ReportCheck is what the check says about the finding with the number
// Finding, counted from 1.
type ReportCheck struct {
	Finding   int    `json:"finding"`
	Confirmed bool   `json:"confirmed"`
	Security  bool   `json:"security,omitempty"`
	Note      string `json:"note,omitempty"`
}

// ReportCheckResult is the result shape report_check.
type ReportCheckResult struct {
	Checks []ReportCheck `json:"checks"`
}

// HasSecurity says whether the report names a security flaw.
func (r Report) HasSecurity() bool {
	return r.Security || slices.ContainsFunc(r.Findings, func(f ReportFinding) bool { return f.Security })
}

// ReportMark starts the comment of a report, so that a repeated write finds it.
const ReportMark = "<!-- partition: report -->"

// maxComment is the limit of GitHub for the body of a comment, in characters.
const maxComment = 65536

// inert keeps the text of a session from naming a person, who would be
// notified, and from hiding text or forging a mark in an HTML comment.
var inert = strings.NewReplacer("@", "@\u200b", "<!--", "<\u200b!--")

// Comment is the comment of the report. With withheld, that of a report with a
// security flaw in a public repository, it says that there is one and has no
// text of a session: any of it could tell what the flaw is.
func (r Report) Comment(withheld bool) string {
	var b strings.Builder
	b.WriteString(ReportMark + "\n## Report of partition\n\n")
	if withheld {
		b.WriteString("The report names a security flaw. This repository is public, so the report is not published here. " +
			"A person is asked to open a private security advisory.\n")
		return b.String()
	}
	b.WriteString(inert.Replace(r.Summary) + "\n")
	for _, s := range r.Sections {
		fmt.Fprintf(&b, "\n### %s\n\n%s\n", inert.Replace(s.Title), inert.Replace(s.Text))
	}
	b.WriteString("\n### Findings\n")
	if len(r.Findings) == 0 {
		b.WriteString("\nNone.\n")
	}
	for i, f := range r.Findings {
		mark := ""
		if f.Unconfirmed {
			mark = " — **not confirmed**"
		}
		fmt.Fprintf(&b, "\n#### %d. [%s] %s%s\n\n- Place: %s\n- Evidence: %s\n- Proposal: %s\n",
			i+1, f.Severity, inert.Replace(f.Title), mark, inert.Replace(f.Place), inert.Replace(f.Evidence), inert.Replace(f.Proposal))
		if f.Unconfirmed && f.Note != "" {
			fmt.Fprintf(&b, "- Check: %s\n", inert.Replace(f.Note))
		}
	}
	list := func(title string, entries []string) {
		if len(entries) == 0 {
			return
		}
		b.WriteString("\n### " + title + "\n\n")
		for _, e := range entries {
			b.WriteString("- " + inert.Replace(e) + "\n")
		}
	}
	list("Sources", r.Sources)
	list("Could not be tried", r.Untried)
	// The limits of the schema keep a report well below this; only a text
	// made of the characters inert lengthens could pass it.
	if runes := []rune(b.String()); len(runes) > maxComment {
		return string(runes[:maxComment])
	}
	return b.String()
}
