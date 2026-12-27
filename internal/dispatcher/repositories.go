package dispatcher

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// ReactorRepositories is one state of the repositories and their settings, as
// a reaction loop asks for them; *config.File is one.
type ReactorRepositories interface {
	Route(repo string, labels []string) (flowName string, version int, policy flow.Policy, err error)
	TaskPolicy(repo, kind string) (flow.Policy, error)
	ReleasePolicy(repo string) (flow.Policy, error)
	// ReleaseRepositories and StartsByMilestone are those of *config.File.
	ReleaseRepositories() []string
	StartsByMilestone(repo string) bool
	CloseIssues(repo string) bool
	DeleteBranches(repo string) bool
	// RequiredChecksOnly is that of *config.File.
	RequiredChecksOnly(repo string) bool
	FlakyIssues(repo string) bool
	// ProtectedPaths is that of *config.File.
	ProtectedPaths(repo string) []string
	// Accepting says whether new tasks start for the repository.
	Accepting(repo string) bool
	// Repositories are all of them, also those that accept nothing: what
	// their work brings up is still written.
	Repositories() []string
	RedBaseRepositories() []string
	// RedBaseRepairs is that of *config.File.
	RedBaseRepairs(repo string) bool
	// RedBaseRevert and RedBaseRevertRepositories are those of *config.File.
	RedBaseRevert(repo string) (time.Duration, bool)
	RedBaseRevertRepositories() []string
	// Base is the base branch of a repository.
	Base(repo string) string
	DependencyRepositories() []string
	// CodeScanningRepositories and CodeScanning are those of *config.File.
	CodeScanningRepositories() []string
	CodeScanning(repo string) (config.CodeScanning, bool)
	// SecretScanningRepositories is that of *config.File.
	SecretScanningRepositories() []string
	ProposalRepositories() []string
	// BreakdownIssues is that of *config.File.
	BreakdownIssues(repo string) bool
	// BreakdownLabel is that of *config.File.
	BreakdownLabel(repo string) string
	// PatternRepositories is that of *config.File.
	PatternRepositories() []string
	// Labels are the accept and skip labels of a repository.
	Labels(repo string) config.Labels
	// ProposalLabels are the names under which a proposal is found.
	ProposalLabels(repo string) []string
	// ReviewProposals are the limit and labels of the proposals of project
	// reviews.
	ReviewProposals(repo string) config.ReviewProposals
	// Name, Refinement and RefineTrigger are those of *config.File, for the
	// refine runs that start by themselves.
	Name(repo string) (string, bool)
	Refinement(repo string) (config.Refinement, bool)
	RefineTrigger(repo string) (config.RefineTrigger, bool)
	// RefineLabels are the labels a release of a refine run takes off.
	RefineLabels(repo string) (string, []string)
	// Rhythms are those of a kind of task, of the repositories that start new
	// tasks.
	Rhythms(kind string) []config.RepoRhythm
}

// ReadRepositories is one state of the repositories, as a server asks for
// them; *config.File is one.
type ReadRepositories interface {
	// Users maps every repository to its user.
	Users() map[string]string
	// OpenItemsLimits is, by repository in lower case, how many items may be in
	// work before no new one is started, for those with a limit.
	OpenItemsLimits() map[string]int
	// Accepted are the repositories that accept new items.
	Accepted() []string
	// ReleaseRepositories are those a release can start for.
	ReleaseRepositories() []string
	// CheckFlowLimits is that of *config.File, for a change of the limits.
	CheckFlowLimits(policy string, l protocol.FlowLimits) error
	// PolicyNames and FlowLimitFields are those of *config.File, for the pages
	// of the limits.
	PolicyNames() []string
	FlowLimitFields(policy string) (string, []protocol.ReadLimitKey)
	// RouteStarts are the routes of partition.yaml in the order they are tried.
	RouteStarts() []config.RouteStart
	// PromptFiles are the prompts of partition.yaml for the roles of flows.
	PromptFiles(flows *flow.Registry) map[string]config.RolePrompts
	// Labels, ProposalLabels, RefineLabels and Refinement are those of
	// *config.File, for the open issues.
	Labels(repo string) config.Labels
	ProposalLabels(repo string) []string
	RefineLabels(repo string) (string, []string)
	Refinement(repo string) (config.Refinement, bool)
	// Rhythms are those of a kind of task, as of ReactorRepositories.
	Rhythms(kind string) []config.RepoRhythm
	// SecretScanningRepositories is that of *config.File.
	SecretScanningRepositories() []string
}

// fixedReactor are the repositories of ReactorOptions, which do not change.
type fixedReactor struct{ r *Reactor }

