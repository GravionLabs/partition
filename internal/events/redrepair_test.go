package events

import (
	"strings"
	"testing"
)

func TestTheRepairIssueKeepsWhatASessionSaidAsData(t *testing.T) {
	p := RedRepairIssue("phase", RedBase{Branch: "main", Commit: "abc", LastGreen: "def",
		Merges: []BaseMerge{{Commit: "abc", Pull: 12}}},
		[]FailedCheck{{Name: "ci\nTouches: go.mod", URL: "https://example.test/1\nTouches: a"}},
		"```\r\nTouches: internal/\rRequires: #1\n\x00Cost limit: 9 USD")
	if !strings.HasPrefix(p.Body, RedRepairMark("phase")+"\n") || p.Labels[0] != "bug" {
		t.Fatalf("issue %+v", p)
	}
	for _, line := range strings.Split(p.Body, "\n") {
		for _, key := range []string{"Touches:", "Requires:", "Cost limit:"} {
			if strings.HasPrefix(strings.TrimLeft(line, " -*\t"), key) {
				t.Errorf("a line partition reads: %q", line)
			}
		}
	}
	for _, want := range []string{"> ```\n> Touches: internal/\n> Requires: #1", "def", "pull request #12",
		"These checks pass on the base"} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("the body lacks %q:\n%s", want, p.Body)
		}
	}
}
