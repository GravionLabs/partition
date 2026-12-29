package docs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// plannedWords call something planned or not built.
	plannedWords = regexp.MustCompile(`(?i)\b(planned|not (yet )?built)\b`)
	// declined is how GitHub and the guides name an issue that nobody will do.
	declined = regexp.MustCompile(`(?i)\bnot planned\b`)
	// tableLink leads to the table of what is not built.
	tableLink    = regexp.MustCompile(`\]\([^)\s]*#not-built-yet\)`)
	sentenceEnd  = regexp.MustCompile(`[.!?]\s+`)
	issueCell    = regexp.MustCompile(`^(none|\[#(\d+)\]\(https://github\.com/GravionLabs/partition/issues/\d+\)(, \[#\d+\]\(https://github\.com/GravionLabs/partition/issues/\d+\))*)$`)
	tableDivider = regexp.MustCompile(`^\|(\s*:?-+:?\s*\|)+$`)
)

// notBuiltTable returns the issues of the table under "Not built yet", and the
// text without that section.
func notBuiltTable(text string) (listed map[string]bool, rest string, err error) {
	before, after, found := strings.Cut(text, "\n## Not built yet\n")
	if !found {
		return nil, "", fmt.Errorf("no section %q", "Not built yet")
	}
	section, after, _ := strings.Cut(after, "\n## ")
	listed = map[string]bool{}
	rows := 0
	for line := range strings.Lines(section) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") || tableDivider.MatchString(line) {
			continue
		}
		if rows++; rows == 1 {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		cell := strings.TrimSpace(cells[len(cells)-1])
		if len(cells) != 3 || !issueCell.MatchString(cell) {
			return nil, "", fmt.Errorf("a row does not end in its issues or \"none\": %s", line)
		}
		for _, match := range issueNumber.FindAllStringSubmatch(cell, -1) {
			listed[match[1]+match[2]] = true
		}
	}
	if rows < 2 {
		return nil, "", fmt.Errorf("the section %q has no table", "Not built yet")
	}
	return listed, before + "\n## " + after, nil
}

// units splits a page into what is judged on its own: a sentence, a row of a
// table, or a whole table when its head calls a column planned.
func units(text string) []string {
	var found []string
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		switch {
		// The style of the boxes of a diagram.
		case strings.HasPrefix(line, "classDef "), strings.HasPrefix(line, "class "):
		case strings.HasPrefix(line, "|"):
			if i+1 < len(lines) && tableDivider.MatchString(strings.TrimSpace(lines[i+1])) && plannedWords.MatchString(line) {
				end := i
				for end+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end+1]), "|") {
					end++
				}
				line, i = strings.Join(lines[i:end+1], "\n"), end
			}
			found = append(found, line)
		default:
			found = append(found, sentenceEnd.Split(line, -1)...)
		}
	}
	return found
}

// unlisted returns what a page calls planned or not built that the table does
// not list: an issue without a row, or, in prose, a statement that names no
// issue and does not link to the table.
func unlisted(text string, listed map[string]bool, prose bool) []string {
	var found []string
	for _, unit := range units(text) {
		if !plannedWords.MatchString(declined.ReplaceAllString(unit, "")) {
			continue
		}
		issues := issueNumber.FindAllStringSubmatch(unit, -1)
		var numbers []string
		for _, match := range issues {
			numbers = append(numbers, match[1]+match[2])
		}
		slices.Sort(numbers)
		// A link names its issue twice: in its text and in its target.
		for _, number := range slices.Compact(numbers) {
			if !listed[number] {
				found = append(found, fmt.Sprintf("#%s is not in the table: %s", number, unit))
			}
		}
		if prose && len(issues) == 0 && !tableLink.MatchString(unit) {
			found = append(found, "no issue and no link to the table: "+unit)
		}
	}
	return found
}

