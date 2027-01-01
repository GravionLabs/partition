package config

import (
	"strings"
	"testing"
)

func refineRepo(change func(*Repo)) Stored {
	r := Repo{Repo: "o/r", Base: "main", User: "alice", RefineIssues: true}
	change(&r)
	return Stored{Repos: []Repo{r}}
}

func TestRefinementIsOffAndHasDefaults(t *testing.T) {
	for _, c := range []struct {
		change func(*Repo)
		want   Refinement
		on     bool
	}{
		{func(r *Repo) { r.RefineIssues = false }, Refinement{}, false},
		{func(*Repo) {}, Refinement{Label: "partition:refine", Limit: 10}, true},
		{func(r *Repo) { r.RefineLabel, r.RefineLimit = new("sharpen"), new(50) }, Refinement{Label: "sharpen", Limit: 50}, true},
		{func(r *Repo) { r.RefineLimit = new(1) }, Refinement{Label: "partition:refine", Limit: 1}, true},
		{func(r *Repo) { r.Off = true }, Refinement{}, false},
	} {
		f, err := new(File).WithStored(refineRepo(c.change))
		if err != nil {
			t.Fatal(err)
		}
		if got, on := f.Refinement("O/R"); got != c.want || on != c.on {
			t.Errorf("%+v %t, want %+v %t", got, on, c.want, c.on)
		}
	}
}

func TestRefineSettingsAreRefused(t *testing.T) {
	label := func(name string) func(*Repo) { return func(r *Repo) { r.RefineLabel = new(name) } }
	for want, change := range map[string]func(*Repo){
		`refine_label: "Ready" is the accept label`: label("Ready"),
		`"agent:auto" is the accept label`: func(r *Repo) {
			r.AcceptLabel, r.RefineLabel = new("partition:auto"), new("agent:auto")
		},
		`"interactive" is a skip label`:                   label("interactive"),
		`"needs-decision" is a skip label`:                label("needs-decision"),
		`"partition:plan" is the plan label`:              label("partition:plan"),
		`"agent:plan" is the plan label`:                  label("agent:plan"),
		`"mine" is the plan label`:                        func(r *Repo) { r.PlanIssues, r.PlanLabel, r.RefineLabel = true, new("mine"), new("mine") },
		`"partition:proposal" is the label of a proposal`: label("partition:proposal"),
		`"agent:proposal" is the label of a proposal`:     label("agent:proposal"),
		`"partition:refine" is the accept label`:          func(r *Repo) { r.AcceptLabel = new("partition:refine") },
		"refine_label: is empty":                          label(" "),
		"refine_limit: 0 is not between 1 and 50":         func(r *Repo) { r.RefineLimit = new(0) },
		"refine_limit: 51 is not between 1 and 50":        func(r *Repo) { r.RefineLimit = new(51) },
		"refine_label: has no effect without refine_issues: true": func(r *Repo) {
			r.RefineIssues, r.RefineLabel = false, new("x")
		},
		"refine_limit: has no effect without refine_issues: true": func(r *Repo) {
			r.RefineIssues, r.RefineLimit = false, new(3)
		},
	} {
		if _, err := new(File).WithStored(refineRepo(change)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

// The skip label needs-refinement is the one that may be the refine label, also
// when a person names it among their own skip labels.
func TestNeedsRefinementMayBeTheRefineLabel(t *testing.T) {
	for name, skip := range map[string][]string{"default": nil, "own": {"Needs-Refinement"}} {
		f, err := new(File).WithStored(refineRepo(func(r *Repo) {
			r.RefineLabel, r.SkipLabels = new("needs-refinement"), skip
		}))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got, on := f.Refinement("o/r"); !on || got.Label != "needs-refinement" {
			t.Errorf("%s: %+v %t", name, got, on)
		}
	}
}

func TestTheLabelOfACollectingIssueIsNoOtherLabel(t *testing.T) {
	label := "Partition:Refinement"
	for name, repo := range map[string]Repo{
		"accept label": {Repo: "o/r", Base: "main", User: "u", AcceptLabel: &label},
		"refine label": {Repo: "o/r", Base: "main", User: "u", RefineIssues: true, RefineLabel: &label},
	} {
		if _, err := new(File).WithStored(Stored{Repos: []Repo{repo}}); err == nil ||
			!strings.Contains(err.Error(), "collecting issue") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheLabelsAReleaseTakesOffAreChecked(t *testing.T) {
	stored := func(r Repo) (*File, error) {
		r.Repo, r.Base, r.User = "o/r", "main", "u"
		return new(File).WithStored(Stored{Repos: []Repo{r}})
	}
	f, err := stored(Repo{RefineIssues: true, RefineClears: []string{"needs-refinement", "needs-decision"}})
	if err != nil {
		t.Fatal(err)
	}
	if label, clears := f.RefineLabels("O/R"); label != DefaultRefineLabel || len(clears) != 2 {
		t.Errorf("%q %q", label, clears)
	}
	if label, clears := f.RefineLabels("o/other"); label != DefaultRefineLabel || clears != nil {
		t.Errorf("%q %q", label, clears)
	}
	for name, c := range map[string]struct {
		repo Repo
		want string
	}{
		"empty":          {Repo{RefineIssues: true, RefineClears: []string{" "}}, "empty label"},
		"accept":         {Repo{RefineIssues: true, RefineClears: []string{"Ready"}}, "accept label"},
		"collecting":     {Repo{RefineIssues: true, RefineClears: []string{RefinementLabel}}, "collecting issue"},
		"without refine": {Repo{RefineClears: []string{"x"}}, "without refine_issues"},
	} {
		if _, err := stored(c.repo); err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "refine_clears") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestClearRefinementsAreWrittenUnlessTheRepositorySaysNo(t *testing.T) {
	on, off := true, false
	for name, c := range map[string]struct {
		repo         Repo
		write, split bool
	}{
		"never set":     {Repo{}, true, true},
		"both on":       {Repo{RefineWrite: &on, RefineSplit: &on}, true, true},
		"splitting off": {Repo{RefineSplit: &off}, true, false},
		"writing off":   {Repo{RefineWrite: &off, RefineSplit: &on}, false, false},
	} {
		f, err := new(File).WithStored(refineRepo(func(r *Repo) { r.RefineWrite, r.RefineSplit = c.repo.RefineWrite, c.repo.RefineSplit }))
		if err != nil {
			t.Fatal(err)
		}
		if write, split := f.RefineWrites("O/R"); write != c.write || split != c.split {
			t.Errorf("%s: write %v, split %v", name, write, split)
		}
	}
	if write, split := new(File).RefineWrites("o/unknown"); write || split {
		t.Error("an unknown repository is written")
	}
}
