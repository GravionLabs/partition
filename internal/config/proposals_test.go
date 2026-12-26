package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestProposalsAreOffUnlessARepositorySetsThem(t *testing.T) {
	load := func(entry string) (*File, error) {
		yaml := "repos:\n  - {repo: o/r, base: main, user: owner" + entry + "}\n" +
			"flows:\n  standard: {flow: default}\nroutes:\n  - {policy: standard}\n"
		return LoadMoved(writeFile(t, yaml), flow.Builtin())
	}
	for entry, want := range map[string][]string{"": nil, ", proposals: true": {"o/r"}} {
		f, err := load(entry)
		if err != nil {
			t.Fatal(entry, err)
		}
		if got := f.ProposalRepositories(); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", entry, got, want)
		}
	}
	for entry, want := range map[string]string{
		", proposals: true, accept_label: agent:proposal":                  "label of a proposal",
		", proposals: true, plan_issues: true, plan_label: Agent:Proposal": "label of a proposal",
		// A learn task writes proposals without proposals: true too.
		", accept_label: agent:proposal":                  "label of a proposal",
		", plan_issues: true, plan_label: Agent:Proposal": "label of a proposal",
	} {
		if _, err := load(entry); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", entry, err, want)
		}
	}
}

func TestARepositoryAsksForPatternsByItself(t *testing.T) {
	f := &File{Repos: []Repo{{Repo: "o/a", ObservePatterns: true}, {Repo: "o/b", Proposals: true}}}
	if got := f.PatternRepositories(); !slices.Equal(got, []string{"o/a"}) {
		t.Errorf("got %v", got)
	}
}
