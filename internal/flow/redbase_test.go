package flow_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestThePromptOfARedBaseSaysWhatToFindAndWhatNotToDo(t *testing.T) {
	p := flow.DefaultTaskPolicy("u", "main", flow.KindRedBase)
	for _, want := range []string{
		"on the last green commit and on each candidate", "If there is one, add a comment",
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
