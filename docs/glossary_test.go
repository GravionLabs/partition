package docs_test

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const glossaryPath = "../GLOSSARY.md"

// requiredTerms are the terms the glossary must not lose.
var requiredTerms = []string{
	"item", "job", "session", "task", "lease", "fencing token", "claim", "flow", "step", "policy", "route",
	"gate", "tier", "harness", "worker", "slot", "share", "handover", "take over", "give back", "ready mark",
	"accept label", "proposal", "candidate", "release", "deployment", "environment", "kind of work", "read side", "station",
}

type term struct{ name, body string }

// glossaryTerms returns the terms under "## Terms", each a heading of the third
// level. A term defined twice is an error.
func glossaryTerms(text string) ([]term, error) {
	_, list, found := strings.Cut(text, "\n## Terms\n")
	if !found {
		return nil, fmt.Errorf("there is no section %q", "## Terms")
	}
	list, _, _ = strings.Cut(list, "\n## ")
	var terms []term
	seen := map[string]bool{}
	for i, part := range strings.Split("\n"+list, "\n### ") {
		if i == 0 {
			continue
		}
		name, body, _ := strings.Cut(part, "\n")
		key := strings.ToLower(strings.TrimSpace(name))
		if seen[key] {
			return nil, fmt.Errorf("%q is defined twice", name)
		}
		seen[key] = true
		terms = append(terms, term{key, strings.TrimSpace(body)})
	}
	return terms, nil
}

// entryFaults says what an entry lacks: one sentence, the names of the four
// surfaces and the words to avoid.
func entryFaults(body string) []string {
	parts := strings.Split(body, "\n\n")
	if len(parts) != 3 {
		return []string{"want a sentence, a line of names and a line of words to avoid"}
	}
	var faults []string
	if s := parts[0]; strings.Contains(s, "\n") || !strings.HasSuffix(s, ".") || strings.Contains(s, ". ") {
		faults = append(faults, "the definition is not one sentence on one line")
	}
	names, found := strings.CutPrefix(parts[1], "Names: ")
	if !found {
		faults = append(faults, "no line of names")
	}
	for _, surface := range []string{"command line ", "protocol ", "labels ", "web app "} {
		if !strings.Contains(names, surface) {
			faults = append(faults, "no name for the "+strings.TrimSpace(surface))
		}
	}
	if avoid, found := strings.CutPrefix(parts[2], "_Avoid_: "); !found || avoid == "" {
		faults = append(faults, "no words to avoid")
	}
	return faults
}

// deadTermLinks returns the links of a page to the glossary that lead nowhere:
// to a heading that is not there, or by a path that is not that of the file.
func deadTermLinks(path, text string, anchors map[string]bool) []string {
	var dead []string
	for _, link := range markdownLink.FindAllStringSubmatch(text, -1) {
		to := strings.TrimPrefix(link[1], "https://gravionlabs.github.io/partition")
		file, fragment, has := strings.Cut(to, "#")
		switch {
		case file == "/glossary":
		case file == "" && path == glossaryPath:
		case strings.HasSuffix(file, "GLOSSARY.md") && !strings.Contains(file, "://"):
			if filepath.Join(filepath.Dir(path), file) != filepath.Clean(glossaryPath) {
				dead = append(dead, link[1])
				continue
			}
		default:
			continue
		}
		if has && !anchors[fragment] {
			dead = append(dead, link[1])
		}
	}
	return dead
}

func glossaryAnchors(text string) map[string]bool {
	anchors := map[string]bool{}
	for _, h := range heading.FindAllStringSubmatch(text, -1) {
		anchors[anchor(h[1])] = true
	}
	return anchors
}

func TestTheGlossaryDefinesEveryTermOnceAndInFull(t *testing.T) {
	t.Parallel()
	terms, err := glossaryTerms(read(t, glossaryPath))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range terms {
		names = append(names, entry.name)
		for _, fault := range entryFaults(entry.body) {
			t.Errorf("%s: %s", entry.name, fault)
		}
	}
	for _, want := range append(requiredTerms, "version") {
		if !slices.Contains(names, want) {
			t.Errorf("the glossary does not define %q", want)
		}
	}
}

