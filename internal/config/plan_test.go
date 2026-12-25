package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestThePlanLabelIsOffUnlessARepositorySetsIt(t *testing.T) {
	load := func(entry string) (*File, error) {
		yaml := "repos:\n  - {repo: o/r, base: main, user: owner" + entry + "}\n" +
			"flows:\n  standard: {flow: default}\nroutes:\n  - {policy: standard}\n"
		return LoadMoved(writeFile(t, yaml), flow.Builtin())
	}
	for entry, want := range map[string]string{
		"":                                       "",
		", plan_issues: true":                    "partition:plan agent:plan",
		", plan_issues: true, plan_label: draft": "draft",
	} {
		f, err := load(entry)
		if err != nil {
			t.Fatal(entry, err)
		}
		if got := strings.Join(f.PlanLabels("O/R"), " "); got != want {
			t.Errorf("%q: %q, want %q", entry, got, want)
		}
		if got := f.PlanLabels("other/repo"); len(got) != 0 {
			t.Errorf("an unlisted repository plans with %q", got)
		}
	}
	for entry, want := range map[string]string{
		", plan_label: draft":                    "has no effect without plan_issues",
		", plan_issues: true, plan_label: ' '":   "plan_label: is empty",
		", plan_issues: true, plan_label: Ready": "is also the plan label",
	} {
		if _, err := load(entry); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", entry, err, want)
		}
	}
}
