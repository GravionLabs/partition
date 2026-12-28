package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestFlowsCannotNameAFlowOfATask(t *testing.T) {
	path := writeFile(t, strings.Replace(validFile, "flow: default", "flow: acceptance", 1))
	if _, err := LoadMoved(path, flow.Builtin()); err == nil || !strings.Contains(err.Error(), "is the flow of a task") {
		t.Errorf("err = %v", err)
	}
}

func TestTaskPolicyHasDefaultsAndTheSettingsOfItsKind(t *testing.T) {
	f, err := LoadMoved(writeFile(t, validFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.TaskPolicy("gravionlabs/other", flow.KindAcceptance)
	if err != nil {
		t.Fatal(err)
	}
	if p.User != "second" || p.Base != "main" || p.Budget != flow.DefaultTaskBudget || p.Tier != flow.DefaultTier ||
		p.Harness != flow.DefaultHarness || p.Prompt(flow.KindAcceptance) == "" {
		t.Errorf("policy %+v", p)
	}
	if _, err := f.TaskPolicy("a/b", flow.KindAcceptance); !errors.Is(err, flow.ErrRepoNotConfigured) {
		t.Errorf("unlisted: %v", err)
	}

	set := validFile + "tasks:\n  acceptance: {prompt: prompts/implement.md, tier: strong, harness: copilot, budget: 1}\n"
	if f, err = LoadMoved(writeFile(t, set), flow.Builtin()); err != nil {
		t.Fatal(err)
	}
	p, err = imported(t, f).TaskPolicy("GravionLabs/other", flow.KindAcceptance)
	if err != nil || p.Tier != "strong" || p.Harness != "copilot" || p.Budget != 1 || p.Prompt(flow.KindAcceptance) != "Do {repo}#{item}." {
		t.Errorf("policy %+v, %v", p, err)
	}
	for entry, want := range map[string]string{
		"nothing: {}":                            `tasks.nothing: there is no kind of task "nothing"; the kinds are [acceptance breakdown candidate learn observe onboard plan project-review red-base refine refine-answers release-check sync]`,
		"acceptance: {budget: 0}":                "tasks.acceptance.budget: 0 is not from 1",
		"acceptance: {prompt: prompts/no.md}":    "tasks.acceptance.prompt: open",
		"acceptance: {prompt: prompts/empty.md}": "tasks.acceptance.prompt:",
	} {
		_, err := LoadMoved(writeFile(t, validFile+"tasks:\n  "+entry+"\n"), flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", entry, err, want)
		}
	}
}

func TestRedBaseIssuesAreOffUnlessARepositorySetsThem(t *testing.T) {
	f, err := LoadMoved(writeFile(t, validFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if got := f.RedBaseRepositories(); len(got) != 0 {
		t.Errorf("by default %v", got)
	}
	set := strings.Replace(validFile, "user: owner}", "user: owner, red_base_issues: true}", 1)
	if f, err = LoadMoved(writeFile(t, set), flow.Builtin()); err != nil {
		t.Fatal(err)
	}
	if got := f.RedBaseRepositories(); len(got) != 1 || got[0] != f.Repos[0].Repo {
		t.Errorf("set: %v", got)
	}
}

func TestDependencyIssuesAreOffUnlessARepositorySetsThem(t *testing.T) {
	f, err := LoadMoved(writeFile(t, validFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	name := f.Repos[0].Repo
	if got := f.DependencyRepositories(); len(got) != 0 || f.DependencyIssues(name) {
		t.Errorf("by default %v", got)
	}
	set := strings.Replace(validFile, "user: owner}", "user: owner, dependency_issues: true}", 1)
	if f, err = LoadMoved(writeFile(t, set), flow.Builtin()); err != nil {
		t.Fatal(err)
	}
	if got := f.DependencyRepositories(); len(got) != 1 || got[0] != name || !f.DependencyIssues(name) || f.DependencyIssues("a/b") {
		t.Errorf("set: %v", got)
	}
}

func TestTheCostLimitsOfAnObservation(t *testing.T) {
	load := func(tasks string) (*File, error) { return LoadMoved(writeFile(t, validFile+tasks), flow.Builtin()) }
	f, err := load("")
	if err != nil {
		t.Fatal(err)
	}
	if run, week := costsOf(f, flow.KindObserve); run != 5 || week != 20 {
		t.Errorf("by default %v, %v", run, week)
	}
	if f, err = load("tasks:\n  observe: {run_cost_usd: 1.5, week_cost_usd: 8}\n"); err != nil {
		t.Fatal(err)
	}
	if run, week := costsOf(f, flow.KindObserve); run != 1.5 || week != 8 {
		t.Errorf("set %v, %v", run, week)
	}
	for entry, want := range map[string]string{
		"observe: {run_cost_usd: 0}":     "tasks.observe.run_cost_usd: is a positive amount",
		"observe: {week_cost_usd: .inf}": "tasks.observe.week_cost_usd: is a positive amount",
		"acceptance: {run_cost_usd: 1}":  "only the kinds observe, learn, project-review, breakdown and onboard",
	} {
		if _, err := load("tasks:\n  " + entry + "\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", entry, err, want)
		}
	}
}

func TestTheCostLimitsOfALearnTask(t *testing.T) {
	load := func(tasks string) *File {
		t.Helper()
		f, err := LoadMoved(writeFile(t, validFile+tasks), flow.Builtin())
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if run, week := costsOf(load(""), flow.KindLearn); run != 5 || week != 20 {
		t.Errorf("by default %v, %v", run, week)
	}
	f := load("tasks:\n  learn: {run_cost_usd: 2, week_cost_usd: 6}\n")
	if run, week := costsOf(f, flow.KindLearn); run != 2 || week != 6 {
		t.Errorf("set %v, %v", run, week)
	}
}

func TestTheCostLimitsOfAProjectReview(t *testing.T) {
	load := func(tasks string) *File {
		t.Helper()
		f, err := LoadMoved(writeFile(t, validFile+tasks), flow.Builtin())
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if run, week := costsOf(load(""), flow.KindProjectReview); run != 25 || week != 100 {
		t.Errorf("by default %v, %v", run, week)
	}
	f := load("tasks:\n  project-review: {run_cost_usd: 3, week_cost_usd: 9}\n")
	if run, week := costsOf(f, flow.KindProjectReview); run != 3 || week != 9 {
		t.Errorf("set %v, %v", run, week)
	}
	// Those of observe stay as they are.
	if run, week := costsOf(f, flow.KindObserve); run != 5 || week != 20 {
		t.Errorf("of observe %v, %v", run, week)
	}
}

func TestTheTierOfARefinementIsStrongUnlessSet(t *testing.T) {
	for entry, tier := range map[string]string{"": "strong", "tasks:\n  refine: {tier: standard}\n": "standard"} {
		f, err := LoadMoved(writeFile(t, validFile+entry), flow.Builtin())
		if err != nil {
			t.Fatal(err)
		}
		p, err := imported(t, f).TaskPolicy("GravionLabs/other", flow.KindRefine)
		if err != nil {
			t.Fatal(err)
		}
		if p.Tier != tier || p.Prompt(flow.KindRefine) == "" {
			t.Errorf("%q: tier %s", entry, p.Tier)
		}
	}
}

func TestTheTierOfAProjectReviewIsStrongUnlessSet(t *testing.T) {
	for entry, tier := range map[string]string{"": "strong", "tasks:\n  project-review: {tier: standard}\n": "standard"} {
		f, err := LoadMoved(writeFile(t, validFile+entry), flow.Builtin())
		if err != nil {
			t.Fatal(err)
		}
		p, err := imported(t, f).TaskPolicy("GravionLabs/other", flow.KindProjectReview)
		if err != nil {
			t.Fatal(err)
		}
		if p.Tier != tier || p.Budget != flow.DefaultProjectReviewBudget || p.Prompt(flow.RoleProjectReviewCheck) == "" {
			t.Errorf("%q: tier %s, budget %d", entry, p.Tier, p.Budget)
		}
	}
}

func TestAnOnboardTaskOfARepositoryThatIsOffAndItsCostLimits(t *testing.T) {
	f, err := LoadMoved(writeFile(t, validFile+"tasks:\n  onboard: {run_cost_usd: 2, week_cost_usd: 6}\n"), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if run, week := costsOf(f, flow.KindOnboard); run != 2 || week != 6 {
		t.Errorf("set %v, %v", run, week)
	}
	f.Repos[0].Off = true
	if _, err := f.TaskPolicy(f.Repos[0].Repo, flow.KindOnboard); err != nil {
		t.Errorf("onboard: %v", err)
	}
	if _, err := f.TaskPolicy(f.Repos[0].Repo, flow.KindAcceptance); !errors.Is(err, flow.ErrRepoNotConfigured) {
		t.Errorf("acceptance: %v", err)
	}
}

func TestTheLimitsAndTheTierOfABreakdown(t *testing.T) {
	load := func(tasks string) *File {
		t.Helper()
		f, err := LoadMoved(writeFile(t, validFile+tasks), flow.Builtin())
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if run, week := costsOf(load(""), flow.KindBreakdown); run != 25 || week != 100 {
		t.Errorf("by default %v, %v", run, week)
	}
	f := load("tasks:\n  breakdown: {run_cost_usd: 3, week_cost_usd: 9}\n")
	if run, week := costsOf(f, flow.KindBreakdown); run != 3 || week != 9 {
		t.Errorf("set %v, %v", run, week)
	}
	p, err := load("").TaskPolicy("GravionLabs/other", flow.KindBreakdown)
	if err != nil {
		t.Fatal(err)
	}
	if p.Tier != "strong" || p.Budget != flow.DefaultProjectReviewBudget ||
		p.Prompt(flow.KindBreakdown) == "" || p.Prompt(flow.RoleBreakdownCheck) == "" {
		t.Errorf("tier %s, budget %d", p.Tier, p.Budget)
	}
}

// costsOf are the cost limits of a kind with those the file sets for the import.
func costsOf(f *File, kind string) (run, week float64) {
	run, week = DefaultTaskCostLimits(kind)
	l := f.TaskLimits()[kind]
	if l.RunCostUSD != nil {
		run = *l.RunCostUSD
	}
	if l.WeekCostUSD != nil {
		week = *l.WeekCostUSD
	}
	return run, week
}

// imported is f with what an import of it puts into the store.
func imported(t *testing.T, f *File) *File {
	t.Helper()
	next, err := f.WithStored(Stored{Repos: f.Repos, Tasks: f.TaskLimits()})
	if err != nil {
		t.Fatal(err)
	}
	return next
}
