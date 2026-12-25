package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestTheSettingsOfTheProposalsOfProjectReviews(t *testing.T) {
	for _, c := range []struct {
		change func(*Repo)
		want   ReviewProposals
	}{
		{func(*Repo) {}, ReviewProposals{Limit: 10}},
		{func(r *Repo) { r.ReviewProposalsLimit = new(1) }, ReviewProposals{Limit: 1}},
		{func(r *Repo) { r.ReviewProposalsLimit = new(50) }, ReviewProposals{Limit: 50}},
		{func(r *Repo) { r.RefineIssues, r.RefineProposals = true, true },
			ReviewProposals{Limit: 10, Labels: []string{"partition:refine", "pbi"}}},
		{func(r *Repo) { r.RefineIssues, r.RefineProposals, r.RefineLabel = true, true, new("sharpen") },
			ReviewProposals{Limit: 10, Labels: []string{"sharpen", "pbi"}}},
	} {
		r := Repo{Repo: "o/r", Base: "main", User: "alice"}
		c.change(&r)
		f, err := new(File).WithStored(Stored{Repos: []Repo{r}})
		if err != nil {
			t.Fatal(err)
		}
		if got := f.ReviewProposals("O/R"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v, want %+v", got, c.want)
		}
	}
	if got := new(File).ReviewProposals("o/other"); got.Limit != 10 || got.Labels != nil {
		t.Errorf("not listed: %+v", got)
	}
}

func TestRefusedSettingsOfTheProposalsOfProjectReviews(t *testing.T) {
	for want, change := range map[string]func(*Repo){
		"review_proposals_limit: 0 is not between 1 and 50":           func(r *Repo) { r.ReviewProposalsLimit = new(0) },
		"review_proposals_limit: 51 is not between 1 and 50":          func(r *Repo) { r.ReviewProposalsLimit = new(51) },
		"refine_proposals: has no effect without refine_issues: true": func(r *Repo) { r.RefineProposals = true },
		"refine_proposals: the accept label is \"pbi\"": func(r *Repo) {
			r.RefineIssues, r.RefineProposals, r.AcceptLabel = true, true, new("PBI")
		},
		"refine_proposals: the plan label is \"pbi\"": func(r *Repo) {
			r.RefineIssues, r.RefineProposals, r.PlanIssues, r.PlanLabel = true, true, true, new("pbi")
		},
	} {
		r := Repo{Repo: "o/r", Base: "main", User: "alice"}
		change(&r)
		if _, err := new(File).WithStored(Stored{Repos: []Repo{r}}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
}
