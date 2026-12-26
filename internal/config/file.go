package config

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"go.yaml.in/yaml/v3"
)

// Limits of a flows entry, those of schema/flow/policy.schema.json.
const (
	maxBudget  = 1000
	maxTimeout = 10080
)

// File is partition.yaml, the configuration of partition dispatch --config.
// Secrets never go into it; the database URL stays in PARTITION_DATABASE_URL.
type File struct {
	// RequestTimeout bounds every request; zero is the default of the
	// dispatcher.
	RequestTimeout Duration `yaml:"request_timeout"`
	// GitHub makes GitHub an event source of Repos; nil leaves it out.
	GitHub *GitHub `yaml:"github"`
	// Web is needed by --web-listen; nil leaves the web app out.
	Web *Web `yaml:"web"`
	// Notify sends messages to the owner; nil sends none.
	Notify *Notify `yaml:"notify"`
	// Backup is how the database is backed up: by partition db backup and by
	// the dispatcher before it migrates in an exchange; without it the
	// dispatcher does not migrate by itself.
	Backup *Backup `yaml:"backup"`
	// DailyCostLimit is a moved key: the limit is in the store (ADR 0010). Only
	// LoadMoved returns a file that has it.
	DailyCostLimit *DailyCostLimit `yaml:"daily_cost_limit"`
	// Workers is a moved key: the schedules are in the store (ADR 0010). Only
	// LoadMoved returns a file that has it.
	Workers []Worker `yaml:"workers"`
	// Repos is a moved key: the repositories are in the store (ADR 0010). A
	// file that LoadMoved returns has those of the key, one of WithStored those
	// of the store.
	Repos []Repo `yaml:"repos"`
	// Repositories is the section per repository of the file, by owner/name:
	// what stays in the file of a repository that the store holds.
	PerRepo map[string]RepoFile `yaml:"repositories"`
	// Flows are the named policies.
	Flows map[string]FlowSpec `yaml:"flows"`
	// Tasks sets the sessions of a kind of task; a kind without an entry has
	// the built-in defaults.
	Tasks map[string]TaskSpec `yaml:"tasks"`
	// Routes say which named policy applies to a repository.
	Routes []Route `yaml:"routes"`

	path  string
	moved []string
	// accept and skip are the labels of the instance; stored says that they and
	// Repos are those of the store.
	accept   *string
	skip     []string
	stored   bool
	policies map[string]resolved
	// tasks holds the policy per kind of task, without user and base.
	tasks map[string]flow.Policy
}

// Backup is backup of partition.yaml.
type Backup struct {
	// Command is run by /bin/sh in the directory of partition.yaml.
	Command string `yaml:"command"`
	// WarnAfter is the age of the last good backup above which the state
	// warns; zero warns never.
	WarnAfter Duration `yaml:"warn_after"`
}

// Dir is the directory of the file.
func (f *File) Dir() string { return filepath.Dir(f.path) }

// DailyCostLimit is a limit for the cost of a day, as daily_cost_limit of a
// partition.yaml had it.
type DailyCostLimit struct {
	// USD is the cost of a day at which no new session starts.
	USD float64 `yaml:"usd"`
	// TimeZone is the IANA name of the zone of the day; empty is UTC.
	TimeZone string `yaml:"time_zone"`
	// Location is that of TimeZone; Load sets it.
	Location *time.Location `yaml:"-"`
}

// Check refuses a limit that is not one and sets Location.
func (l *DailyCostLimit) Check() error {
	if !(l.USD > 0) || math.IsInf(l.USD, 1) {
		return errors.New("daily_cost_limit.usd: is required and a positive amount")
	}
	// Local would make the day depend on the machine.
	if l.TimeZone == "Local" {
		return errors.New("daily_cost_limit.time_zone: name a time zone such as Europe/Berlin, not Local")
	}
	location, err := time.LoadLocation(l.TimeZone)
	if err != nil {
		return fmt.Errorf("daily_cost_limit.time_zone: %w", err)
	}
	l.Location = location
	return nil
}

