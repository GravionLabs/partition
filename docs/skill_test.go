package docs_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

const skillFolder = "../skills/partition"

var (
	markdownLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	heading      = regexp.MustCompile("(?m)^#{1,6} (.+)$")
)

// anchor returns the anchor GitHub gives a heading.
func anchor(title string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			out.WriteRune(r)
		case r == ' ':
			out.WriteByte('-')
		}
	}
	return out.String()
}

func TestAnchor(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"The way back":                 "the-way-back",
		"`no route to host` on laptop": "no-route-to-host-on-laptop",
		"5. Start the dispatcher":      "5-start-the-dispatcher",
	} {
		if got := anchor(title); got != want {
			t.Errorf("anchor(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestEveryLinkOfTheSkillHasItsTarget(t *testing.T) {
	t.Parallel()
	intoDocs := 0
	for _, file := range filesBelow(t, skillFolder) {
		for _, m := range markdownLink.FindAllStringSubmatch(read(t, file), -1) {
			path, fragment, _ := strings.Cut(m[1], "#")
			target := file
			if path != "" {
				target = filepath.Join(filepath.Dir(file), path)
			}
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s links to %s, which is not there", file, m[1])
				continue
			}
			if strings.HasPrefix(filepath.ToSlash(target), "../docs/") {
				intoDocs++
			}
			if fragment == "" {
				continue
			}
			var anchors []string
			for _, h := range heading.FindAllStringSubmatch(read(t, target), -1) {
				anchors = append(anchors, anchor(h[1]))
			}
			if !slices.Contains(anchors, fragment) {
				t.Errorf("%s links to %s, a heading that is not there", file, m[1])
			}
		}
	}
	if intoDocs == 0 {
		t.Error("no link into docs/ found")
	}
}

func TestTheSkillNamesWhatNeedsAYes(t *testing.T) {
	t.Parallel()
	_, list, found := strings.Cut(read(t, skillFolder+"/SKILL.md"), "\n## Only after a yes\n")
	if !found {
		t.Fatal("SKILL.md does not say what needs a yes")
	}
	list, _, _ = strings.Cut(list, "\n## ")
	for _, step := range []string{"stop", "restart", "update", "unpause", "giving back", "adding a repository"} {
		if !strings.Contains(list, "**"+step+"**") {
			t.Errorf("SKILL.md does not name %q among the steps that need a yes", step)
		}
	}
	for _, file := range filesBelow(t, skillFolder+"/references") {
		if !strings.Contains(read(t, file), "\n## Only after a yes\n") {
			t.Errorf("%s does not say what needs a yes", file)
		}
	}
}