// readerPages returns the files a reader sees: the README, the pages of the
// site, the files of docs/ the site publishes and the pictures of the site.
func readerPages(t *testing.T) []string {
	t.Helper()
	written := publishedPages(t)
	paths := append([]string{"../README.md"}, written...)
	for _, pattern := range []string{"../site/src/content/docs/*.md*", "../site/src/components/*.astro"} {
		matches, err := filepath.Glob(pattern)
		if err != nil || len(matches) == 0 {
			t.Fatalf("no file %s: %v", pattern, err)
		}
		for _, path := range matches {
			// A build of the site writes the pages of docs/ here too.
			if !slices.Contains(written, filepath.Base(path)) {
				paths = append(paths, path)
			}
		}
	}
	return paths
}

func TestPlannedIsInTheTable(t *testing.T) {
	t.Parallel()
	listed, guide, err := notBuiltTable(read(t, "running.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range readerPages(t) {
		text := guide
		if path != "running.md" {
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text = string(content)
		}
		// A picture cannot link; its page does.
		for _, found := range unlisted(text, listed, filepath.Ext(path) != ".astro") {
			t.Errorf("%s: %s", path, found)
		}
	}
}

// What is still open is what the table lists: the README adds nothing to it.
func TestTheReadmeLeavesWhatIsOpenToTheTable(t *testing.T) {
	t.Parallel()
	const want = "\n| Still open | [What is not built yet](docs/running.md#not-built-yet) |\n"
	if !strings.Contains(read(t, "../README.md"), want) {
		t.Errorf("README.md: the row is not %q", strings.TrimSpace(want))
	}
}

func TestUnlisted(t *testing.T) {
	t.Parallel()
	listed := map[string]bool{"2": true}
	for name, test := range map[string]struct {
		text string
		want int
	}{
		"a listed issue":                {"Planned ([#2](https://example.org/issues/2)).", 0},
		"an issue without a row":        {"This is not built ([#3](https://example.org/issues/3)).", 1},
		"one of two without a row":      {"S[\"planned (#2, #3)\"]", 1},
		"not yet built":                 {"This is not yet built (#3).", 1},
		"a link to the table":           {"It is [not built yet](docs/running.md#not-built-yet).", 0},
		"neither":                       {"This is planned.", 1},
		"the link is another sentence":  {"This is planned. See [there](#not-built-yet).", 1},
		"declined":                      {"Close it as not planned, as #3.", 0},
		"rows of a table":               {"| a | planned (#2) |\n| b | planned (#3) |", 1},
		"a column of planned things":    {"| Step | Planned |\n| :-- | :-- |\n| a | #2 |\n| b | #3 |", 1},
		"the style of a diagram":        {"  classDef planned stroke-dasharray: 5 5\n  class A,F planned", 0},
		"nothing is said to be missing": {"See #3.", 0},
	} {
		if found := unlisted(test.text, listed, true); len(found) != test.want {
			t.Errorf("%s: got %q, want %d", name, found, test.want)
		}
	}
	if found := unlisted("<text>planned</text>", listed, false); len(found) != 0 {
		t.Errorf("a picture has to link: %q", found)
	}
}

func TestNotBuiltTable(t *testing.T) {
	t.Parallel()
	const head = "# T\n\n## Not built yet\n\n| What | Today | Issue |\n| :-- | :-- | :-- |\n"
	listed, rest, err := notBuiltTable(head + "| a | #9 | [#2](https://github.com/GravionLabs/partition/issues/2) |\n| b | c | none |\n\n## Next\n\ntext\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || !listed["2"] {
		t.Errorf("listed %v, want #2 only", listed)
	}
	if strings.Contains(rest, "| a |") || !strings.Contains(rest, "Next") {
		t.Errorf("rest is %q", rest)
	}
	for name, text := range map[string]string{
		"no section":          "# T\n",
		"no table":            "# T\n\n## Not built yet\n\ntext\n",
		"a row without issue": head + "| a | b | |\n",
		"another word":        head + "| a | b | later |\n",
	} {
		if _, _, err := notBuiltTable(text); err == nil {
			t.Errorf("%s passes", name)
		}
	}
}
