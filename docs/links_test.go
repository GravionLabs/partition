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
	fencedBlock = regexp.MustCompile("(?ms)^[ \t]*(```|~~~).*?^[ \t]*(```|~~~)[ \t]*$")
	codeText    = regexp.MustCompile("`[^`\n]*`")
	headingLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	namedAnchor = regexp.MustCompile(`<a (?:name|id)="([^"]+)"`)
)

// anchorsOf returns the anchors GitHub gives the headings of a page: a title
// that is repeated gets a number.
func anchorsOf(text string) []string {
	text = fencedBlock.ReplaceAllString(text, "")
	var anchors []string
	seen := map[string]int{}
	for _, h := range heading.FindAllStringSubmatch(text, -1) {
		name := anchor(headingLink.ReplaceAllString(strings.TrimSpace(h[1]), "$1"))
		if n := seen[name]; n > 0 {
			anchors = append(anchors, fmt.Sprintf("%s-%d", name, n))
		} else {
			anchors = append(anchors, name)
		}
		seen[name]++
	}
	for _, m := range namedAnchor.FindAllStringSubmatch(text, -1) {
		anchors = append(anchors, m[1])
	}
	return anchors
}

// deadLinks returns the relative links of the Markdown file at path that name
// a file that is not there, or an anchor its page does not have.
func deadLinks(t *testing.T, path, text string) []string {
	t.Helper()
	var dead []string
	text = codeText.ReplaceAllString(fencedBlock.ReplaceAllString(text, ""), "")
	for _, link := range markdownLink.FindAllStringSubmatch(text, -1) {
		if strings.Contains(link[1], ":") {
			continue
		}
		file, fragment, _ := strings.Cut(link[1], "#")
		target := path
		if file != "" {
			target = filepath.Join(filepath.Dir(path), file)
		}
		if _, err := os.Stat(target); err != nil {
			dead = append(dead, link[1])
			continue
		}
		if fragment != "" && strings.HasSuffix(target, ".md") && !slices.Contains(anchorsOf(read(t, target)), fragment) {
			dead = append(dead, link[1])
		}
	}
	return dead
}

func TestTheRelativeLinksOfTheDocumentsLeadSomewhere(t *testing.T) {
	t.Parallel()
	paths := []string{"../README.md"}
	for _, path := range filesBelow(t, ".") {
		if strings.HasSuffix(path, ".md") {
			paths = append(paths, path)
		}
	}
	for _, path := range paths {
		for _, link := range deadLinks(t, path, read(t, path)) {
			t.Errorf("%s: the link %s leads nowhere", path, link)
		}
	}
}

func TestDeadLinks(t *testing.T) {
	t.Parallel()
	const page = "running.md"
	for _, fine := range []string{
		"[a](web-app.md)", "[a](web-app-control-room.md#the-board)", "[a](#not-built-yet)", "[a](../README.md)",
		"[a](https://example.org/x#y)", "`[a](gone.md)`", "```text\n[a](gone.md)\n```",
	} {
		if dead := deadLinks(t, page, fine); len(dead) != 0 {
			t.Errorf("%q is refused: %v", fine, dead)
		}
	}
	for _, bad := range []string{
		"[a](gone.md)", "[a](web-app.md#gone)", "[a](#the-board)", "![a](images/gone.png)",
	} {
		if len(deadLinks(t, page, bad)) != 1 {
			t.Errorf("%q passes", bad)
		}
	}
}

func TestAnchorsOfRepeatedTitles(t *testing.T) {
	t.Parallel()
	got := anchorsOf("# A\n## Start\n```sh\n# no heading\n```\n### Start\n## See [the flow](flow.md)\n")
	if want := []string{"a", "start", "start-1", "see-the-flow"}; !slices.Equal(got, want) {
		t.Errorf("anchors %v, want %v", got, want)
	}
}
