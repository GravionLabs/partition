// Package docs holds the tests of the documents.
package docs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// closedEntries is the number of entries of research-log.md, which is closed.
// Raise it only for an entry that a pull request added before the log was
// closed on the base; a new finding is a file in research-log/.
const closedEntries = 48

var (
	findingName  = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})-[a-z0-9]+(-[a-z0-9]+)*\.md$`)
	findingLines = []string{"Hypothesis", "Source", "Observation", "Consequence", "Issues"}
)

// headings returns the entry headings of a log, without those in code blocks.
func headings(markdown string) []string {
	var found []string
	fenced := false
	for line := range strings.Lines(markdown) {
		switch {
		case strings.HasPrefix(line, "```"):
			fenced = !fenced
		case !fenced && strings.HasPrefix(line, "## ") && !strings.HasPrefix(line, "## Entry format"):
			found = append(found, strings.TrimSpace(line))
		}
	}
	return found
}

// checkFinding returns what is wrong with one file of research-log/.
func checkFinding(name, content string) []string {
	match := findingName.FindStringSubmatch(name)
	if match == nil {
		return []string{"the name is not <YYYY-MM-DD>-<slug>.md"}
	}
	date := match[1]
	var wrong []string
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		wrong = append(wrong, "the date of the name does not exist")
	}
	first, _, _ := strings.Cut(content, "\n")
	if title, ok := strings.CutPrefix(first, "## "+date+" "); !ok || strings.TrimSpace(title) == "" {
		wrong = append(wrong, fmt.Sprintf("the first line is not %q", "## "+date+" <short title>"))
	}
	if n := len(headings(content)); n > 1 {
		wrong = append(wrong, fmt.Sprintf("%d entries in one file", n))
	}
	for _, key := range findingLines {
		line := regexp.MustCompile(`(?m)^- ` + key + `:[ \t]*\S`)
		if !line.MatchString(content) {
			wrong = append(wrong, fmt.Sprintf("the line %q is missing or empty", "- "+key+": "))
		}
	}
	return wrong
}

func TestFindings(t *testing.T) {
	t.Parallel()
	files, err := os.ReadDir("research-log")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		path := filepath.Join("research-log", file.Name())
		if file.IsDir() {
			t.Errorf("%s: a folder, not a finding", path)
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, wrong := range checkFinding(file.Name(), string(content)) {
			t.Errorf("%s: %s", path, wrong)
		}
	}
}

func TestOldLogIsClosed(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("research-log.md")
	if err != nil {
		t.Fatal(err)
	}
	found := headings(string(content))
	if len(found) != closedEntries {
		t.Errorf("research-log.md has %d entries, want %d: it is closed, write a new finding to research-log/<YYYY-MM-DD>-<slug>.md; last entry: %q",
			len(found), closedEntries, found[len(found)-1])
	}
}

func TestCheckFinding(t *testing.T) {
	t.Parallel()
	const name = "2026-12-22-a-finding.md"
	const entry = "## 2026-12-22 A finding\n\n- Hypothesis: baseline\n- Source: a run\n- Observation: it is so\n- Consequence: none\n- Issues: #1\n"

	if wrong := checkFinding(name, entry); len(wrong) != 0 {
		t.Fatalf("a correct finding: %v", wrong)
	}
	for _, bad := range []string{"a-finding.md", "2026-12-22.md", "2026-12-22-A-Finding.md", "2026-12-22-a_finding.md", "2026-12-22-a-finding.txt", "2026-13-01-a-finding.md"} {
		if len(checkFinding(bad, entry)) == 0 {
			t.Errorf("name %q passes", bad)
		}
	}
	for _, key := range findingLines {
		without := strings.Replace(entry, "- "+key+":", "-", 1)
		if len(checkFinding(name, without)) == 0 {
			t.Errorf("a finding without %q passes", key)
		}
	}
	for what, content := range map[string]string{
		"no heading":   strings.TrimPrefix(entry, "## 2026-12-22 A finding\n"),
		"no title":     strings.Replace(entry, " A finding", "", 1),
		"another date": strings.Replace(entry, "2026-12-22", "2026-12-21", 1),
		"empty line":   strings.Replace(entry, "- Source: a run", "- Source: ", 1),
		"two entries":  entry + "\n" + entry,
	} {
		if len(checkFinding(name, content)) == 0 {
			t.Errorf("%s: passes", what)
		}
	}
}
