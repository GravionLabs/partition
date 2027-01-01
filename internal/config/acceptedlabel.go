// The accepted label: a person accepts an issue by setting it. It is no accept
// label, which an accepted issue keeps.

package config

import (
	"fmt"
	"slices"
	"strings"
)

// DefaultAcceptedLabel is the accepted label when a repository names none.
const DefaultAcceptedLabel = "partition:accepted"

// checkAcceptedLabel checks an accepted label the repository names. The default
// one is not refused: where it is another label already, it is off.
func (r Repo) checkAcceptedLabel(key string, labels Labels) error {
	if r.AcceptedLabel == nil {
		return nil
	}
	if emptyLabel(r.AcceptedLabel) {
		return fmt.Errorf("%s.accepted_label: is empty", key)
	}
	if use := r.otherUse(*r.AcceptedLabel, labels); use != "" {
		return fmt.Errorf("%s.accepted_label: %q is %s", key, *r.AcceptedLabel, use)
	}
	return nil
}

// otherUse is what else a label means in the repository, also where that is
// switched off; empty for nothing. labels are its accept and skip labels.
func (r Repo) otherUse(name string, labels Labels) string {
	is := func(other string) bool { return strings.EqualFold(name, other) }
	switch {
	case slices.ContainsFunc(labels.Accepts(), is):
		return "the accept label"
	case slices.ContainsFunc(labels.Skip, is):
		return "a skip label"
	case slices.ContainsFunc(r.planLabels(), is):
		return "the plan label"
	case is(r.breakdownLabel()):
		return "the breakdown label"
	case is(r.refineLabel()):
		return "the refine label"
	case slices.ContainsFunc(LabelNames(ProposalLabel, r.OldLabelsEnded), is):
		return "the label of a proposal"
	case is(RefinementLabel):
		return "the label of a collecting issue"
	case slices.ContainsFunc([]string{"pbi", "bug", "feature"}, is):
		return "the label of a level"
	}
	return ""
}

// AcceptedLabel is the label by which a person accepts an issue of a
// repository; empty when accept_by_label is off, the label is another one of the
// repository, or the repository is switched off or not listed.
func (f *File) AcceptedLabel(repo string) string {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return ""
	}
	r := f.Repos[i]
	name := DefaultAcceptedLabel
	if r.AcceptedLabel != nil {
		name = *r.AcceptedLabel
	}
	if r.Off || (r.AcceptByLabel != nil && !*r.AcceptByLabel) || r.otherUse(name, f.labels(r)) != "" {
		return ""
	}
	return name
}
