package config

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestSetReposSwitchesOffWhatIsLeftOut(t *testing.T) {
	plan := "plan"
	first := Repo{Repo: "o/a", Base: "main", User: "u", PlanIssues: true, PlanLabel: &plan,
		SkipLabels: []string{"later"}, CloseIssues: true, Release: &ReleaseSpec{}}
	second := Repo{Repo: "o/b", Base: "main", User: "v"}
	live := NewLive(&File{path: "partition.yaml", Repos: []Repo{first}})
	before := live.Current()

	if err := live.SetRepos([]Repo{second}); err != nil {
		t.Fatal(err)
	}
	after := live.Current()
	if got := before.Repositories(); !slices.Equal(got, []string{"o/a"}) || !before.Accepting("o/a") {
		t.Errorf("the state given before changed: %v", got)
	}
	if got := after.Repositories(); !slices.Equal(got, []string{"o/b", "o/a"}) {
		t.Errorf("repositories = %v", got)
	}
	if got := after.Accepted(); !slices.Equal(got, []string{"o/b"}) || after.Accepting("O/A") {
		t.Errorf("accepted = %v", got)
	}
	// What items in work need stays; what starts something new does not.
	if after.Users()["o/a"] != "u" || after.Base("o/a") != "main" || !after.CloseIssues("o/a") ||
		len(after.PlanLabels("o/a")) != 0 || len(after.ReleaseRepositories()) != 0 {
		t.Errorf("o/a switched off: %+v", after.Repos)
	}
	if _, err := after.TaskPolicy("o/a", flow.KindObserve); err == nil {
		t.Error("a task starts for a repository that is switched off")
	}

	first.SkipLabels[0] = "changed"
	if err := live.SetRepos([]Repo{first, second}); err != nil {
		t.Fatal(err)
	}
	plan = "other"
	back := live.Current()
	if !back.Accepting("o/a") || !slices.Equal(back.PlanLabels("o/a"), []string{"plan"}) || len(back.Repos) != 2 {
		t.Errorf("o/a switched on again: %+v", back.Repos)
	}
}

func TestSetReposRefusesWhatTheFileMayNotHold(t *testing.T) {
	live := NewLive(&File{Repos: []Repo{{Repo: "o/a", Base: "main", User: "u"}}})
	before := live.Current()
	for _, repos := range [][]Repo{
		{{Repo: "o/a", User: "u"}},
		{{Repo: "o/a", Base: "main", User: "u"}, {Repo: "O/A", Base: "main", User: "u"}},
	} {
		if err := live.SetRepos(repos); err == nil {
			t.Errorf("%+v is accepted", repos)
		}
	}
	if live.Current() != before {
		t.Error("a refused list changed the repositories")
	}
}
