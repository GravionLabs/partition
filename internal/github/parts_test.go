package github

import (
	"slices"
	"strings"
	"testing"
)

const wholeText = "## Acceptance criteria\n\n1. It works.\n\nTouches: internal/\nTests: the runs themselves\n\n## Risk\n\nLevel: medium. More output.\n"

func TestMissingParts(t *testing.T) {
	t.Parallel()
	all := []string{MissingCriteria, MissingTouches, MissingTests, MissingLevel}
	without := func(part, instead string) string { return strings.Replace(wholeText, part, instead, 1) }
	for _, c := range []struct {
		name, body string
		want       []string
	}{
		{"whole", wholeText, nil},
		{"CRLF", strings.ReplaceAll(wholeText, "\n", "\r\n"), nil},
		{"list items and backticks", "### Acceptance Criteria:\n- [ ] a\n- Touches: `a.go`\n* Tests: `a_test.go`\n- Level: `high`\n", nil},
		{"empty", "", all},
		{"no heading", without("## Acceptance criteria", "## Done when"), all[:1]},
		{"no list", without("1. It works.", "It works."), all[:1]},
		{"empty entry", without("1. It works.", "- "), all[:1]},
		{"list below the next heading", without("1. It works.", "## Other\n\n1. It works."), all[:1]},
		{"a heading in a fence ends the list of the candidate test", without("1. It works.", "```sh\n# build\n```\n1. It works."), all[:1]},
		{"no Touches", without("Touches: internal/\n", ""), all[1:2]},
		{"Touches names no path", without("Touches: internal/", "Touches: the whole of it"), all[1:2]},
		{"no Tests", without("Tests: the runs themselves\n", ""), all[2:3]},
		{"empty Tests", without("Tests: the runs themselves", "Tests: "), all[2:3]},
		{"no level", without("Level: medium.", "Medium."), all[3:]},
		{"unknown level", without("Level: medium.", "Level: critical"), all[3:]},
		{"template level", without("Level: medium.", "Level: low/medium/high"), all[3:]},
		{"level within a line", without("Level: medium.", "Risk Level: medium"), all[3:]},
		{"all in a fence", "```markdown\n" + wholeText + "```\n", all},
		{"all in a comment", "<!--\n" + wholeText + "-->\n", all},
		{"list in a comment", without("1. It works.", "<!--\n1. It works.\n-->"), all[:1]},
		{"lines in a fence", without("Touches: internal/\nTests: the runs themselves\n\n## Risk\n\nLevel: medium. More output.\n",
			"```\nTouches: internal/\nTests: a_test.go\nLevel: low\n```\n"), all[1:]},
	} {
		if got := MissingParts(c.body); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestUncoveredTests(t *testing.T) {
	t.Parallel()
	const touches = "Touches: internal/github/, `cmd/partition`, ./docs/issues.md\n"
	for _, c := range []struct {
		name, body string
		want       []string
	}{
		{"empty", "", nil},
		{"covered", touches + "Tests: `internal/github`, `./cmd/partition/issue_test.go`, `docs/issues.md`, `internal/github/...`\n", nil},
		{"uncovered, each once", touches + "Tests: `internal/flow`, `deploy/`, `./internal/flow/...`\n", []string{"internal/flow", "deploy"}},
		{"list item, CRLF, two lines", "- Tests: `a/b`\r\n* Tests: `c/d_test.go`\r\n", []string{"a/b", "c/d_test.go"}},
		{"a name that only starts alike", touches + "Tests: `internal/githubx`\n", []string{"internal/githubx"}},
		{"a folder above what is touched", touches + "Tests: `internal/`\n", []string{"internal"}},
		{"the whole repository covers nothing", "Touches: .\nTests: `internal/flow`\n", []string{"internal/flow"}},
		{"the lines of issue 750", "Tests: `deploy`, `internal/browsertest`\nTouches: scripts/screenshots.sh, deploy/screenshots_test.go, deploy/screenshots_script_test.go, internal/browsertest/\n", []string{"deploy"}},
		{"top folders without a slash", touches + "Tests: `scripts`, `docs`, `internal`\n", []string{"scripts", "docs", "internal"}},
		{"a folder of Touches:", "Touches: pkg/a.go\nTests: `pkg`, `other`\n", []string{"pkg"}},
		{"a covered folder without a slash", "Touches: deploy\nTests: `deploy`\n", nil},
		{"no path", "Tests: the runs themselves\n", nil},
		{"no backticks", "Tests: internal/flow\n", nil},
		{"spans that are no path", "Tests: `go test ./internal/flow`, `TestX/empty`, `verify`, `/v1/intake`, `./...`, `https://x.test/a`, `<owner/repo>`\n", nil},
		{"in a fence and a comment", "```\nTests: `a/b`\n```\n<!--\nTests: `c/d`\n-->\n", nil},
		{"within a line", "The Tests: of `a/b`\n", nil},
	} {
		if got := UncoveredTests(c.body); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
