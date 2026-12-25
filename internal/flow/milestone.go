// The rule of a done milestone and a done Feature (ADR 0008, "When a milestone
// is done"). The label release:candidate (#398) asks by the same rule whether a
// Feature is done.

package flow

import (
	"slices"
	"strings"
)

// Milestone is an open milestone with its issues, as GitHub tells it.
type Milestone struct {
	Number int
	Title  string
	Issues []MilestoneIssue
	// Error says why the milestone could not be read in full; then it is not
	// done.
	Error string
}

// MilestoneIssue is an issue of a milestone or one below such an issue.
type MilestoneIssue struct {
	Repo    string
	Number  int
	Feature bool
	Closed  bool
	// Completed is false for one closed as not planned or as a duplicate.
	Completed  bool
	HandedOver bool
	// OpenPull is an open pull request that was made for it, zero for none.
	OpenPull int
	// Elsewhere is a pull request made for it that was merged into another
	// branch than the base and never reached it, while nothing else of the
	// issue did; zero for none.
	Elsewhere int
	// Merges are the merge commits of what was made for it in its repository.
	Merges []string
	Below  []MilestoneIssue
}

// Why an issue holds a milestone.
const (
	HoldsOpen      = "open"
	HoldsHandover  = "handed over"
	HoldsPull      = "pull request open"
	HoldsElsewhere = "merged into another branch"
)

// Holding is an issue that keeps a Feature or a milestone from being done.
type Holding struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Why    string `json:"why"`
	Pull   int    `json:"pull,omitempty"`
}

// IssueHolding returns what keeps an issue from being done, nothing for a done
// one: itself and every issue below it. A Feature is done when all issues below
// it are done; only one with none below it has to be closed itself. Every other
// issue has to be closed, and what was made for it merged. An issue closed as
// not planned or as a duplicate has nothing to merge.
func IssueHolding(i MilestoneIssue) []Holding {
	var out []Holding
	switch {
	case i.Closed && !i.Completed:
	case !i.Closed && i.Feature && len(i.Below) > 0:
		out = append(out, i.holdingPull()...)
	case !i.Closed && i.HandedOver:
		out = append(out, Holding{Repo: i.Repo, Number: i.Number, Why: HoldsHandover})
	case !i.Closed:
		out = append(out, Holding{Repo: i.Repo, Number: i.Number, Why: HoldsOpen})
	default:
		out = append(out, i.holdingPull()...)
	}
	for _, below := range i.Below {
		out = append(out, IssueHolding(below)...)
	}
	return out
}

// holdingPull is what a pull request of the issue holds.
func (i MilestoneIssue) holdingPull() []Holding {
	switch {
	case i.OpenPull > 0:
		return []Holding{{Repo: i.Repo, Number: i.Number, Why: HoldsPull, Pull: i.OpenPull}}
	case i.Elsewhere > 0:
		return []Holding{{Repo: i.Repo, Number: i.Number, Why: HoldsElsewhere, Pull: i.Elsewhere}}
	}
	return nil
}

// HasFeature reports whether the milestone holds a Feature.
func (m Milestone) HasFeature() bool {
	return slices.ContainsFunc(m.Issues, func(i MilestoneIssue) bool { return i.Feature })
}

// Holding returns the issues that hold the milestone, each once.
func (m Milestone) Holding() []Holding {
	out := []Holding{}
	for _, i := range m.Issues {
		for _, h := range IssueHolding(i) {
			if !slices.ContainsFunc(out, func(o Holding) bool { return o.Number == h.Number && strings.EqualFold(o.Repo, h.Repo) }) {
				out = append(out, h)
			}
		}
	}
	return out
}

// Done reports whether the milestone was read in full, holds a Feature and no
// issue holds it.
func (m Milestone) Done() bool {
	return m.Error == "" && m.HasFeature() && len(m.Holding()) == 0
}

// All returns the issues of the milestone and those below them.
func (m Milestone) All() []MilestoneIssue {
	var out []MilestoneIssue
	var add func([]MilestoneIssue)
	add = func(issues []MilestoneIssue) {
		for _, i := range issues {
			out = append(out, i)
			add(i.Below)
		}
	}
	add(m.Issues)
	return out
}

// Merges returns the merge commits of the milestone in the repository.
func (m Milestone) Merges(repo string) []string {
	var out []string
	for _, i := range m.All() {
		if !strings.EqualFold(i.Repo, repo) || i.Closed && !i.Completed {
			continue
		}
		for _, c := range i.Merges {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// ReleaseMilestone is the milestone that started a release.
type ReleaseMilestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	// Merges are the commits the candidate has to hold.
	Merges []string `json:"merges,omitempty"`
}
