package flow_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// holds says which of the texts a prompt lacks.
func holds(t *testing.T, what, prompt string, texts ...string) {
	t.Helper()
	for _, want := range texts {
		if !strings.Contains(prompt, want) {
			t.Errorf("%s lacks %q:\n%s", what, want, prompt)
		}
	}
}

// The two cases are those of the skill code-review; the prompt names no other.
func TestAReviewNamesWhatBlocksOnDesign(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	holds(t, "the prompt of review", startReview(t, flow.Default{}, policy),
		"\n- `design`: only a boundary the repository states that is broken, or a second responsibility for a file, type or function.\n",
		"What does not block goes into the list `notes`")
}

func TestTheTextOfAnIssueSaysWhereItsCodeBelongs(t *testing.T) {
	policy := flow.Policy{PromptsAtJob: true}
	for _, role := range []string{flow.KindPlan, flow.KindRefine} {
		holds(t, "the prompt of "+role, policy.Prompt(role), "`Design:`", "where the code belongs and which boundary holds")
	}
}