func TestTheGlossaryGivesEachMeaningOfReleaseAWord(t *testing.T) {
	t.Parallel()
	_, section, found := strings.Cut(read(t, glossaryPath), "\n## Release, ready mark and version\n")
	section, _, _ = strings.Cut(section, "\n## ")
	for _, want := range []string{"[ready mark](#ready-mark)", "[release](#release)", "[version](#version)"} {
		if !found || !strings.Contains(section, "| "+want) {
			t.Errorf("the table of the meanings of release does not name %s", want)
		}
	}
}

func TestTheLinksToTermsLeadToThem(t *testing.T) {
	t.Parallel()
	anchors := glossaryAnchors(read(t, glossaryPath))
	pages := []string{glossaryPath, "../README.md", "../AGENTS.md"}
	markdown := regexp.MustCompile(`\.mdx?$`)
	for _, folder := range []string{".", "../site/src/content/docs", "../skills"} {
		for _, path := range filesBelow(t, folder) {
			if markdown.MatchString(path) {
				pages = append(pages, path)
			}
		}
	}
	for _, path := range pages {
		for _, link := range deadTermLinks(path, read(t, path), anchors) {
			t.Errorf("%s: the link %s leads nowhere", path, link)
		}
	}
}

func TestTheGlossaryIsPublishedAndNamed(t *testing.T) {
	t.Parallel()
	if !slices.Contains(publishedPages(t), glossaryPath) {
		t.Error("site/pages.mjs does not publish the glossary")
	}
	for path, want := range map[string]string{"../README.md": "](GLOSSARY.md)", "../AGENTS.md": "A new term goes into [GLOSSARY.md](GLOSSARY.md)"} {
		if !strings.Contains(read(t, path), want) {
			t.Errorf("%s does not have %q", path, want)
		}
	}
}

func TestGlossaryTerms(t *testing.T) {
	t.Parallel()
	terms, err := glossaryTerms("# G\n## Terms\n\n### Item\n\nA.\n\n### Job\n\nB.\n\n## Next\n\n### Item\n")
	if err != nil || !slices.Equal(terms, []term{{"item", "A."}, {"job", "B."}}) {
		t.Errorf("got %v, %v", terms, err)
	}
	if _, err := glossaryTerms("# G\n## Terms\n\n### Item\n\nA.\n\n### item\n\nB.\n"); err == nil {
		t.Error("a term defined twice passes")
	}
	if _, err := glossaryTerms("# G\n"); err == nil {
		t.Error("a glossary without terms passes")
	}
}

func TestEntryFaults(t *testing.T) {
	t.Parallel()
	const names = "Names: command line none; protocol `x`; labels none; web app none."
	if faults := entryFaults("A thing.\n\n" + names + "\n\n_Avoid_: stuff"); len(faults) != 0 {
		t.Errorf("a full entry has %v", faults)
	}
	for _, bad := range []string{
		"A thing.",
		"A thing. And more.\n\n" + names + "\n\n_Avoid_: stuff",
		"A thing.\n\nNames: command line none; protocol none; labels none.\n\n_Avoid_: stuff",
		"A thing.\n\n" + names + "\n\nAvoid nothing.",
	} {
		if len(entryFaults(bad)) == 0 {
			t.Errorf("%q passes", bad)
		}
	}
}

func TestDeadTermLinks(t *testing.T) {
	t.Parallel()
	anchors := map[string]bool{"item": true}
	fine := "[a](../GLOSSARY.md#item) [b](/glossary#item) [c](../GLOSSARY.md) [d](#other) [e](flow.md#gone)"
	if dead := deadTermLinks("flow.md", fine, anchors); len(dead) != 0 {
		t.Errorf("refused: %v", dead)
	}
	bad := "[a](../GLOSSARY.md#gone) [b](/glossary#gone) [c](GLOSSARY.md#item) [d](https://gravionlabs.github.io/partition/glossary#gone)"
	if dead := deadTermLinks("flow.md", bad, anchors); len(dead) != 4 {
		t.Errorf("got %v, want four", dead)
	}
	if dead := deadTermLinks(glossaryPath, "[a](#gone) [b](#item)", anchors); !slices.Equal(dead, []string{"#gone"}) {
		t.Errorf("got %v in the glossary", dead)
	}
}