// TaskSpec is the settings of one kind of task (ADR 0006).
type TaskSpec struct {
	// Prompt is a file, relative to the directory of partition.yaml.
	Prompt  string `yaml:"prompt"`
	Tier    string `yaml:"tier"`
	Harness string `yaml:"harness"`
	// Budget is the number of sessions a task may use.
	Budget *int `yaml:"budget"`
	// RunCostUSD and WeekCostUSD are, of the kinds observe, learn, onboard and project-review
	// only, the known cost
	// of one task and of those of 7 days past which no further one starts
	// until a person allows it.
	RunCostUSD  *float64 `yaml:"run_cost_usd"`
	WeekCostUSD *float64 `yaml:"week_cost_usd"`
}

// Repo is one entry of repos.
type Repo struct {
	// Repo is owner/name.
	Repo string `yaml:"repo" json:"-"`
	// Base is the branch the work is meant for.
	Base string `yaml:"base" json:"base"`
	// User owns the items of the repository: the user whose workers take
	// their jobs.
	User string `yaml:"user" json:"user"`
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
	// Rhythms are, by kind of task, how often the dispatcher starts one by
	// itself; a kind without an entry starts by command only.
	Rhythms map[string]Rhythm `yaml:"rhythms" json:"rhythms,omitempty"`

	// Off says that the repository is switched off, in the store or because it
	// was taken away while the dispatcher runs, see Live: it accepts no new
	// item and starts no new task, and its items in work go on with its
	// settings.
	Off bool `yaml:"-" json:"-"`
}

// Who starts a release of a repository, ReleaseSpec.Start.
const (
	StartPerson    = "person"
	StartMilestone = "milestone"
)

// ReleaseSpec is the section release of a repository.
type ReleaseSpec struct {
	// Start says whether a done milestone starts a release too; empty is
	// StartPerson.
	Start string `yaml:"release_start" json:"release_start,omitempty"`
	// CandidateWorkflow builds a candidate; empty takes the commit as one.
	CandidateWorkflow string `yaml:"candidate_workflow" json:"candidate_workflow"`
	// ReleaseWorkflow is followed after the merge; empty ends there.
	ReleaseWorkflow string `yaml:"release_workflow" json:"release_workflow"`
	// Test says that a session tries the candidate; nil is true.
	Test *bool `yaml:"test" json:"test"`
	// TestNeeds are the tags a worker that tries a candidate must have.
	TestNeeds []string `yaml:"test_needs" json:"test_needs"`
	// Faults says who releases the issues of faults; only propose so far.
	Faults string `yaml:"faults" json:"-"`
	// Check is the file of the repository with the instructions of the check
	// after a release; empty checks nothing.
	Check string `yaml:"release_check" json:"release_check,omitempty"`
}

// FaultsPropose leaves the release of the issue of a fault to a person.
const FaultsPropose = "propose"

func (r *ReleaseSpec) check(key string) error {
	for _, w := range []struct{ name, file string }{
		{"candidate_workflow", r.CandidateWorkflow}, {"release_workflow", r.ReleaseWorkflow},
	} {
		if w.file != "" && (strings.ContainsAny(w.file, "/\\ ") ||
			!(strings.HasSuffix(w.file, ".yml") || strings.HasSuffix(w.file, ".yaml"))) {
			return fmt.Errorf("%s.%s: %q is not the name of a workflow file, such as release.yml", key, w.name, w.file)
		}
	}
	if r.Start != "" && r.Start != StartPerson && r.Start != StartMilestone {
		return fmt.Errorf("%s.release_start: %q is not %s or %s", key, r.Start, StartPerson, StartMilestone)
	}
	if r.Check != "" && !validCheckFile(r.Check) {
		return fmt.Errorf("%s.release_check: %q is not the path of a file in the repository, such as docs/release-check.md", key, r.Check)
	}
	switch r.Faults {
	case "", FaultsPropose:
		return nil
	case "release":
		return fmt.Errorf("%s.faults: release is not built yet: partition does not release the issues of faults by itself; set %s",
			key, FaultsPropose)
	}
	return fmt.Errorf("%s.faults: %q is not %s", key, r.Faults, FaultsPropose)
}

// checkFileForm keeps out of a path what would not stand in a prompt as it is.
var checkFileForm = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)

// validCheckFile reports whether file names a file below the root of a
// repository.
func validCheckFile(file string) bool {
	return checkFileForm.MatchString(file) && !strings.HasSuffix(file, "/") && path.Clean(file) == file &&
		!path.IsAbs(file) && file != "." && file != ".." && !strings.HasPrefix(file, "../")
}

