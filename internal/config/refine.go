package config

import (
	"fmt"
	"slices"
	"strings"
)

// RefinementLabel is the only label of the collecting issue of a refine run.
// An issue with it is never accepted.
const RefinementLabel = "partition:refinement"

// The refine label and the limit of a run when a repository names none, and the
// highest limit it may name.
const (
	DefaultRefineLabel = "partition:refine"
	DefaultRefineLimit = 10
	MaxRefineLimit     = 50

	DefaultReviewProposalsLimit = 10
	MaxReviewProposalsLimit     = 50

	// MaxOpenItemsLimit is the highest OpenItemsLimit.
	MaxOpenItemsLimit = 100
)

// checkRefine checks the settings of the refinement of a repository; labels are
// its accept and skip labels. RefineAt and RefineOnLabel are accepted without
// RefineIssues: switching the runs off for a time keeps them.
func (r Repo) checkRefine(key string, labels Labels) error {
	if r.RefineAt != nil {
		if _, err := ParseDayTime(*r.RefineAt); err != nil {
			return fmt.Errorf("%s.refine_at: %w", key, err)
		}
	}
	switch {
	case emptyLabel(r.RefineLabel):
		return fmt.Errorf("%s.refine_label: is empty", key)
	case r.RefineLabel != nil && !r.RefineIssues:
		return fmt.Errorf("%s.refine_label: has no effect without refine_issues: true", key)
	case r.RefineLimit != nil && !r.RefineIssues:
		return fmt.Errorf("%s.refine_limit: has no effect without refine_issues: true", key)
	case r.RefineLimit != nil && (*r.RefineLimit < 1 || *r.RefineLimit > MaxRefineLimit):
		return fmt.Errorf("%s.refine_limit: %d is not between 1 and %d", key, *r.RefineLimit, MaxRefineLimit)
	case len(r.RefineClears) > 0 && !r.RefineIssues:
		return fmt.Errorf("%s.refine_clears: has no effect without refine_issues: true", key)
	case !r.RefineIssues:
		return nil
	}
	name := r.refineLabel()
	is := func(other string) bool { return strings.EqualFold(name, other) }
	switch {
	case is(RefinementLabel):
		return fmt.Errorf("%s.refine_label: %q is the label of a collecting issue", key, name)
	case slices.ContainsFunc(labels.Accepts(), is):
		return fmt.Errorf("%s.refine_label: %q is the accept label", key, name)
	// NeedsRefinementLabel holds an issue back only until a release of a refine
	// run takes its refine label off.
	case slices.ContainsFunc(labels.Skip, is) && !is(NeedsRefinementLabel):
		return fmt.Errorf("%s.refine_label: %q is a skip label", key, name)
	case slices.ContainsFunc(r.planLabels(), is):
		return fmt.Errorf("%s.refine_label: %q is the plan label", key, name)
	case r.BreakdownIssues && is(r.breakdownLabel()):
		return fmt.Errorf("%s.refine_label: %q is the breakdown label", key, name)
	case slices.ContainsFunc(LabelNames(ProposalLabel, r.OldLabelsEnded), is):
		return fmt.Errorf("%s.refine_label: %q is the label of a proposal", key, name)
	}
	return nil
}

func (r Repo) refineLabel() string {
	if r.RefineLabel != nil {
		return *r.RefineLabel
	}
	return DefaultRefineLabel
}

// checkRefineClears checks the labels that a release of a refine run takes off.
func (r Repo) checkRefineClears(key string, labels Labels) error {
	for _, name := range r.RefineClears {
		switch {
		case strings.TrimSpace(name) == "":
			return fmt.Errorf("%s.refine_clears: holds an empty label", key)
		case slices.ContainsFunc(labels.Accepts(), func(l string) bool { return strings.EqualFold(l, name) }):
			return fmt.Errorf("%s.refine_clears: %q is the accept label", key, name)
		case strings.EqualFold(name, RefinementLabel):
			return fmt.Errorf("%s.refine_clears: %q is the label of a collecting issue", key, name)
		}
	}
	return nil
}

// RefineLabels returns the refine label of a repository and the other labels a
// release takes off, also while refine runs are switched off.
func (f *File) RefineLabels(repo string) (label string, clears []string) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return DefaultRefineLabel, nil
	}
	return f.Repos[i].refineLabel(), slices.Clone(f.Repos[i].RefineClears)
}

// RefineWrites returns whether a refinement without an open question is written
// into its issue without a person, and whether one that splits the issue is;
// neither for a repository that is not listed.
func (f *File) RefineWrites(repo string) (write, split bool) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return false, false
	}
	on := func(set *bool) bool { return set == nil || *set }
	r := f.Repos[i]
	return on(r.RefineWrite), on(r.RefineWrite) && on(r.RefineSplit)
}

// refinedProposalLabel is the label beside the refine label with which a
// refine run takes a proposal.
const refinedProposalLabel = "pbi"

// checkBreakdownIssues checks that the label pbi of the issues of a breakdown
// neither releases them nor gives them to a flow or a refine run.
func (r Repo) checkBreakdownIssues(key string, labels Labels) error {
	switch {
	case emptyLabel(r.BreakdownLabel):
		return fmt.Errorf("%s.breakdown_label: is empty", key)
	case r.BreakdownLabel != nil && !r.BreakdownIssues:
		return fmt.Errorf("%s.breakdown_label: has no effect without breakdown_issues: true", key)
	case !r.BreakdownIssues:
		return nil
	}
	if err := r.checkBreakdownLabel(key, labels); err != nil {
		return err
	}
	is := func(other string) bool { return strings.EqualFold(other, refinedProposalLabel) }
	switch {
	case slices.ContainsFunc(labels.Accepts(), is):
		return fmt.Errorf("%s.breakdown_issues: the accept label is %q, which would release the proposals", key, refinedProposalLabel)
	case r.PlanIssues && slices.ContainsFunc(r.planLabels(), is):
		return fmt.Errorf("%s.breakdown_issues: the plan label is %q, which would plan the proposals", key, refinedProposalLabel)
	case r.RefineIssues && is(r.refineLabel()):
		return fmt.Errorf("%s.breakdown_issues: the refine label is %q, which would refine the proposals", key, refinedProposalLabel)
	}
	return nil
}

