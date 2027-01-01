package config

import (
	"strings"
	"testing"
)

func acceptedRepo(change func(*Repo)) (*File, error) {
	r := Repo{Repo: "o/r", Base: "main", User: "alice"}
	change(&r)
	return new(File).WithStored(Stored{Repos: []Repo{r}})
}

func TestTheAcceptedLabelIsOnAndHasADefault(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Repo)
		want   string
	}{
		"never set":              {func(*Repo) {}, "partition:accepted"},
		"switched on":            {func(r *Repo) { r.AcceptByLabel = new(true) }, "partition:accepted"},
		"named":                  {func(r *Repo) { r.AcceptedLabel = new("team:go") }, "team:go"},
		"off, keeps its name":    {func(r *Repo) { r.AcceptByLabel, r.AcceptedLabel = new(false), new("team:go") }, ""},
		"repository off":         {func(r *Repo) { r.Off = true }, ""},
		"is the accept label":    {func(r *Repo) { r.AcceptLabel = new("Partition:Accepted") }, ""},
		"is a skip label":        {func(r *Repo) { r.SkipLabels = []string{"partition:accepted"} }, ""},
		"is the plan label":      {func(r *Repo) { r.PlanIssues, r.PlanLabel = true, new("partition:accepted") }, ""},
		"is the breakdown label": {func(r *Repo) { r.BreakdownIssues, r.BreakdownLabel = true, new("partition:accepted") }, ""},
		"is the refine label":    {func(r *Repo) { r.RefineIssues, r.RefineLabel = true, new("partition:accepted") }, ""},
	} {
		f, err := acceptedRepo(c.change)
		if err != nil {
			t.Errorf("%s: a stored repository does not load: %v", name, err)
			continue
		}
		if got := f.AcceptedLabel("O/R"); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestAnAcceptedLabelThatMeansSomethingElseIsRefused(t *testing.T) {
	for label, want := range map[string]string{
		" ":                    "is empty",
		"Ready":                "is the accept label",
		"Interactive":          "is a skip label",
		"partition:plan":       "is the plan label",
		"agent:plan":           "is the plan label",
		"partition:breakdown":  "is the breakdown label",
		"Partition:Refine":     "is the refine label",
		"partition:proposal":   "is the label of a proposal",
		"partition:refinement": "is the label of a collecting issue",
		"PBI":                  "is the label of a level",
		"bug":                  "is the label of a level",
		"feature":              "is the label of a level",
	} {
		_, err := acceptedRepo(func(r *Repo) { r.AcceptedLabel = &label })
		if err == nil || !strings.Contains(err.Error(), "repository o/r.accepted_label: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", label, err, want)
		}
	}
}