// ReleasePolicy returns the policy of a release of a repository;
// flow.ErrRepoNotConfigured for one without a release section.
func (f *File) ReleasePolicy(repo string) (flow.Policy, error) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || f.Repos[i].Release == nil || f.Repos[i].Off {
		return flow.Policy{}, fmt.Errorf("config %s: %s has no release section: %w", f.path, repo, flow.ErrRepoNotConfigured)
	}
	r := f.Repos[i]
	p := flow.DefaultPolicy(r.User, r.Base)
	p.Prompts = map[string]string{}
	p.Release = &flow.ReleaseSettings{
		CandidateWorkflow: r.Release.CandidateWorkflow, ReleaseWorkflow: r.Release.ReleaseWorkflow,
		Test: r.Release.Test == nil || *r.Release.Test, TestNeeds: r.Release.TestNeeds, Faults: FaultsPropose, Check: r.Release.Check,
	}
	return p, nil
}

// ReleaseRepositories returns the names of the repositories with a release
// section.
func (f *File) ReleaseRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.Release != nil && !r.Off {
			names = append(names, r.Repo)
		}
	}
	return names
}

// StartsByMilestone reports whether a done milestone starts a release of the
// repository.
func (f *File) StartsByMilestone(repo string) bool {
	return slices.ContainsFunc(f.Repos, func(r Repo) bool {
		return strings.EqualFold(r.Repo, repo) && !r.Off && r.Release != nil && r.Release.Start == StartMilestone
	})
}

// ProposalLabel is the only label of a proposal of the dispatcher. It releases
// nothing.
const ProposalLabel = "partition:proposal"

// RefinementLabel is the only label of the collecting issue of a refine run.
// An issue with it is never accepted.
const RefinementLabel = "partition:refinement"

// DefaultPlanLabel is the plan label when a repository names none.
const DefaultPlanLabel = "partition:plan"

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

// FlowSpec is one named policy of flows.
type FlowSpec struct {
	// Flow is the name of a registered flow.
	Flow string `yaml:"flow"`
	// Version is the version of the flow new items start on; nil is the
	// latest one. An item keeps the version it started on.
	Version *int `yaml:"version"`
	// Roles sets the prompt, tier and harness of the sessions of a role.
	Roles map[string]Role `yaml:"roles"`
	// Budget is the number of worker sessions an item may use.
	Budget *int `yaml:"budget"`
	// ConflictBudget is the number of sessions an item may use to solve
	// conflicts with the base.
	ConflictBudget *int `yaml:"conflict_budget"`
	// Gates are gates a merge must pass on top of those of the flow.
	Gates []string `yaml:"gates"`
	// MergeMethod is merge, squash or rebase.
	MergeMethod string `yaml:"merge_method"`
	// ChecksTimeoutMinutes bounds the wait for the checks of an approved head.
	ChecksTimeoutMinutes *int `yaml:"checks_timeout_minutes"`
	// BaseTimeoutMinutes bounds the wait for a red base to turn green.
	BaseTimeoutMinutes *int `yaml:"base_timeout_minutes"`
	// Steps switches optional steps of the flow on or off; the order of the
	// steps belongs to the flow.
	Steps map[string]string `yaml:"steps"`
	// Reproduction is "required" when an implement session has to show that its
	// test fails without the fix, for a flow that knows it; nil asks for
	// nothing.
	Reproduction *string `yaml:"reproduction"`
	// RepeatReview is "changes" when the review after a fix looks at the
	// findings and what changed since, for a flow that knows it; nil leaves it
	// a full review.
	RepeatReview *string `yaml:"repeat_review"`
	// Pictures are the paths whose change needs pictures linked in the pull
	// request, for a flow that knows it; nil asks for none.
	Pictures []string `yaml:"pictures"`
}

// Role is one role of a flows entry; what it leaves out stays as the flow has
// it.
type Role struct {
	// Prompt is a file, relative to the directory of partition.yaml.
	Prompt  string `yaml:"prompt"`
	Tier    string `yaml:"tier"`
	Harness string `yaml:"harness"`
}

