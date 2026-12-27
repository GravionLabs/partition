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
		"open_items_limit: -1 is not between 0 and 100":               func(r *Repo) { r.OpenItemsLimit = new(-1) },
		"open_items_limit: 101 is not between 0 and 100":              func(r *Repo) { r.OpenItemsLimit = new(101) },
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

func TestTheLimitsOfOpenItems(t *testing.T) {
	repo := func(name string, limit *int) Repo {
		return Repo{Repo: name, Base: "main", User: "alice", OpenItemsLimit: limit}
	}
	f, err := new(File).WithStored(Stored{Repos: []Repo{repo("O/Zero", new(0)), repo("o/five", new(5)), repo("o/none", nil)}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := f.OpenItemsLimits(), map[string]int{"o/zero": 0, "o/five": 5}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestTheBranchOfAMergedPullRequestIsDeletedUnlessSwitchedOff(t *testing.T) {
	repo := func(name string, on *bool) Repo {
		return Repo{Repo: name, Base: "main", User: "alice", DeleteBranches: on}
	}
	f, err := new(File).WithStored(Stored{Repos: []Repo{repo("o/default", nil), repo("o/on", new(true)), repo("o/off", new(false))}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"O/Default": true, "o/on": true, "o/off": false, "o/unlisted": false} {
		if got := f.DeleteBranches(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestWhomAnItemBelongsTo(t *testing.T) {
	repo := func(name, rule string) Repo {
		return Repo{Repo: name, Base: "main", User: "alice", ItemUser: rule}
	}
	f, err := new(File).WithStored(Stored{Repos: []Repo{
		repo("o/default", ""), repo("o/releaser", ItemUserReleaser), repo("o/fixed", ItemUserRepository),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"O/Default": true, "o/releaser": true, "o/fixed": false, "o/unlisted": true} {
		if got := f.ItemsOfReleaser(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	_, err = new(File).WithStored(Stored{Repos: []Repo{repo("o/r", "nobody")}})
	if err == nil || !strings.Contains(err.Error(), `item_user: "nobody" is not releaser or repository`) {
		t.Errorf("err = %v", err)
	}
}