// checkBreakdownLabel checks that the breakdown label asks for nothing else.
func (r Repo) checkBreakdownLabel(key string, labels Labels) error {
	name := r.breakdownLabel()
	is := func(other string) bool { return strings.EqualFold(name, other) }
	other := ""
	switch {
	case slices.ContainsFunc(labels.Accepts(), is):
		other = "the accept label"
	case slices.ContainsFunc(labels.Skip, is):
		other = "a skip label"
	case r.PlanIssues && slices.ContainsFunc(r.planLabels(), is):
		other = "the plan label"
	case slices.ContainsFunc(LabelNames(ProposalLabel, r.OldLabelsEnded), is):
		other = "the label of a proposal"
	case is(RefinementLabel):
		other = "the label of a collecting issue"
	case is(refinedProposalLabel):
		other = "a label of the proposals"
	default:
		return nil
	}
	return fmt.Errorf("%s.breakdown_label: %q is %s", key, name, other)
}

// checkReviewProposals checks the settings of the proposals of project reviews
// and the limit of open items; labels are the accept and skip labels of the repository.
func (r Repo) checkReviewProposals(key string, labels Labels) error {
	if l := r.ReviewProposalsLimit; l != nil && (*l < 1 || *l > MaxReviewProposalsLimit) {
		return fmt.Errorf("%s.review_proposals_limit: %d is not between 1 and %d", key, *l, MaxReviewProposalsLimit)
	}
	if l := r.OpenItemsLimit; l != nil && (*l < 0 || *l > MaxOpenItemsLimit) {
		return fmt.Errorf("%s.open_items_limit: %d is not between 0 and %d", key, *l, MaxOpenItemsLimit)
	}
	if !r.RefineProposals {
		return nil
	}
	is := func(other string) bool { return strings.EqualFold(other, refinedProposalLabel) }
	switch {
	case !r.RefineIssues:
		return fmt.Errorf("%s.refine_proposals: has no effect without refine_issues: true", key)
	// A proposal releases nothing and starts nothing.
	case slices.ContainsFunc(labels.Accepts(), is):
		return fmt.Errorf("%s.refine_proposals: the accept label is %q, which would release the proposals", key, refinedProposalLabel)
	case r.PlanIssues && slices.ContainsFunc(r.planLabels(), is):
		return fmt.Errorf("%s.refine_proposals: the plan label is %q, which would plan the proposals", key, refinedProposalLabel)
	}
	return nil
}

// ReviewProposals is what a repository sets about the proposals of project
// reviews.
type ReviewProposals struct {
	// Limit is the most that are open.
	Limit int
	// Labels are those they get beside the label of a proposal.
	Labels []string
}

// ReviewProposals returns the settings of the proposals of project reviews of a
// repository, the defaults when it is not listed.
func (f *File) ReviewProposals(repo string) ReviewProposals {
	out := ReviewProposals{Limit: DefaultReviewProposalsLimit}
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return out
	}
	r := f.Repos[i]
	if r.ReviewProposalsLimit != nil {
		out.Limit = *r.ReviewProposalsLimit
	}
	if r.RefineProposals {
		out.Labels = []string{r.refineLabel(), refinedProposalLabel}
	}
	return out
}

// Refinement is what a repository sets about refine runs.
type Refinement struct {
	Label string
	Limit int
}

// Refinement returns the settings of the refine runs of a repository; false
// when it has none, is not listed or is switched off.
func (f *File) Refinement(repo string) (Refinement, bool) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || !f.Repos[i].RefineIssues || f.Repos[i].Off {
		return Refinement{}, false
	}
	out := Refinement{Label: f.Repos[i].refineLabel(), Limit: DefaultRefineLimit}
	if f.Repos[i].RefineLimit != nil {
		out.Limit = *f.Repos[i].RefineLimit
	}
	return out, true
}

// RefineTrigger is when the refine runs of a repository start by themselves.
type RefineTrigger struct {
	// At is the time of day a run starts at, nil for none.
	At *DayTime
	// OnLabel starts a run shortly after the label was set.
	OnLabel bool
}

// RefineTrigger returns the settings of the runs that start by themselves;
// false when neither is set or the repository is not listed. It does not ask
// whether refine runs are on, see Refinement.
func (f *File) RefineTrigger(repo string) (RefineTrigger, bool) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return RefineTrigger{}, false
	}
	out := RefineTrigger{OnLabel: f.Repos[i].RefineOnLabel}
	if text := f.Repos[i].RefineAt; text != nil {
		if at, err := ParseDayTime(*text); err == nil {
			out.At = &at
		}
	}
	return out, out.At != nil || out.OnLabel
}

// RefineOnLabel returns the refine label of a repository whose runs start after
// the label was set; false when they do not. It also holds while refine runs
// are off: a label set then starts a run once they are on.
func (f *File) RefineOnLabel(repo string) (string, bool) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || !f.Repos[i].RefineOnLabel || f.Repos[i].Off {
		return "", false
	}
	return f.Repos[i].refineLabel(), true
}