// Route is one entry of routes. The first route that matches applies.
type Route struct {
	// Repo is owner/name; empty matches every repository, the default.
	Repo string `yaml:"repo"`
	// Policy is the name of an entry of flows.
	Policy string `yaml:"policy"`
	// Label matches an item whose issue has this label at acceptance, compared
	// without case; empty matches every label.
	Label string `yaml:"label"`
}

// resolved is a flows entry with its prompt files read, without the user and
// base of a repository.
type resolved struct {
	flow string
	// version is the one the entry names, zero without one; latest is the
	// highest registered.
	version int
	latest  int
	policy  flow.Policy
}

// movedKeys are the keys of partition.yaml whose settings are in the store.
var movedKeys = []string{"daily_cost_limit", "workers", "repos", "github.accept_label", "github.skip_labels"}

// KeysOfTheStore are the keys a partition.yaml is refused with, because their
// settings are in the store.
func KeysOfTheStore() []string { return slices.Clone(movedKeys) }

// MovedKeys are the keys the file has although their settings are in the store.
func (f *File) MovedKeys() []string { return f.moved }

// Load reads and checks partition.yaml as LoadMoved does, and refuses a file
// that has a moved key.
func Load(path string, flows *flow.Registry) (*File, error) {
	f, err := LoadMoved(path, flows)
	if err != nil {
		return nil, err
	}
	if len(f.moved) != 0 {
		keys := strings.Join(f.moved, ", ")
		return nil, fmt.Errorf("config %s: %s: is kept in the store now (ADR 0010): run `partition config import %s --by <user>`, "+
			"then delete %s from the file", path, keys, path, keys)
	}
	return f, nil
}

// LoadMoved reads and checks partition.yaml, also one with moved keys, for
// their import: every flow, role, gate and prompt file
// it names must exist. The users it names are checked by CheckUsers. An error
// names the file, the key and the reason.
func LoadMoved(path string, flows *flow.Registry) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	f := &File{path: path, policies: map[string]resolved{}, tasks: map[string]flow.Policy{}}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("config %s: more than one YAML document", path)
	}
	// A key without a value is there too.
	var keys map[string]yaml.Node
	if err := yaml.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	for _, key := range movedKeys {
		section, name, nested := strings.Cut(key, ".")
		node, ok := keys[section]
		if ok && nested {
			var inner map[string]yaml.Node
			if err := node.Decode(&inner); err != nil {
				return nil, fmt.Errorf("config %s: %s: %w", path, section, err)
			}
			_, ok = inner[name]
		}
		if ok {
			f.moved = append(f.moved, key)
		}
	}
	if f.GitHub != nil {
		f.accept, f.skip = f.GitHub.AcceptLabel, f.GitHub.SkipLabels
	}
	if err := f.check(flows); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return f, nil
}

func (f *File) check(flows *flow.Registry) error {
	if _, err := f.checkRepos(); err != nil {
		return err
	}
	if err := f.checkPerRepo(); err != nil {
		return err
	}
	if len(f.Flows) == 0 {
		return errors.New("flows: names no policy")
	}
	for _, name := range slices.Sorted(maps.Keys(f.Flows)) {
		r, err := f.resolve("flows."+name, f.Flows[name], flows)
		if err != nil {
			return err
		}
		f.policies[name] = r
	}
	if err := f.checkTasks(flows); err != nil {
		return err
	}
	hasDefault := false
	for i, route := range f.Routes {
		key := fmt.Sprintf("routes[%d]", i)
		if route.Repo == "" {
			if route.Label == "" {
				hasDefault = true
			}
		} else if !validRepository(route.Repo) {
			return fmt.Errorf("%s.repo: %q is not a repository (owner/name)", key, route.Repo)
		}
		if _, ok := f.Flows[route.Policy]; !ok {
			return fmt.Errorf("%s.policy: no entry %q in flows", key, route.Policy)
		}
	}
	if !hasDefault {
		return errors.New("routes: a default, a route without repo or label, is required")
	}
	if f.Backup != nil && strings.TrimSpace(f.Backup.Command) == "" {
		return errors.New("backup.command: is required")
	}
	if f.DailyCostLimit != nil {
		if err := f.DailyCostLimit.Check(); err != nil {
			return err
		}
	}
	if err := f.checkWorkers(); err != nil {
		return err
	}
	if f.Web != nil {
		if err := f.Web.check(f.path); err != nil {
			return err
		}
	}
	if f.Notify != nil {
		if f.Notify.URLFile == "" {
			return errors.New("notify.url_file: is required")
		}
		f.Notify.URLFile = expandHome(f.Notify.URLFile, f.path)
	}
	if f.GitHub != nil {
		switch f.GitHub.Reader {
		case "":
			f.GitHub.Reader = ReaderREST
		case ReaderREST, ReaderPinax:
		default:
			return fmt.Errorf("github.reader: %q is not %s or %s", f.GitHub.Reader, ReaderREST, ReaderPinax)
		}
		if f.GitHub.AppConfig != "" && (f.GitHub.AppID != "" || f.GitHub.AppKeyFile != "") {
			return errors.New("github.app_config: is not allowed together with github.app_id or github.app_key_file")
		}
		f.GitHub.AppConfig = expandHome(f.GitHub.AppConfig, f.path)
		f.GitHub.AppKeyFile = expandHome(f.GitHub.AppKeyFile, f.path)
		f.GitHub.WebhookSecretFile = expandHome(f.GitHub.WebhookSecretFile, f.path)
	}
	return nil
}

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
	case slices.ContainsFunc(labels.Skip, is):
		return fmt.Errorf("%s.refine_label: %q is a skip label", key, name)
	case slices.ContainsFunc(r.planLabels(), is):
		return fmt.Errorf("%s.refine_label: %q is the plan label", key, name)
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

