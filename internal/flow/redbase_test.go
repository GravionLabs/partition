package flow_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// Both sessions look for an open issue, so that one fault gets one issue: that
// of a red base writes it, a repair session only names it.
func TestTheRedBaseAndRepairPromptsLookForAnOpenIssueFirst(t *testing.T) {
	const search = "`gh issue list --repo {repo} --state open --search`, by the name of the check, of the test and the error."
	for role, c := range map[string]struct{ prompt, then string }{
		flow.KindRedBase: {
			flow.DefaultTaskPolicy("u", "main", flow.KindRedBase).Prompt(flow.KindRedBase),
			"If there is one, add a comment with what you found there and open no issue.",
		},
		flow.RoleRepair: {
			flow.DefaultPolicy("u", "main").Prompt(flow.RoleRepair),
			"You write no issue and no comment on an issue",
		},
	} {
		if !strings.Contains(c.prompt, search) || !strings.Contains(c.prompt, c.then) {
			t.Errorf("the prompt of %s lacks the rule", role)
		}
	}
}

func TestThePromptOfARedBaseSaysWhatToFindAndWhatNotToDo(t *testing.T) {
	p := flow.DefaultTaskPolicy("u", "main", flow.KindRedBase)
	for _, want := range []string{
		"Read the failed runs", "Compare them with the merges", "Run the failing test in your worktree on the candidates",
		"one merge", "a combination of merges", "a flaky check", "a broken runner",
		"`Caused by: #<item>`", "the label `bug` and no other label",
		"no `gh run rerun`", "commit, push, rebase or revert anything",
	} {
		if !strings.Contains(p.Prompt(flow.KindRedBase), want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	if p.Tier != p.StrongTier || flow.DefaultTaskPolicy("u", "main", flow.KindAcceptance).Tier == p.Tier {
		t.Errorf("tier %s", p.Tier)
	}
}
