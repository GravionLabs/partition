package flow

import (
	"strings"
	"testing"
)

// The prompts let AGENTS.md grow only by what every task needs.
func TestThePromptsDoNotLetAgentsMdGrow(t *testing.T) {
	t.Parallel()
	const (
		correct = "correct only the statement your change made wrong, nothing else, and name the correction in the "
		noRule  = "Add no rule or description to it unless the issue asks for it."
		suggest = "under \"Suggested AGENTS.md additions\""
	)
	for role, wants := range map[string][]string{
		"onboard": {
			"what the repository is, how to build and test it",
			"a line that holds the word \"gate\" and the command in backticks",
			"the rules that are not obvious from the code",
			"Write no layout: a list of folders does not belong in `AGENTS.md`",
		},
		"learn": {
			"1. `gate`:", "2. `lesson`:", "3. `issue-text`:", "4. `agents`:",
			"only for a rule every task needs, that is not obvious from the code and that no check can hold",
		},
		"implement": {correct, noRule, "into the description of the pull request " + suggest},
		"fix":       {correct, noRule, "into the description of the pull request #{pull} " + suggest},
		"refine": {
			"A criterion that asks for a line in `AGENTS.md` is moved to the document of the subject, " +
				"unless the line is a rule every task needs",
		},
	} {
		data, err := prompts.ReadFile("prompts/" + role + ".md")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s.md does not say %q", role, want)
			}
		}
	}
}
