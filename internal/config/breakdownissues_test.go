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