// refinedProposalLabel is the label beside the refine label with which a
// refine run takes a proposal.
const refinedProposalLabel = "pbi"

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

// resolve checks a flows entry and builds its policy from the defaults of the
// flow.
func (f *File) resolve(key string, spec FlowSpec, flows *flow.Registry) (resolved, error) {
	none := resolved{}
	fl, ok := flows.Latest(spec.Flow)
	if !ok {
		return none, fmt.Errorf("%s.flow: no flow %q is registered", key, spec.Flow)
	}
	if flow.IsTask(fl) {
		return none, fmt.Errorf("%s.flow: %q is the flow of a task, which no route gives to an issue; set it in tasks", key, spec.Flow)
	}
	if spec.Flow == flow.NameRelease {
		return none, fmt.Errorf("%s.flow: %q is the flow of releases, which no route gives to an issue", key, spec.Flow)
	}
	// named is the flow as the errors below name it: with the version when the
	// entry sets one, since its roles and steps are those of that version.
	latest, version, named := fl.Version(), 0, spec.Flow
	if v := spec.Version; v != nil {
		if fl, ok = flows.Get(spec.Flow, *v); !ok {
			return none, fmt.Errorf("%s.version: flow %s has no version %d; its versions are %v", key, spec.Flow, *v, flows.Versions(spec.Flow))
		}
		version, named = *v, fmt.Sprintf("%s v%d", spec.Flow, *v)
	}
	p := flow.DefaultPolicy("", "")
	var optional []string
	if o, ok := fl.(flow.OptionalSteps); ok {
		optional = o.OptionalSteps()
	}
	for _, step := range slices.Sorted(maps.Keys(spec.Steps)) {
		stepKey, value := key+".steps."+step, spec.Steps[step]
		if !slices.Contains(optional, step) {
			return none, fmt.Errorf("%s: flow %s has no optional step %q; its optional steps are %v", stepKey, named, step, optional)
		}
		switch value {
		case "on":
		case "off":
			p.StepsOff = append(p.StepsOff, step)
		default:
			return none, fmt.Errorf("%s: %q is not on or off; the optional steps are %v", stepKey, value, optional)
		}
	}
	if r := spec.Reproduction; r != nil {
		if _, ok := fl.(flow.PolicyReproduction); !ok {
			return none, fmt.Errorf("%s.reproduction: flow %s does not know it", key, named)
		}
		if *r != flow.ReproductionRequired {
			return none, fmt.Errorf("%s.reproduction: %q is not %s; leave the key out to ask for nothing", key, *r, flow.ReproductionRequired)
		}
		p.Reproduction = *r
	}
	if r := spec.RepeatReview; r != nil {
		if _, ok := fl.(flow.PolicyRepeatReview); !ok {
			return none, fmt.Errorf("%s.repeat_review: flow %s does not know it", key, named)
		}
		if *r != flow.RepeatReviewChanges {
			return none, fmt.Errorf("%s.repeat_review: %q is not %s; leave the key out for a full review", key, *r, flow.RepeatReviewChanges)
		}
		p.RepeatReview = *r
	}
	if spec.Pictures != nil {
		if _, ok := fl.(flow.PolicyPictures); !ok {
			return none, fmt.Errorf("%s.pictures: flow %s does not know it", key, named)
		}
		if err := checkPaths(key+".pictures", spec.Pictures, "ask for no pictures"); err != nil {
			return none, err
		}
		p.Pictures = slices.Clone(spec.Pictures)
	}
	if spec.Budget != nil {
		if *spec.Budget < 1 || *spec.Budget > maxBudget {
			return none, fmt.Errorf("%s.budget: %d is not from 1 to %d", key, *spec.Budget, maxBudget)
		}
		p.Budget = *spec.Budget
	}
	if b := spec.ConflictBudget; b != nil {
		if *b < 1 || *b > maxBudget {
			return none, fmt.Errorf("%s.conflict_budget: %d is not from 1 to %d", key, *b, maxBudget)
		}
		p.ConflictBudget = *b
	}
	if spec.MergeMethod != "" {
		if !slices.Contains(flow.MergeMethods, spec.MergeMethod) {
			return none, fmt.Errorf("%s.merge_method: %q is not one of %v", key, spec.MergeMethod, flow.MergeMethods)
		}
		p.MergeMethod = spec.MergeMethod
	}
	if m := spec.ChecksTimeoutMinutes; m != nil {
		if *m < 1 || *m > maxTimeout {
			return none, fmt.Errorf("%s.checks_timeout_minutes: %d is not from 1 to %d", key, *m, maxTimeout)
		}
		p.ChecksTimeoutMinutes = *m
	}
	if m := spec.BaseTimeoutMinutes; m != nil {
		if *m < 1 || *m > maxTimeout {
			return none, fmt.Errorf("%s.base_timeout_minutes: %d is not from 1 to %d", key, *m, maxTimeout)
		}
		p.BaseTimeoutMinutes = *m
	}
	var policyGates []string
	if g, ok := fl.(flow.PolicyGates); ok {
		policyGates = g.PolicyGates()
	}
	for i, gate := range spec.Gates {
		if !slices.Contains(flow.GateNames(), gate) {
			return none, fmt.Errorf("%s.gates[%d]: no gate %q; the gates are %v", key, i, gate, flow.GateNames())
		}
		if !slices.Contains(policyGates, gate) {
			return none, fmt.Errorf("%s.gates[%d]: flow %s has no gate %q; its gates are %v", key, i, named, gate, policyGates)
		}
	}
	p.Gates = spec.Gates
	for _, name := range slices.Sorted(maps.Keys(spec.Roles)) {
		role, roleKey := spec.Roles[name], key+".roles."+name
		if !slices.Contains(fl.Roles(), name) {
			return none, fmt.Errorf("%s: flow %s has no role %q; its roles are %v", roleKey, named, name, fl.Roles())
		}
		if role.Prompt != "" {
			text, err := os.ReadFile(f.abs(role.Prompt))
			if err != nil {
				return none, fmt.Errorf("%s.prompt: %w", roleKey, err)
			}
			if strings.TrimSpace(string(text)) == "" {
				return none, fmt.Errorf("%s.prompt: %s is empty", roleKey, f.abs(role.Prompt))
			}
			p.Prompts[name] = string(text)
		}
		if role.Tier != "" || role.Harness != "" {
			if p.Roles == nil {
				p.Roles = map[string]flow.RoleOverride{}
			}
			p.Roles[name] = flow.RoleOverride{Tier: role.Tier, Harness: role.Harness}
		}
	}
	return resolved{flow: spec.Flow, version: version, latest: latest, policy: p}, nil
}

