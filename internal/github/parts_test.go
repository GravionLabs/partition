package github

import (
	"slices"
	"strings"
	"testing"
)

const wholeText = "## Acceptance criteria\n\n1. It works.\n\nTouches: internal/\n\n## Risk\n\nLevel: medium. More output.\n\nSize: S\n"

func TestMissingParts(t *testing.T) {
	t.Parallel()
	all := []string{MissingCriteria, MissingTouches, MissingLevel, MissingSize}
	without := func(part, instead string) string { return strings.Replace(wholeText, part, instead, 1) }
	for _, c := range []struct {
		name, body string
		want       []string
	}{
		{"whole", wholeText, nil},
		{"CRLF", strings.ReplaceAll(wholeText, "\n", "\r\n"), nil},
		{"list items and backticks", "### Acceptance Criteria:\n- [ ] a\n- Touches: `a.go`\n- Level: `high`\n* Size: `L` (two days)\n", nil},
		{"empty", "", all},
		{"no heading", without("## Acceptance criteria", "## Done when"), all[:1]},
		{"no list", without("1. It works.", "It works."), all[:1]},
		{"empty entry", without("1. It works.", "- "), all[:1]},
		{"list below the next heading", without("1. It works.", "## Other\n\n1. It works."), all[:1]},
		{"a heading in a fence ends the list of the candidate test", without("1. It works.", "```sh\n# build\n```\n1. It works."), all[:1]},
		{"no Touches", without("Touches: internal/\n", ""), all[1:2]},
		{"Touches names no path", without("Touches: internal/", "Touches: the whole of it"), all[1:2]},
		{"no level", without("Level: medium.", "Medium."), all[2:3]},
		{"unknown level", without("Level: medium.", "Level: critical"), all[2:3]},
		{"template level", without("Level: medium.", "Level: low/medium/high"), all[2:3]},
		{"level within a line", without("Level: medium.", "Risk Level: medium"), all[2:3]},
		{"no size", without("Size: S\n", ""), all[3:]},
		{"unknown size", without("Size: S", "Size: XL"), all[3:]},
		{"two sizes", without("Size: S", "Size: S/M"), all[3:]},
		{"all in a fence", "```markdown\n" + wholeText + "```\n", all},
		{"all in a comment", "<!--\n" + wholeText + "-->\n", all},
		{"list in a comment", without("1. It works.", "<!--\n1. It works.\n-->"), all[:1]},
		{"lines in a fence", without("Touches: internal/\n\n## Risk\n\nLevel: medium. More output.\n\nSize: S\n",
			"```\nTouches: internal/\nLevel: low\nSize: S\n```\n"), all[1:]},
	} {
		if got := MissingParts(c.body); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
