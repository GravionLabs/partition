package dispatcher

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The example of docs/issues.md has the criteria that the page counts.
func TestTheExampleOfTheIssuePageHasItsCriteria(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../../docs/issues.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, _ := strings.Cut(string(page), "\n## An example\n")
	_, body, found := strings.Cut(example, "```markdown\n")
	body, rest, closed := strings.Cut(body, "```\n")
	if !found || !closed {
		t.Fatal("docs/issues.md has no example")
	}
	got := acceptanceCriteria(body)
	if !strings.Contains(rest, "| Criteria for a release candidate | "+strconv.Itoa(len(got))+" |") {
		t.Errorf("the page does not count the %d criteria %q", len(got), got)
	}
	want := []string{"The export holds every row.", "The export of an empty table holds the header only."}
	// The lines below the list are no part of the last criterion.
	if !slices.Equal(got, want) {
		t.Errorf("criteria %q, want %q", got, want)
	}
}