// checkTasks builds the policy of every kind of task from its built-in
// defaults and its entry of tasks.
func (f *File) checkTasks(flows *flow.Registry) error {
	var kinds []string
	for _, fl := range flows.All() {
		if t, ok := fl.(flow.TaskFlow); ok && !slices.Contains(kinds, t.TaskKind()) {
			kinds = append(kinds, t.TaskKind())
			f.tasks[t.TaskKind()] = flow.DefaultTaskPolicy("", "", t.TaskKind())
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(f.Tasks)) {
		spec, key := f.Tasks[kind], "tasks."+kind
		p, ok := f.tasks[kind]
		if !ok {
			return fmt.Errorf("%s: there is no kind of task %q; the kinds are %v", key, kind, kinds)
		}
		if spec.Prompt != "" {
			text, err := os.ReadFile(f.abs(spec.Prompt))
			if err != nil {
				return fmt.Errorf("%s.prompt: %w", key, err)
			}
			if strings.TrimSpace(string(text)) == "" {
				return fmt.Errorf("%s.prompt: %s is empty", key, f.abs(spec.Prompt))
			}
			p.Prompts[kind] = string(text)
		}
		if spec.Tier != "" {
			p.Tier = spec.Tier
		}
		if spec.Harness != "" {
			p.Harness = spec.Harness
		}
		if b := spec.Budget; b != nil {
			if *b < 1 || *b > maxBudget {
				return fmt.Errorf("%s.budget: %d is not from 1 to %d", key, *b, maxBudget)
			}
			p.Budget = *b
		}
		for _, limit := range []struct {
			name  string
			value *float64
		}{{"run_cost_usd", spec.RunCostUSD}, {"week_cost_usd", spec.WeekCostUSD}} {
			switch v := limit.value; {
			case v == nil:
			case kind != flow.KindObserve && kind != flow.KindProjectReview && kind != flow.KindLearn && kind != flow.KindOnboard:
				return fmt.Errorf("%s.%s: only the kinds %s, %s, %s and %s have this limit", key, limit.name, flow.KindObserve, flow.KindLearn, flow.KindProjectReview, flow.KindOnboard)
			case !(*v > 0) || math.IsInf(*v, 1):
				return fmt.Errorf("%s.%s: is a positive amount", key, limit.name)
			}
		}
		f.tasks[kind] = p
	}
	return nil
}

// TaskPolicy returns the policy of a task of a kind in a repository, with the
// user and base of the repository; flow.ErrRepoNotConfigured for one that is
// not listed, and for one that is switched off unless the kind tries the
// candidate of a release or checks what it published, which is work of a
// release that goes on, and unless it onboards it, which a person does before
// switching it on.
func (f *File) TaskPolicy(repo, kind string) (flow.Policy, error) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || f.Repos[i].Off && kind != flow.KindCandidate && kind != flow.KindReleaseCheck && kind != flow.KindOnboard {
		return flow.Policy{}, fmt.Errorf("config %s: %s: %w", f.path, repo, flow.ErrRepoNotConfigured)
	}
	p, ok := f.tasks[kind]
	if !ok {
		return flow.Policy{}, fmt.Errorf("config %s: there is no kind of task %q", f.path, kind)
	}
	p.User, p.Base = f.Repos[i].User, f.Repos[i].Base
	return p, nil
}

