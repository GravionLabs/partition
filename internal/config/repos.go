package config

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// Repo is one entry of repos.
type Repo struct {
	// Repo is owner/name.
	Repo string `yaml:"repo" json:"-"`
	// Base is the branch the work is meant for.
	Base string `yaml:"base" json:"base"`
	// User owns the items of the repository: the user whose workers take
	// their jobs.
	User string `yaml:"user" json:"user"`
	// ItemUser says whom an item belongs to: ItemUserReleaser, the default
	// for "", the user who released its issue, or ItemUserRepository, User.
	ItemUser string `yaml:"item_user" json:"item_user,omitempty"`
	// AcceptLabel overrides github.accept_label.
	AcceptLabel *string `yaml:"accept_label" json:"accept_label"`
	// SkipLabels replaces github.skip_labels.
	SkipLabels []string `yaml:"skip_labels" json:"skip_labels"`
	// CloseIssues makes the merge of the pull request of an item, whoever
	// merged it, close the issue. GitHub does it itself only when Base is the
	// default branch.
	CloseIssues bool `yaml:"close_issues" json:"close_issues"`
	// DeleteBranches makes the dispatcher delete the branch of a merged pull
	// request of an item; nil is true.
	DeleteBranches *bool `yaml:"delete_branches" json:"delete_branches,omitempty"`
	// FlakyIssues makes the dispatcher create an issue for a flaky check.
	FlakyIssues bool `yaml:"flaky_issues" json:"flaky_issues"`
	// RedBaseIssues makes a base that turns red start a task whose session
	// looks for the cause and writes a bug issue.
	RedBaseIssues bool `yaml:"red_base_issues" json:"red_base_issues"`
	// RedBaseRepairs makes the dispatcher write and release the repair of a
	// red base itself (ADR 0017). It needs RedBaseIssues.
	RedBaseRepairs bool `yaml:"red_base_repairs" json:"red_base_repairs,omitempty"`
	// RedBaseRevert makes the dispatcher take back the one merge that turned
	// the base red when its repair takes too long.
	RedBaseRevert bool `yaml:"red_base_revert" json:"red_base_revert,omitempty"`
	// RedBaseRevertAfter is how many minutes the repair has; nil is 60.
	RedBaseRevertAfter *int `yaml:"red_base_revert_after" json:"red_base_revert_after,omitempty"`
	// DependencyIssues makes the dispatcher write an issue for a dependency
	// update pull request of a bot whose checks are red, and one for the
	// dependency alerts that stayed open.
	DependencyIssues bool `yaml:"dependency_issues" json:"dependency_issues"`
	// CodeScanning is the section code_scanning; nil writes no issue of code
	// scanning alerts.
	CodeScanning *CodeScanning `yaml:"code_scanning" json:"code_scanning,omitempty"`
	// SecretScanning makes the dispatcher tell the owner of new secret
	// scanning alerts and count the open ones; it writes no issue.
	SecretScanning bool `yaml:"secret_scanning" json:"secret_scanning,omitempty"`
	// PlanIssues makes the plan label start a planning session.
	PlanIssues bool `yaml:"plan_issues" json:"plan_issues"`
	// PlanLabel is that label; nil is DefaultPlanLabel.
	PlanLabel *string `yaml:"plan_label" json:"plan_label"`
	// RefineIssues makes the issues with the refine label be refined together
	// in a run that a person starts.
	RefineIssues bool `yaml:"refine_issues" json:"refine_issues,omitempty"`
	// RefineLabel is that label; nil is DefaultRefineLabel.
	RefineLabel *string `yaml:"refine_label" json:"refine_label,omitempty"`
	// RefineLimit is the most issues of one run; nil is DefaultRefineLimit.
	RefineLimit *int `yaml:"refine_limit" json:"refine_limit,omitempty"`
	// RefineAt is the time of day at which a refine run starts by itself, such
	// as "07:00 Europe/Berlin"; nil is none. It has no effect while
	// RefineIssues is off.
	RefineAt *string `yaml:"refine_at" json:"refine_at,omitempty"`
	// RefineOnLabel starts a refine run shortly after the refine label was set.
	// It has no effect while RefineIssues is off.
	RefineOnLabel bool `yaml:"refine_on_label" json:"refine_on_label,omitempty"`
	// RefineClears are labels of others, such as needs-refinement, that are
	// taken off an issue when a refine run releases it.
	RefineClears []string `yaml:"refine_clears" json:"refine_clears,omitempty"`
	// OldLabelsEnded makes the old names agent:<action> of the labels of
	// partition no longer count in the repository (LabelNames).
	OldLabelsEnded bool `yaml:"old_labels_ended" json:"old_labels_ended,omitempty"`
	// Proposals makes the dispatcher write an issue for each entry of the
	// report of a watching session and each confirmed finding of a published
	// report, without releasing it.
	Proposals bool `yaml:"proposals" json:"proposals"`
	// BreakdownIssues makes the dispatcher write the issues of a done
	// breakdown as sub-issues of its Feature, proposals that nothing releases.
	BreakdownIssues bool `yaml:"breakdown_issues" json:"breakdown_issues,omitempty"`
	// BreakdownLabel is the label that starts the breakdown of a Feature where
	// BreakdownIssues is on; nil is DefaultBreakdownLabel.
	BreakdownLabel *string `yaml:"breakdown_label" json:"breakdown_label,omitempty"`
	// ObservePatterns makes the dispatcher notice a pattern of conflicts, red
	// bases and idle times, start one observe task about it and write one
	// proposal from its report.
	ObservePatterns bool `yaml:"observe_patterns" json:"observe_patterns,omitempty"`
	// ReviewProposalsLimit is the most open proposals of project reviews,
	// which Proposals writes too; nil is DefaultReviewProposalsLimit.
	ReviewProposalsLimit *int `yaml:"review_proposals_limit" json:"review_proposals_limit,omitempty"`
	// OpenItemsLimit is how many items may be in work before no new one is
	// started; 0 starts none and nil is no limit.
	OpenItemsLimit *int `yaml:"open_items_limit" json:"open_items_limit,omitempty"`
	// RefineProposals gives the proposals of project reviews the refine label
	// and pbi, so that the next refine run takes them.
	RefineProposals bool `yaml:"refine_proposals" json:"refine_proposals,omitempty"`
	// Release is the section release (ADR 0008); nil makes no releases.
	Release *ReleaseSpec `yaml:"release" json:"release"`
	// Sandbox marks a repository whose closed issues may be delivered again as
	// a replay (docs/replay.md); only an admin changes it in the web app.
	Sandbox bool `yaml:"sandbox" json:"sandbox,omitempty"`
	// Rhythms are, by kind of task, how often the dispatcher starts one by
	// itself; a kind without an entry starts by command only.
	Rhythms map[string]Rhythm `yaml:"rhythms" json:"rhythms,omitempty"`

	// Off says that the repository is switched off, in the store or because it
	// was taken away while the dispatcher runs, see Live: it accepts no new
	// item and starts no new task, and its items in work go on with its
	// settings.
	Off bool `yaml:"-" json:"-"`
}

