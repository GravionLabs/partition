package flow

import (
	"strings"
	"testing"
)

// The prompts that write the text of an issue ask for the tests in Touches:.
func TestThePromptsAskForTheTestsInTouches(t *testing.T) {
	t.Parallel()
	const want = "a `Touches:` line with the files it will change and also the folders of the tests, " +
		"the test data and the lists that change with the code, such as `scripts/changed-paths.json`"
	for _, role := range []string{"plan", "refine", "refine-answers"} {
		data, err := prompts.ReadFile("prompts/" + role + ".md")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s.md does not say %q", role, want)
		}
	}
}