// TaskCostLimits returns the limits of the known cost of one task of a kind and
// of those of 7 days, of the kind observe, learn, project-review or onboard.
func (f *File) TaskCostLimits(kind string) (run, week float64) {
	run, week = flow.DefaultObserveRunCostUSD, flow.DefaultObserveWeekCostUSD
	switch kind {
	case flow.KindLearn:
		run, week = flow.DefaultLearnRunCostUSD, flow.DefaultLearnWeekCostUSD
	case flow.KindOnboard:
		run, week = flow.DefaultOnboardRunCostUSD, flow.DefaultOnboardWeekCostUSD
	case flow.KindProjectReview:
		run, week = flow.DefaultProjectReviewRunCostUSD, flow.DefaultProjectReviewWeekCostUSD
	}
	spec := f.Tasks[kind]
	if spec.RunCostUSD != nil {
		run = *spec.RunCostUSD
	}
	if spec.WeekCostUSD != nil {
		week = *spec.WeekCostUSD
	}
	return run, week
}

// abs is a path of the file, relative to its directory.
func (f *File) abs(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(f.path), path)
}

// expandHome resolves a path of the file: a leading ~/ is the home directory,
// another relative path is below the directory of the file. Empty stays empty.
func expandHome(path, file string) string {
	// A value of several lines is no path; it stays as written for its check.
	if path == "" || strings.Contains(path, "\n") || strings.HasPrefix(path, "-----BEGIN") {
		return path
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return (&File{path: file}).abs(path)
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

// Route returns the flow and the policy of an item of a repository, whose issue
// has the labels at its acceptance: the named policy of the first route that
// matches, with the user and base of the repository. The version is the one the
// policy names; zero is the latest. Of the labels flow:risky, flow:bug and
// flow:docs only the strictest counts, whatever the order of the routes.
func (f *File) Route(repo string, labels []string) (string, int, flow.Policy, error) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return "", 0, flow.Policy{}, fmt.Errorf("config %s: repository %s is not listed", f.path, repo)
	}
	if route := f.routeOf(repo, strictest(labels)); route != nil {
		r := f.policies[route.Policy]
		p := r.policy
		p.User, p.Base = f.Repos[i].User, f.Repos[i].Base
		return r.flow, r.version, p, nil
	}
	return "", 0, flow.Policy{}, fmt.Errorf("config %s: no route for %s", f.path, repo)
}