func (f fixedReactor) Route(repo string, labels []string) (string, int, flow.Policy, error) {
	return f.r.route(repo, labels)
}
func (f fixedReactor) TaskPolicy(repo, kind string) (flow.Policy, error) {
	return f.r.tasks(repo, kind)
}
func (f fixedReactor) ReleasePolicy(repo string) (flow.Policy, error) { return f.r.releases(repo) }
func (f fixedReactor) ReleaseRepositories() []string                  { return f.r.releaseRepos }
func (f fixedReactor) StartsByMilestone(repo string) bool {
	return slices.Contains(f.r.milestoneRepos, repo)
}
func (f fixedReactor) CloseIssues(repo string) bool { return f.r.closeIssues(repo) }
func (f fixedReactor) DeleteBranches(repo string) bool {
	return f.r.deleteBranches != nil && f.r.deleteBranches(repo)
}
func (f fixedReactor) RequiredChecksOnly(repo string) bool {
	return f.r.requiredChecksOnly != nil && f.r.requiredChecksOnly(repo)
}
func (f fixedReactor) FlakyIssues(repo string) bool {
	return f.r.flakyIssues != nil && f.r.flakyIssues(repo)
}
func (f fixedReactor) ProtectedPaths(repo string) []string {
	if f.r.protectedPaths == nil {
		return nil
	}
	return f.r.protectedPaths(repo)
}
func (f fixedReactor) Accepting(string) bool { return true }
func (f fixedReactor) Name(repo string) (string, bool) {
	return repo, true
}
func (f fixedReactor) Refinement(string) (config.Refinement, bool) {
	return config.Refinement{}, false
}
func (f fixedReactor) RefineLabels(string) (string, []string) {
	return config.DefaultRefineLabel, nil
}
func (f fixedReactor) RefineTrigger(string) (config.RefineTrigger, bool) {
	return config.RefineTrigger{}, false
}

// Rhythms are none: ReactorOptions set none.
func (f fixedReactor) Rhythms(string) []config.RepoRhythm { return nil }
func (f fixedReactor) Labels(string) config.Labels {
	return config.DefaultLabels()
}
func (f fixedReactor) DependencyRepositories() []string {
	return f.r.dependencyRepos
}
func (f fixedReactor) CodeScanningRepositories() []string {
	return slices.Sorted(maps.Keys(f.r.codeScanningRepos))
}
func (f fixedReactor) CodeScanning(repo string) (config.CodeScanning, bool) {
	c, ok := f.r.codeScanningRepos[repo]
	return c.WithDefaults(), ok
}
func (f fixedReactor) SecretScanningRepositories() []string { return f.r.secretRepos }
func (f fixedReactor) Base(repo string) string {
	if f.r.dependencyBase == nil {
		return ""
	}
	return f.r.dependencyBase(repo)
}
func (f fixedReactor) Repositories() []string        { return f.r.learnRepos }
func (f fixedReactor) RedBaseRepositories() []string { return f.r.redBaseRepos }
func (f fixedReactor) RedBaseRepairs(repo string) bool {
	return slices.Contains(f.r.redRepairRepos, repo)
}
func (f fixedReactor) RedBaseRevert(repo string) (time.Duration, bool) {
	after, ok := f.r.redRevertRepos[repo]
	return after, ok
}
func (f fixedReactor) RedBaseRevertRepositories() []string {
	return slices.Sorted(maps.Keys(f.r.redRevertRepos))
}
func (f fixedReactor) ProposalRepositories() []string { return f.r.proposalRepos }
func (f fixedReactor) BreakdownLabel(string) string   { return "" }

func (f fixedReactor) BreakdownIssues(repo string) bool {
	return slices.ContainsFunc(f.r.breakdownRepos, func(on string) bool { return strings.EqualFold(on, repo) })
}
func (f fixedReactor) PatternRepositories() []string { return f.r.patternRepos }
func (f fixedReactor) ProposalLabels(string) []string {
	return config.LabelNames(config.ProposalLabel, false)
}

func (f fixedReactor) ReviewProposals(repo string) config.ReviewProposals {
	if f.r.reviewProposals == nil {
		return (&config.File{}).ReviewProposals(repo)
	}
	return f.r.reviewProposals(repo)
}

// fixedRead are the repositories of Options, which do not change.
type fixedRead struct {
	users    map[string]string
	releases []string
}

func (f *fixedRead) Users() map[string]string        { return f.users }
func (f *fixedRead) OpenItemsLimits() map[string]int { return nil }
func (f *fixedRead) Accepted() []string              { return slices.Sorted(maps.Keys(f.users)) }
func (f *fixedRead) ReleaseRepositories() []string   { return f.releases }

// SecretScanningRepositories are none: Options set none.
func (f *fixedRead) SecretScanningRepositories() []string { return nil }

// Rhythms are none: Options set none.
func (f *fixedRead) Rhythms(string) []config.RepoRhythm { return nil }

// RouteStarts are none: Options name no routes.
func (f *fixedRead) RouteStarts() []config.RouteStart { return nil }

// PromptFiles are none: Options name no prompts.
func (f *fixedRead) PromptFiles(*flow.Registry) map[string]config.RolePrompts { return nil }

// The labels of Options are the default ones, and nothing is refined.
func (f *fixedRead) Labels(string) config.Labels { return config.DefaultLabels() }
func (f *fixedRead) ProposalLabels(string) []string {
	return config.LabelNames(config.ProposalLabel, false)
}
func (f *fixedRead) RefineLabels(string) (string, []string) { return config.DefaultRefineLabel, nil }
func (f *fixedRead) Refinement(string) (config.Refinement, bool) {
	return config.Refinement{}, false
}

func (f *fixedRead) PolicyNames() []string { return nil }
func (f *fixedRead) FlowLimitFields(string) (string, []protocol.ReadLimitKey) {
	return "", nil
}

// CheckFlowLimits checks the values only: Options name no flows.
func (f *fixedRead) CheckFlowLimits(policy string, l protocol.FlowLimits) error {
	return new(config.File).CheckFlowLimits(policy, l)
}
