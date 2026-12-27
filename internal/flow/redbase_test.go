package flow_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// The line both prompts have, so that one fault gets one issue.
const lookFirst = "Before you write, look for an open issue on the same fault with `gh issue list --repo {repo} --state open --search`, " +
	"by the name of the check, of the test and the error. If there is one, add a comment with what you found there and open no issue."

func TestTheRedBaseAndRepairPromptsLookForAnOpenIssueFirst(t *testing.T) {
	for role, prompt := range map[string]string{
		flow.KindRedBase: flow.DefaultTaskPolicy("u", "main", flow.KindRedBase).Prompt(flow.KindRedBase),
		"repair":         flow.DefaultPolicy("u", "main").Prompt("repair"),
	} {
		if !strings.Contains(prompt, lookFirst) {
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
