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

// designLine is the line of the check before the end.
const designLine = "- `design`: new code stands where its responsibility is, no file or function got a second one, " +
	"and the limits and boundaries the repository states are kept."

func TestTheCheckLooksAtTheDesign(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	holds(t, "the prompt of implement", startImplement(t, flow.DefaultV17{}, policy), designLine)
}

func TestAReviewNamesWhatBlocksOnDesign(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	holds(t, "the prompt of review", startReview(t, flow.DefaultV17{}, policy),
		"## Design",
		"in these two cases only",
		"A limit or boundary that the repository states is broken.",
		"adds a second responsibility to a file, type or function. The finding names both responsibilities and the place where the new one belongs.",
		"into the note of the review",
		"does not block",
		"what the change adds or makes worse, not the old code around it",
		"raise no new finding of the kind `design` on code that was there in the first round")
}

// A policy with a review prompt of its own is given none of it.
func TestAReviewPromptOfItsOwnIsNotGivenTheDesign(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	policy.Prompts[flow.RoleReview] = "Review #{pull}."
	if got := startReview(t, flow.DefaultV17{}, policy); strings.Contains(got, "## Design") {
		t.Errorf("the prompt of its own got the design:\n%s", got)
	}
}

func TestTheTextOfAnIssueSaysWhereItsCodeBelongs(t *testing.T) {
	policy := flow.Policy{PromptsAtJob: true}
	for _, role := range []string{flow.KindPlan, flow.KindRefine} {
		holds(t, "the prompt of "+role, policy.Prompt(role), "`Design:`", "where the new code belongs and which boundary holds",
			"more than a few lines")
	}
}
