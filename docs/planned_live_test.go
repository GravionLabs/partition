package docs_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// plannedSection is a text that names issues as planned: from its heading to the
// next one of the same or a higher level, or the whole file without a heading.
type plannedSection struct{ path, heading string }

var plannedSections = []plannedSection{
	{"running.md", "## Not built yet"},
	{"../README.md", "## How partition develops itself"},
	{"../site/src/content/docs/overview.mdx", "## How partition develops itself"},
	// The stations may all be built or outside partition, and then name no issue.
	{"../site/src/lib/stations.ts", ""},
}

// issueNumber finds the link of an issue and its short form, as in "#12".
var issueNumber = regexp.MustCompile(`/issues/(\d+)|(?:^|[\s(\[])#(\d+)`)

type mention struct{ place, number string }

// mentions returns the issues the section under a heading names, each with its
// file and line. It fails when the text has no such section.
func mentions(path, text, heading string) ([]mention, error) {
	var found []mention
	inside := heading == ""
	line := 0
	for content := range strings.Lines(text) {
		line++
		switch {
		case heading != "" && strings.TrimSpace(content) == heading:
			inside = true
		case heading != "" && inside && strings.HasPrefix(content, "## "):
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

// closedMention is a place that names as planned an issue that is not open.
type closedMention struct {
	mention
	state string
}

func (c closedMention) String() string {
	return fmt.Sprintf("%s: names #%s as planned, but it is %s", c.place, c.number, c.state)
}

// warning is the line that makes GitHub Actions show c on its file and line, and
// fails nothing. The place is relative to docs/, the file of the line to the root.
func (c closedMention) warning() string {
	file, line, _ := strings.Cut(c.place, ":")
	file = path.Join("docs", file)
	return fmt.Sprintf("::warning file=%s,line=%s,title=A planned issue is not open::%s:%s names #%s as planned, but it is %s",
		file, line, file, line, c.number, c.state)
}

// notOpen returns the places of the sections that name an issue that is not
// open. text reads a file and state asks for an issue, once each.
func notOpen(sections []plannedSection, text func(path string) string,
	state func(number string) (string, error)) ([]closedMention, error) {
	var closed []closedMention
	states := map[string]string{}
	for _, section := range sections {
		found, err := mentions(section.path, text(section.path), section.heading)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 && section.heading != "" {
			return nil, fmt.Errorf("%s: %q names no issue", section.path, section.heading)
		}
		for _, m := range found {
			is, known := states[m.number]
			if !known {
				if is, err = state(m.number); err != nil {
					return nil, fmt.Errorf("%s: read #%s: %w", m.place, m.number, err)
				}
				states[m.number] = is
			}
			if is != "open" {
				closed = append(closed, closedMention{m, is})
			}
		}
	}
	return closed, nil
}

// TestLivePlannedIssuesAreOpen reads the issues with the gh login. In GitHub
// Actions, where the release workflow runs it, an issue that is not open is a
// warning; elsewhere it fails the test.
func TestLivePlannedIssuesAreOpen(t *testing.T) {
	if os.Getenv("PARTITION_LIVE") != "1" {
		t.Skip("live test: set PARTITION_LIVE=1; it needs gh with a login")
	}
	closed, err := notOpen(plannedSections,
		func(path string) string { return read(t, path) },
		func(number string) (string, error) {
			out, err := exec.CommandContext(t.Context(), "gh", "api",
				"repos/GravionLabs/partition/issues/"+number, "--jq", ".state").Output()
			return strings.TrimSpace(string(out)), err
		})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range closed {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			// GitHub reads a command at the start of a line only, which t.Log does not write.
			fmt.Println(c.warning())
		} else {
			t.Error(c)
		}
	}
}

func TestAClosedIssueOfAStationIsWarnedOf(t *testing.T) {
	t.Parallel()
	const stations = "../site/src/lib/stations.ts"
	if !slices.Contains(plannedSections, plannedSection{path: stations}) {
		t.Fatal("the live test does not read the stations")
	}
	text := "// the stations\n{ title: 'A', by: 'planned: #7', planned: true },\n{ title: 'B', by: 'planned: #8, #7', planned: true },\n"
	asked := 0
	closed, err := notOpen([]plannedSection{{path: stations}},
		func(string) string { return text },
		func(number string) (string, error) {
			asked++
			return map[string]string{"7": "closed", "8": "open"}[number], nil
		})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range closed {
		got = append(got, c.warning())
	}
	const warning = "::warning file=site/src/lib/stations.ts,line=%[1]d,title=A planned issue is not open::site/src/lib/stations.ts:%[1]d names #7 as planned, but it is closed"
	if want := []string{fmt.Sprintf(warning, 2), fmt.Sprintf(warning, 3)}; !slices.Equal(got, want) || asked != 2 {
		t.Errorf("got %q after %d questions, want %q after 2", got, asked, want)
	}
}

func TestNotOpen(t *testing.T) {
	t.Parallel()
	open := func(string) (string, error) { return "open", nil }
	for name, test := range map[string]struct {
		section plannedSection
		text    string
		state   func(string) (string, error)
		fails   bool
	}{
		"a file without an issue":    {plannedSection{path: "a.ts"}, "none\n", open, false},
		"a section without an issue": {plannedSection{"a.md", "## P"}, "## P\nnone\n", open, true},
		"a missing section":          {plannedSection{"a.md", "## P"}, "#1\n", open, true},
		"an issue that is not read": {plannedSection{path: "a.ts"}, "(#1)\n",
			func(string) (string, error) { return "", errors.New("no login") }, true},
	} {
		closed, err := notOpen([]plannedSection{test.section}, func(string) string { return test.text }, test.state)
		if (err != nil) != test.fails || len(closed) != 0 {
			t.Errorf("%s: got %v and %v", name, closed, err)
		}
	}
}

func TestTheReleaseWorkflowChecksThePlannedIssues(t *testing.T) {
	t.Parallel()
	_, job, found := strings.Cut(read(t, "../.github/workflows/release.yml"), "\n  planned:\n")
	if !found {
		t.Fatal("release.yml has no job planned")
	}
	job, _, _ = strings.Cut(job, "\n  build:\n")
	for _, want := range []string{
		"continue-on-error: true", "issues: read", `PARTITION_LIVE: "1"`,
		"go test -v -count=1 -run '^TestLivePlannedIssuesAreOpen$' ./docs ||",
	} {
		if !strings.Contains(job, want) {
			t.Errorf("the job planned of release.yml lacks %q", want)
		}
	}
	if workflow := read(t, "../.github/workflows/release.yml"); regexp.MustCompile(`needs[^\n]*\bplanned\b`).MatchString(workflow) {
		t.Error("a job of release.yml waits for the job planned")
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
