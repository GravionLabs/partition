package config

import (
	"strings"
	"testing"
)

func TestTheSettingOfTheIssuesOfABreakdown(t *testing.T) {
	load := func(change func(*Repo)) (*File, error) {
		r := Repo{Repo: "o/r", Base: "main", User: "alice", BreakdownIssues: true}
		change(&r)
		return new(File).WithStored(Stored{Repos: []Repo{r}})
	}
	f, err := load(func(*Repo) {})
	if err != nil || !f.BreakdownIssues("O/R") || f.BreakdownIssues("o/other") {
		t.Fatalf("on: %v", err)
	}
	if f, err = load(func(r *Repo) { r.BreakdownIssues = false }); err != nil || f.BreakdownIssues("o/r") {
		t.Errorf("off: %v", err)
	}
	for want, change := range map[string]func(*Repo){
		"the accept label is \"pbi\"": func(r *Repo) { r.AcceptLabel = new("PBI") },
		"the plan label is \"pbi\"":   func(r *Repo) { r.PlanIssues, r.PlanLabel = true, new("pbi") },
		"the refine label is \"pbi\"": func(r *Repo) { r.RefineIssues, r.RefineLabel = true, new("pbi") },
	} {
		if _, err := load(change); err == nil || !strings.Contains(err.Error(), "breakdown_issues: "+want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
}

func TestTheBreakdownLabel(t *testing.T) {
	load := func(change func(*Repo)) (*File, error) {
		r := Repo{Repo: "o/r", Base: "main", User: "alice", BreakdownIssues: true}
		change(&r)
		return new(File).WithStored(Stored{Repos: []Repo{r}})
	}
	for want, change := range map[string]func(*Repo){
		DefaultBreakdownLabel: func(*Repo) {},
		"team:break":          func(r *Repo) { r.BreakdownLabel = new("team:break") },
		"":                    func(r *Repo) { r.BreakdownIssues = false },
	} {
		f, err := load(change)
		if err != nil || f.BreakdownLabel("O/R") != want {
			t.Errorf("%v, want the label %q", err, want)
		}
	}
	for want, change := range map[string]func(*Repo){
		"breakdown_label: is empty":  func(r *Repo) { r.BreakdownLabel = new(" ") },
		"has no effect without":      func(r *Repo) { r.BreakdownIssues, r.BreakdownLabel = false, new("x") },
		"is the accept label":        func(r *Repo) { r.BreakdownLabel = new("ready") },
		"is a skip label":            func(r *Repo) { r.SkipLabels, r.BreakdownLabel = []string{"x"}, new("X") },
		"is the plan label":          func(r *Repo) { r.PlanIssues, r.BreakdownLabel = true, new(DefaultPlanLabel) },
		"is the label of a proposal": func(r *Repo) { r.BreakdownLabel = new(ProposalLabel) },
		"of a collecting issue":      func(r *Repo) { r.BreakdownLabel = new(RefinementLabel) },
		"a label of the proposals":   func(r *Repo) { r.BreakdownLabel = new("pbi") },
		"is the breakdown label":     func(r *Repo) { r.RefineIssues, r.RefineLabel = true, new(DefaultBreakdownLabel) },
		"would break the issue down": func(r *Repo) { r.CodeScanning = &CodeScanning{Label: new(DefaultBreakdownLabel)} },
	} {
		if _, err := load(change); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
}