// The values of Repo.ItemUser.
const (
	ItemUserReleaser   = "releaser"
	ItemUserRepository = "repository"
)

// ItemsOfReleaser reports whether an item of the repository belongs to who
// released its issue, and not to the user of the repository.
func (f *File) ItemsOfReleaser(repo string) bool {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	return i < 0 || f.Repos[i].ItemUser != ItemUserRepository
}

// ProposalLabel is the only label of a proposal of the dispatcher. It releases
// nothing.
const ProposalLabel = "partition:proposal"

// DefaultPlanLabel is the plan label when a repository names none.
const DefaultPlanLabel = "partition:plan"

// DefaultBreakdownLabel is the breakdown label when a repository names none.
const DefaultBreakdownLabel = "partition:breakdown"

// checkRepos checks repos and returns the lower-case names it lists.
func (f *File) checkRepos() (map[string]bool, error) {
	if emptyLabel(f.accept) {
		if f.stored {
			return nil, errors.New("accept_label: is empty")
		}
		return nil, errors.New("github.accept_label: is empty")
	}
	listed := map[string]bool{}
	for i, r := range f.Repos {
		key := fmt.Sprintf("repos[%d]", i)
		if f.stored {
			key = "repository " + r.Repo
		}
		switch {
		case !validRepository(r.Repo):
			return nil, fmt.Errorf("%s.repo: %q is not a repository (owner/name)", key, r.Repo)
		case listed[strings.ToLower(r.Repo)]:
			return nil, fmt.Errorf("%s.repo: %q is listed twice", key, r.Repo)
		case r.Base == "":
			return nil, fmt.Errorf("%s.base: is required", key)
		case r.User == "":
			return nil, fmt.Errorf("%s.user: is required", key)
		case r.ItemUser != "" && r.ItemUser != ItemUserReleaser && r.ItemUser != ItemUserRepository:
			return nil, fmt.Errorf("%s.item_user: %q is not %s or %s", key, r.ItemUser, ItemUserReleaser, ItemUserRepository)
		case emptyLabel(r.AcceptLabel):
			return nil, fmt.Errorf("%s.accept_label: is empty", key)
		}
		labels := f.labels(r)
		if slices.ContainsFunc(labels.Skip, func(l string) bool {
			return slices.ContainsFunc(labels.Accepts(), func(a string) bool { return strings.EqualFold(l, a) })
		}) {
			return nil, fmt.Errorf("%s: the accept label %q is also a skip label", key, labels.Accept)
		}
		switch {
		case r.RedBaseRepairs && !r.RedBaseIssues:
			return nil, fmt.Errorf("%s.red_base_repairs: has no effect without red_base_issues: true", key)
		case r.RedBaseRevertAfter != nil && !r.RedBaseRevert:
			return nil, fmt.Errorf("%s.red_base_revert_after: has no effect without red_base_revert: true", key)
		case r.RedBaseRevertAfter != nil && (*r.RedBaseRevertAfter < 1 || *r.RedBaseRevertAfter > maxRevertAfter):
			return nil, fmt.Errorf("%s.red_base_revert_after: must be 1 to %d minutes", key, maxRevertAfter)
		case emptyLabel(r.PlanLabel):
			return nil, fmt.Errorf("%s.plan_label: is empty", key)
		case r.PlanLabel != nil && !r.PlanIssues:
			return nil, fmt.Errorf("%s.plan_label: has no effect without plan_issues: true", key)
		case r.PlanIssues && strings.EqualFold(r.planLabels()[0], labels.Accept):
			return nil, fmt.Errorf("%s: the accept label %q is also the plan label", key, labels.Accept)
		case strings.EqualFold(labels.Accept, RefinementLabel):
			return nil, fmt.Errorf("%s: the accept label %q is the label of a collecting issue, which releases nothing", key, labels.Accept)
		case strings.EqualFold(labels.Accept, ProposalLabel):
			return nil, fmt.Errorf("%s: the accept label %q is the label of a proposal, which releases nothing", key, labels.Accept)
		case r.PlanIssues && strings.EqualFold(r.planLabels()[0], ProposalLabel):
			return nil, fmt.Errorf("%s: the plan label %q is the label of a proposal", key, r.planLabel())
		}
		if err := cmp.Or(r.checkRefine(key, labels), r.checkRefineClears(key, labels)); err != nil {
			return nil, err
		}
		if err := r.checkBreakdownIssues(key, labels); err != nil {
			return nil, err
		}
		if err := r.checkReviewProposals(key, labels); err != nil {
			return nil, err
		}
		if err := r.checkCodeScanning(key, labels); err != nil {
			return nil, err
		}
		if r.Release != nil {
			if err := r.Release.check(key + ".release"); err != nil {
				return nil, err
			}
		}
		if err := checkRhythms(key, r.Rhythms); err != nil {
			return nil, err
		}
		listed[strings.ToLower(r.Repo)] = true
	}
	return listed, nil
}