// routeOf returns the first route that matches an issue of a repository with
// these labels, nil without one.
func (f *File) routeOf(repo string, labels []string) *Route {
	for i, route := range f.Routes {
		if route.Repo != "" && !strings.EqualFold(route.Repo, repo) {
			continue
		}
		if route.Label != "" && !slices.ContainsFunc(LabelNames(route.Label, f.OldLabelsEnded(repo)), func(name string) bool {
			return hasLabel(labels, name)
		}) {
			continue
		}
		return &f.Routes[i]
	}
	return nil
}

// RouteStart is one entry of routes with what its policy says about the flow.
type RouteStart struct {
	// Repo and Label are those of the route, as the file writes them.
	Repo   string
	Label  string
	Policy string
	Flow   string
	// Version is the version new items start on.
	Version  int
	StepsOff []string
	Gates    []string
}

// RouteStarts returns every route, in the order they are tried. It holds no
// prompt and no path of the file.
func (f *File) RouteStarts() []RouteStart {
	out := make([]RouteStart, 0, len(f.Routes))
	for _, route := range f.Routes {
		r := f.policies[route.Policy]
		version := r.version
		if version == 0 {
			version = r.latest
		}
		out = append(out, RouteStart{
			Repo: route.Repo, Label: route.Label, Policy: route.Policy, Flow: r.flow, Version: version,
			StepsOff: slices.Clone(r.policy.StepsOff), Gates: slices.Clone(r.policy.Gates),
		})
	}
	return out
}

// Start is what new items of a repository start on by one of its routes.
type Start struct {
	Repo string
	// Label is that of the route; empty for the default of the repository.
	Label  string
	Policy string
	Flow   string
	// Version is the version new items start on, Latest the highest registered.
	Version int
	Latest  int
	// Pinned says that the policy names the version.
	Pinned bool
}

// Starts returns, per repository in the order of repos, the routes that can
// apply to it in the order they are tried, up to the first without a label.
func (f *File) Starts() []Start {
	var starts []Start
	for _, repo := range f.Repos {
		if repo.Off {
			continue
		}
		labels := map[string]bool{}
		for _, route := range f.Routes {
			label := strings.ToLower(route.Label)
			if route.Repo != "" && !strings.EqualFold(route.Repo, repo.Repo) || labels[label] {
				continue
			}
			labels[label] = true
			r := f.policies[route.Policy]
			s := Start{
				Repo: repo.Repo, Label: route.Label, Policy: route.Policy,
				Flow: r.flow, Version: r.version, Latest: r.latest, Pinned: r.version != 0,
			}
			if !s.Pinned {
				s.Version = s.Latest
			}
			starts = append(starts, s)
			if route.Label == "" {
				break
			}
		}
	}
	return starts
}

// CheckUsers checks that the user of every repository exists.
func (f *File) CheckUsers(ctx context.Context, exists func(context.Context, string) (bool, error)) error {
	for i, r := range f.Repos {
		key := fmt.Sprintf("config %s: repos[%d].user", f.path, i)
		if f.stored {
			key = "repository " + r.Repo + ": user"
		}
		ok, err := exists(ctx, r.User)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		if !ok {
			return fmt.Errorf("%s: there is no user %q; add it with partition user create", key, r.User)
		}
	}
	return nil
}
