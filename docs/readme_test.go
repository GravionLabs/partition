package docs_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	startPage = "../site/src/content/docs/index.md"
	siteURL   = "https://gravionlabs.github.io/partition"
)

// startTagline returns the tagline in the front matter of the start page.
func startTagline(t *testing.T) string {
	t.Helper()
	match := regexp.MustCompile(`(?m)^  tagline: "([^"]+)"$`).FindStringSubmatch(read(t, startPage))
	if match == nil {
		t.Fatal("the start page has no tagline")
	}
	return match[1]
}

// TestTheReadmeOpensAsTheStartPageDoes: icon, name, tagline, the two links,
// picture, introduction and the four points, in this order.
func TestTheReadmeOpensAsTheStartPageDoes(t *testing.T) {
	t.Parallel()
	tagline := startTagline(t)
	if want := "partition is a software factory: "; !strings.HasPrefix(tagline, want) {
		t.Errorf("the tagline does not start with %q", want)
	}
	_, body, _ := strings.Cut(read(t, startPage), "\n---\n")
	body, _, _ = strings.Cut(body, "\n## ")
	body = strings.ReplaceAll(strings.TrimSpace(body), "](/glossary#", "](GLOSSARY.md#")
	if points := strings.Count(body, "\n- **"); points != 4 {
		t.Errorf("the start page has %d points", points)
	}

	opening, _, _ := strings.Cut(read(t, "../README.md"), "\n## ")
	rest := opening
	for _, part := range []string{
		`<img src="site/src/assets/logo.svg" `,
		"\n# partition\n",
		"\n" + strings.Replace(tagline, "software factory", "[software factory]("+siteURL+"/software-factory)", 1) + "\n",
		"[How it works](" + siteURL + "/overview)",
		"[Run it](" + siteURL + "/quick-start)",
		"](site/src/assets/hero.svg)",
		"\n" + body + "\n",
		"](" + siteURL + "/software-factory#the-stations)",
	} {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("the opening of README.md lacks, or has out of order, %q", part)
		}
		rest = after
	}
	for _, alt := range []string{
		`<img src="site/src/assets/logo.svg" [^>]*alt="[^"]{20,}"`,
		`!\[[^\]]{20,}\]\(site/src/assets/hero\.svg\)`,
	} {
		if !regexp.MustCompile(alt).MatchString(opening) {
			t.Errorf("README.md has no picture with a text as %s", alt)
		}
	}
	for _, path := range []string{"../site/src/assets/logo.svg", "../site/src/assets/hero.svg"} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
	if strings.Contains(opening, "```") {
		t.Error("the opening of README.md has a diagram or code of its own")
	}
}

// TestTheQuickStartIsTheWayToRunPartition: the start page and the README
// lead to it, and the site publishes it.
func TestTheQuickStartIsTheWayToRunPartition(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		startPage:      "    - text: Run it\n      link: /quick-start\n",
		"../README.md": "To run partition, follow the [quick start](docs/quick-start.md)",
	} {
		if !strings.Contains(read(t, path), want) {
			t.Errorf("%s does not say %q", path, want)
		}
	}
	if !slices.Contains(publishedPages(t), "quick-start.md") {
		t.Error("site/pages.mjs does not publish docs/quick-start.md")
	}
}

// TestThePictureHasOneSource: the site inlines the file the README shows, and
// draws nothing of its own.
func TestThePictureHasOneSource(t *testing.T) {
	t.Parallel()
	component := read(t, "../site/src/components/Picture.astro")
	if !strings.Contains(component, "from '../assets/hero.svg?raw'") || regexp.MustCompile(`<(svg|rect|path|circle)\b`).MatchString(component) {
		t.Error("Picture.astro does not take its drawing from hero.svg alone")
	}
	svg := read(t, "../site/src/assets/hero.svg")
	for _, want := range []string{"@media (prefers-color-scheme: dark)", "var(--vp-c-bg, ", `role="img" aria-label="`} {
		if !strings.Contains(svg, want) {
			t.Errorf("hero.svg does not have %q", want)
		}
	}
}

// TestTheReadmeHasNoDesignSections: after the opening there is how to use
// partition and what it is as a project; the design has its own page.
func TestTheReadmeHasNoDesignSections(t *testing.T) {
	t.Parallel()
	headings := func(path string) (found []string) {
		for _, match := range regexp.MustCompile(`(?m)^## (.+)$`).FindAllStringSubmatch(read(t, path), -1) {
			found = append(found, match[1])
		}
		return found
	}
	want := []string{"Try it", "Build and run", "How partition develops itself", "License", "About this project"}
	if got := headings("../README.md"); !slices.Equal(got, want) {
		t.Errorf("README.md has the sections %q, want %q", got, want)
	}
	want = []string{"Why", "Principles", "The parts", "Architecture", "Events and reactions", "A job and its lease", "The default flow", "Built to change"}
	if got := headings(architecture); !slices.Equal(got, want) {
		t.Errorf("docs/architecture.md has the sections %q, want %q", got, want)
	}
	readme := read(t, "../README.md")
	for _, link := range []string{"](docs/architecture.md)", "](SECURITY.md)", siteURL + "/overview#how-partition-develops-itself)", siteURL + "/#partition-builds-itself)"} {
		if !strings.Contains(readme, link) {
			t.Errorf("README.md does not have the link %s", link)
		}
	}
	if !slices.Contains(publishedPages(t), architecture) {
		t.Error("site/pages.mjs does not publish docs/architecture.md")
	}
}

// TestEveryPlaceSaysSoftwareFactory holds the descriptions to one wording.
func TestEveryPlaceSaysSoftwareFactory(t *testing.T) {
	t.Parallel()
	tagline := startTagline(t)
	for path, want := range map[string]string{
		"../site/astro.config.mjs":                      "description: '" + tagline + "'",
		"../site/src/content/docs/software-factory.mdx": "\n" + tagline,
		"../site/src/components/Stations.astro":         ">partition is a software factory</h2>",
		"../AGENTS.md":                                  "# AGENTS.md\n\n" + tagline,
	} {
		if !strings.Contains(read(t, path), want) {
			t.Errorf("%s does not say %q", path, want)
		}
	}
}