func emptyLabel(l *string) bool { return l != nil && strings.TrimSpace(*l) == "" }

// Labels returns the accept and skip labels of a repository: those of its repos
// entry, else those of the github section, else the defaults.
func (f *File) Labels(repo string) Labels {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return f.labels(Repo{})
	}
	return f.labels(f.Repos[i])
}

func (f *File) labels(r Repo) Labels {
	l := DefaultLabels()
	if f.accept != nil {
		l.Accept = *f.accept
	}
	if f.skip != nil {
		l.Skip = f.skip
	}
	if r.AcceptLabel != nil {
		l.Accept = *r.AcceptLabel
	}
	if r.SkipLabels != nil {
		l.Skip = r.SkipLabels
	}
	var skip []string
	for _, s := range l.Skip {
		skip = append(skip, LabelNames(s, r.OldLabelsEnded)...)
	}
	if len(skip) > 0 {
		l.Skip = skip
	}
	return l.WithAccept(l.Accept, r.OldLabelsEnded)
}

// checkPaths refuses a list of folders and files of a repository that names
// none, or an entry that can match no file and would switch its rule off
// unseen. A nil list is a key that is left out, which without says the effect
// of.
func checkPaths(key string, paths []string, without string) error {
	if paths != nil && len(paths) == 0 {
		return fmt.Errorf("%s: names no path; leave the key out to %s", key, without)
	}
	for i, pattern := range paths {
		clean := strings.TrimSuffix(pattern, "/")
		if clean == "" || clean != path.Clean(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "/") ||
			strings.HasPrefix(clean, "../") || strings.ContainsAny(clean, "*?[\\") {
			return fmt.Errorf("%s[%d]: %q is not a folder or file of the repository, such as web/; patterns are not read", key, i, pattern)
		}
	}
	return nil
}

