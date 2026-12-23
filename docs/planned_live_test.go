package docs_test

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// plannedSections are the texts that name issues as planned, each from its
// heading to the next one of the same or a higher level.
var plannedSections = []struct{ path, heading string }{
	{"running.md", "## Not built yet"},
	{"../README.md", "## How partition develops itself"},
	{"../site/src/content/docs/overview.mdx", "## How partition develops itself"},
}

// issueNumber finds the link of an issue and its short form, as in "#12".
var issueNumber = regexp.MustCompile(`/issues/(\d+)|(?:^|[\s(\[])#(\d+)`)

type mention struct{ place, number string }

// mentions returns the issues the section under a heading names, each with its
// file and line. It fails when the text has no such section.
func mentions(path, text, heading string) ([]mention, error) {
	var found []mention
	inside := false
	line := 0
	for content := range strings.Lines(text) {
		line++
		switch {
		case strings.TrimSpace(content) == heading:
			inside = true
		case inside && strings.HasPrefix(content, "## "):
			return found, nil
		case inside:
			for _, match := range issueNumber.FindAllStringSubmatch(content, -1) {
				m := mention{fmt.Sprintf("%s:%d", path, line), match[1] + match[2]}
				if !slices.Contains(found, m) {
					found = append(found, m)
				}
			}
		}
	}
	if !inside {
		return nil, fmt.Errorf("%s has no section %q", path, heading)
	}
	return found, nil
}

// TestLivePlannedIssuesAreOpen reads the issues with the gh login.
func TestLivePlannedIssuesAreOpen(t *testing.T) {
	if os.Getenv("PARTITION_LIVE") != "1" {
		t.Skip("live test: set PARTITION_LIVE=1; it needs gh with a login")
	}
	states := map[string]string{}
	for _, section := range plannedSections {
		found, err := mentions(section.path, read(t, section.path), section.heading)
		if err != nil {
			t.Fatal(err)
		}
		if len(found) == 0 {
			t.Errorf("%s: %q names no issue", section.path, section.heading)
		}
		for _, m := range found {
			state, known := states[m.number]
			if !known {
				out, err := exec.CommandContext(t.Context(), "gh", "api",
					"repos/GravionLabs/partition/issues/"+m.number, "--jq", ".state").Output()
				if err != nil {
					t.Fatalf("%s: read #%s: %v", m.place, m.number, err)
				}
				state = strings.TrimSpace(string(out))
				states[m.number] = state
			}
			if state != "open" {
				t.Errorf("%s: names #%s as planned, but it is %s", m.place, m.number, state)
			}
		}
	}
}

func TestMentions(t *testing.T) {
	t.Parallel()
	const text = "# T\n#1\n## Planned\n[#2](https://example.org/issues/2) and (#3, #4)\n### Sub\n#5, a [link](/running#6-start)\n## Next\n#7\n"

	found, err := mentions("a.md", text, "## Planned")
	if err != nil {
		t.Fatal(err)
	}
	want := []mention{{"a.md:4", "2"}, {"a.md:4", "3"}, {"a.md:4", "4"}, {"a.md:6", "5"}}
	if !slices.Equal(found, want) {
		t.Errorf("got %v, want %v", found, want)
	}
	if _, err := mentions("a.md", text, "## Gone"); err == nil {
		t.Error("a missing section passes")
	}
}
