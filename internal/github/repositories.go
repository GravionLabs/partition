package github

import (
	"context"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
)

// Repositories is one state of the repositories of a source; *config.File is
// one.
type Repositories interface {
	// Repositories are those that are read.
	Repositories() []string
	// Name is the configured spelling of a repository that is read, which keys
	// use.
	Name(repo string) (string, bool)
	// Accepting says whether new items of the repository are accepted. One
	// that does not accept is still read for its items in work.
	Accepting(repo string) bool
	// Labels are the accept and skip labels.
	Labels(repo string) config.Labels
	// Base is the branch a pull request must go into to deliver an item;
	// empty lets every branch.
	Base(repo string) string
	// PlanLabels are the names of the label that asks for a plan, the one
	// partition writes first; none asks for no plan.
	PlanLabels(repo string) []string
	// BreakdownLabel is the label that starts the breakdown of a Feature; empty
	// where none does.
	BreakdownLabel(repo string) string
	// RefineOnLabel is the refine label of a repository that starts a refine
	// run after the label was set; false for one that does not.
	RefineOnLabel(repo string) (string, bool)
	// AcceptedLabel is the label by which a person accepts an issue; empty
	// where none does.
	AcceptedLabel(repo string) string
	// RequiredChecksOnly says whether the merge of the pull request of an item
	// waits only for the checks the rulesets of its base require.
	RequiredChecksOnly(repo string) bool
	// KindRefusal says why an issue with these labels, whose text has a cost
	// limit or not, is not accepted for its kind of work; empty when it is.
	KindRefusal(repo string, labels []string, costLimit bool) string
	// ItemsOfReleaser says whether an item belongs to who released its issue,
	// and not to the user of the repository.
	ItemsOfReleaser(repo string) bool
}

// UseRepositories makes the source ask current for its repositories, instead of
// those of NewSource and of UseLabels, UseBases and UsePlanLabels. A pass of
// the reader, a delivery and an observation each ask once. It is called before
// the first of them.
func (s *Source) UseRepositories(current func() Repositories) {
	s.current = current
}

type pinnedKey struct{ source *Source }

// pin returns the state of the repositories that the work of ctx sees: the one
// pinned before, else the current one, which it pins.
func (s *Source) pin(ctx context.Context) (context.Context, Repositories) {
	if set, ok := ctx.Value(pinnedKey{s}).(Repositories); ok {
		return ctx, set
	}
	set := s.current()
	return context.WithValue(ctx, pinnedKey{s}, set), set
}

// fixed are the repositories of NewSource, which do not change.
type fixed struct{ s *Source }

func (f fixed) Repositories() []string { return f.s.list }

func (f fixed) Name(repo string) (string, bool) {
	i := slices.IndexFunc(f.s.list, func(r string) bool { return strings.EqualFold(r, repo) })
	if i < 0 {
		return "", false
	}
	return f.s.list[i], true
}

func (f fixed) Accepting(string) bool            { return true }
func (f fixed) Labels(repo string) config.Labels { return f.s.labels(repo) }

func (f fixed) PlanLabels(repo string) []string {
	if label := f.s.planLabel(repo); label != "" {
		return []string{label}
	}
	return nil
}

func (f fixed) BreakdownLabel(repo string) string {
	if f.s.breakdownLabel == nil {
		return ""
	}
	return f.s.breakdownLabel(repo)
}

func (f fixed) RefineOnLabel(string) (string, bool) { return "", false }

func (f fixed) AcceptedLabel(string) string { return "" }

// RequiredChecksOnly is off: every check counts.
func (f fixed) RequiredChecksOnly(string) bool { return false }

// KindRefusal refuses nothing: these repositories have no routes.
func (f fixed) KindRefusal(string, []string, bool) string { return "" }

func (f fixed) Base(repo string) string {
	if f.s.base == nil {
		return ""
	}
	return f.s.base(repo)
}

func (f fixed) ItemsOfReleaser(string) bool { return true }