// Repositories returns the names of repos.
func (f *File) Repositories() []string {
	names := make([]string, len(f.Repos))
	for i, r := range f.Repos {
		names[i] = r.Repo
	}
	return names
}

// Base returns the base branch of a repository, empty for one that is not
// listed.
func (f *File) Base(repo string) string {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return ""
	}
	return f.Repos[i].Base
}

// CloseIssues reports whether a merge closes the issue of its item in a
// repository; false for one that is not listed.
func (f *File) CloseIssues(repo string) bool {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	return i >= 0 && f.Repos[i].CloseIssues
}

// DeleteBranches reports whether the dispatcher deletes the branch of a merged
// pull request in a repository; false for one that is not listed.
func (f *File) DeleteBranches(repo string) bool {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	return i >= 0 && (f.Repos[i].DeleteBranches == nil || *f.Repos[i].DeleteBranches)
}

// FlakyIssues reports whether the dispatcher creates issues for the flaky
// checks of a repository; false for one that is not listed.
func (f *File) FlakyIssues(repo string) bool {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	return i >= 0 && f.Repos[i].FlakyIssues
}

// DependencyIssues reports whether the dispatcher writes issues for the red
// dependency updates and the dependency alerts of a repository; false for one that is not listed.
func (f *File) DependencyIssues(repo string) bool {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	return i >= 0 && f.Repos[i].DependencyIssues
}

// DependencyRepositories returns the names of the repositories with
// dependency_issues.
func (f *File) DependencyRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.DependencyIssues {
			names = append(names, r.Repo)
		}
	}
	return names
}

// RedBaseRepairs reports whether the dispatcher releases the repair of a red
// base of the repository itself.
func (f *File) RedBaseRepairs(repo string) bool {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	return i >= 0 && f.Repos[i].RedBaseIssues && f.Repos[i].RedBaseRepairs
}

// maxRevertAfter is the most minutes of red_base_revert_after, one week.
const maxRevertAfter = 7 * 24 * 60

// defaultRevertAfter is red_base_revert_after when it is left out.
const defaultRevertAfter = 60 * time.Minute

// RedBaseRevert returns how long the repair of a red base has before the merge
// that caused it is taken back, and false when it is not taken back.
func (f *File) RedBaseRevert(repo string) (time.Duration, bool) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || !f.Repos[i].RedBaseRevert {
		return 0, false
	}
	after := defaultRevertAfter
	if m := f.Repos[i].RedBaseRevertAfter; m != nil {
		after = time.Duration(*m) * time.Minute
	}
	return after, true
}

// RedBaseRevertRepositories returns the names of the repositories with
// red_base_revert.
func (f *File) RedBaseRevertRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.RedBaseRevert {
			names = append(names, r.Repo)
		}
	}
	return names
}

// RedBaseRepositories returns the names of the repositories with
// red_base_issues.
func (f *File) RedBaseRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.RedBaseIssues {
			names = append(names, r.Repo)
		}
	}
	return names
}

// PatternRepositories returns the names of the repositories with
// observe_patterns.
func (f *File) PatternRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.ObservePatterns {
			names = append(names, r.Repo)
		}
	}
	return names
}

// BreakdownIssues reports whether the dispatcher writes the issues of a
// breakdown of the repository.
func (f *File) BreakdownIssues(repo string) bool {
	return slices.ContainsFunc(f.Repos, func(r Repo) bool { return r.BreakdownIssues && strings.EqualFold(r.Repo, repo) })
}

// ProposalRepositories returns the names of the repositories with proposals.
func (f *File) ProposalRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.Proposals {
			names = append(names, r.Repo)
		}
	}
	return names
}

func (r Repo) breakdownLabel() string {
	if r.BreakdownLabel != nil {
		return *r.BreakdownLabel
	}
	return DefaultBreakdownLabel
}

// BreakdownLabel is the label that starts the breakdown of a Feature of a
// repository; empty when it has breakdown_issues off, is switched off or is not
// listed.
func (f *File) BreakdownLabel(repo string) string {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || !f.Repos[i].BreakdownIssues || f.Repos[i].Off {
		return ""
	}
	return f.Repos[i].breakdownLabel()
}

func (r Repo) planLabel() string {
	if r.PlanLabel != nil {
		return *r.PlanLabel
	}
	return DefaultPlanLabel
}

func (r Repo) planLabels() []string { return LabelNames(r.planLabel(), r.OldLabelsEnded) }

// PlanLabels returns the names of the plan label of a repository, the one
// partition writes first; none when it has no planning sessions or is not
// listed.
func (f *File) PlanLabels(repo string) []string {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || !f.Repos[i].PlanIssues || f.Repos[i].Off {
		return nil
	}
	return f.Repos[i].planLabels()
}
