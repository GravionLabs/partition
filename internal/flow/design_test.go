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
	holds(t, "the prompt of review", startReview(t, flow.DefaultV17{}, policy),
		"\n- `design`: one of two cases only: a limit or boundary the repository states is broken, "+
			"or a file, type or function got a second responsibility.\n",
		"What does not block is no finding: it goes into the list `notes` of your result, one entry per note, never into the summary.",
		"The `summary` says in at most three sentences what came out.")
}

func TestTheTextOfAnIssueSaysWhereItsCodeBelongs(t *testing.T) {
	policy := flow.Policy{PromptsAtJob: true}
	for _, role := range []string{flow.KindPlan, flow.KindRefine} {
		holds(t, "the prompt of "+role, policy.Prompt(role), "`Design:`", "where the new code belongs and which boundary holds",
			"more than a few lines")
	}
}
