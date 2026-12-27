package config

import (
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
)

// TaskSpec is the settings of one kind of task (ADR 0006).
type TaskSpec struct {
	// Prompt is a file, relative to the directory of partition.yaml.
	Prompt  string `yaml:"prompt"`
	Tier    string `yaml:"tier"`
	Harness string `yaml:"harness"`
	// Budget is the number of sessions a task may use.
	Budget *int `yaml:"budget"`
	// RunCostUSD and WeekCostUSD are, of the kinds observe, learn, onboard, project-review and
	// breakdown only, the known cost
	// of one task and of those of 7 days past which no further one starts
	// until a person allows it.
	RunCostUSD  *float64 `yaml:"run_cost_usd"`
	WeekCostUSD *float64 `yaml:"week_cost_usd"`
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
			case kind != flow.KindObserve && kind != flow.KindProjectReview && kind != flow.KindLearn && kind != flow.KindOnboard && kind != flow.KindBreakdown:
				return fmt.Errorf("%s.%s: only the kinds %s, %s, %s, %s and %s have this limit", key, limit.name, flow.KindObserve, flow.KindLearn, flow.KindProjectReview, flow.KindBreakdown, flow.KindOnboard)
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
// of those of 7 days, of the kind observe, learn, project-review, breakdown or onboard.
func (f *File) TaskCostLimits(kind string) (run, week float64) {
	run, week = flow.DefaultObserveRunCostUSD, flow.DefaultObserveWeekCostUSD
	switch kind {
	case flow.KindLearn:
		run, week = flow.DefaultLearnRunCostUSD, flow.DefaultLearnWeekCostUSD
	case flow.KindOnboard:
		run, week = flow.DefaultOnboardRunCostUSD, flow.DefaultOnboardWeekCostUSD
	case flow.KindProjectReview:
		run, week = flow.DefaultProjectReviewRunCostUSD, flow.DefaultProjectReviewWeekCostUSD
	case flow.KindBreakdown:
		run, week = flow.DefaultBreakdownRunCostUSD, flow.DefaultBreakdownWeekCostUSD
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
