package flow_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// The merge commit stays on the branch: the session is told to merge, never to
// rebase or squash, and to open its pull request into the release branch.
func TestThePromptOfASyncMergesAndNeverRewrites(t *testing.T) {
	p := flow.DefaultTaskPolicy("owner", "main", flow.KindSync)
	if p.Tier != p.StrongTier {
		t.Errorf("tier %s", p.Tier)
	}
	for _, want := range []string{"git merge --no-ff", "rebase, squash, amend or force push", "--base {base} --head {ref}",
		"You merge no pull request", "{input}"} {
		if !strings.Contains(p.Prompts[flow.KindSync], want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
}
