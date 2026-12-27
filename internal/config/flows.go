package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/GravionLabs/partition/internal/flow"
	"go.yaml.in/yaml/v3"
)

// Limits of a flows entry, those of schema/flow/policy.schema.json.
const (
	maxBudget  = 1000
	maxTimeout = 10080
)

// FlowSpec is one named policy of flows.
type FlowSpec struct {
	// Flow is the name of a registered flow.
	Flow string `yaml:"flow"`
	// Version is the version of the flow new items start on; nil is the
	// latest one. An item keeps the version it started on.
	Version *int `yaml:"version"`
	// Roles sets the prompt, tier, harness and model of the sessions of a role.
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
	// Merge is direct, the default, or train (docs/flow.md#merge-train);
	// TrainSize and TrainWaitMinutes are only with train.
	Merge            string `yaml:"merge"`
	TrainSize        *int   `yaml:"train_size"`
	TrainWaitMinutes *int   `yaml:"train_wait_minutes"`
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

// train reads merge, train_size and train_wait_minutes into the policy. With
// direct the policy is as without the keys.
func (s FlowSpec) train(key string, p *flow.Policy) error {
	switch s.Merge {
	case "", flow.MergeDirect:
		if s.TrainSize != nil || s.TrainWaitMinutes != nil {
			return fmt.Errorf("%s: train_size and train_wait_minutes are only with merge: %s", key, flow.MergeTrain)
		}
		return nil
	case flow.MergeTrain:
	default:
		return fmt.Errorf("%s.merge: %q is not %s or %s", key, s.Merge, flow.MergeDirect, flow.MergeTrain)
	}
	p.Merge, p.TrainSize, p.TrainWaitMinutes = flow.MergeTrain, flow.DefaultTrainSize, flow.DefaultTrainWaitMinutes
	if n := s.TrainSize; n != nil {
		if *n < 1 || *n > maxBudget {
			return fmt.Errorf("%s.train_size: %d is not from 1 to %d", key, *n, maxBudget)
		}
		p.TrainSize = *n
	}
	if m := s.TrainWaitMinutes; m != nil {
		if *m < 1 || *m > maxTimeout {
			return fmt.Errorf("%s.train_wait_minutes: %d is not from 1 to %d", key, *m, maxTimeout)
		}
		p.TrainWaitMinutes = *m
	}
	return nil
}

// timeouts reads checks_timeout_minutes and base_timeout_minutes into the
// policy.
func (s FlowSpec) timeouts(key string, p *flow.Policy) error {
	if m := s.ChecksTimeoutMinutes; m != nil {
		if *m < 1 || *m > maxTimeout {
			return fmt.Errorf("%s.checks_timeout_minutes: %d is not from 1 to %d", key, *m, maxTimeout)
		}
		p.ChecksTimeoutMinutes = *m
	}
	if m := s.BaseTimeoutMinutes; m != nil {
		if *m < 1 || *m > maxTimeout {
			return fmt.Errorf("%s.base_timeout_minutes: %d is not from 1 to %d", key, *m, maxTimeout)
		}
		p.BaseTimeoutMinutes = *m
	}
	return nil
}

// Role is one role of a flows entry; what it leaves out stays as the flow has
// it.
type Role struct {
	// Prompt is a file, relative to the directory of partition.yaml.
	Prompt  string `yaml:"prompt"`
	Tier    string `yaml:"tier"`
	Harness string `yaml:"harness"`
	// Model is a node, as a missing key and an empty value differ.
	Model yaml.Node `yaml:"model"`
}

// model reads the key model of a role: empty without the key. A key without a
// usable name is refused.
func (r Role) model() (string, error) {
	n := r.Model
	if n.Kind == 0 {
		return "", nil
	}
	if n.Kind == yaml.AliasNode {
		n = *n.Alias
	}
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" || n.Value == "" ||
		strings.ContainsFunc(n.Value, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }) {
		return "", errors.New("is not the name of a model: it is empty, or has a space or a control character")
	}
	return n.Value, nil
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
	if err := spec.train(key, &p); err != nil {
		return none, err
	}
	if err := spec.timeouts(key, &p); err != nil {
		return none, err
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
	if err := f.resolveRoles(key, named, fl, spec.Roles, &p); err != nil {
		return none, err
	}
	return resolved{flow: spec.Flow, version: version, latest: latest, policy: p}, nil
}

// resolveRoles checks the roles of a flows entry and puts what they set into
// the policy. named is the flow as the errors name it.
func (f *File) resolveRoles(key, named string, fl flow.Flow, roles map[string]Role, p *flow.Policy) error {
	for _, name := range slices.Sorted(maps.Keys(roles)) {
		role, roleKey := roles[name], key+".roles."+name
		if !slices.Contains(fl.Roles(), name) {
			return fmt.Errorf("%s: flow %s has no role %q; its roles are %v", roleKey, named, name, fl.Roles())
		}
		if role.Prompt != "" {
			text, err := os.ReadFile(f.abs(role.Prompt))
			if err != nil {
				return fmt.Errorf("%s.prompt: %w", roleKey, err)
			}
			if strings.TrimSpace(string(text)) == "" {
				return fmt.Errorf("%s.prompt: %s is empty", roleKey, f.abs(role.Prompt))
			}
			p.Prompts[name] = string(text)
		}
		model, err := role.model()
		if err != nil {
			return fmt.Errorf("%s.model: %w", roleKey, err)
		}
		if role.Tier != "" || role.Harness != "" || model != "" {
			if p.Roles == nil {
				p.Roles = map[string]flow.RoleOverride{}
			}
			p.Roles[name] = flow.RoleOverride{Tier: role.Tier, Harness: role.Harness, Model: model}
		}
	}
	return nil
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

// MergesByTrain reports whether a route of the repository gives a policy with
// merge: train.
func (f *File) MergesByTrain(repo string) bool {
	return slices.ContainsFunc(f.Routes, func(r Route) bool {
		return (r.Repo == "" || strings.EqualFold(r.Repo, repo)) && f.policies[r.Policy].policy.Merge == flow.MergeTrain
	})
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
