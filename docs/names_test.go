package docs_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// projectSection is the last section of README.md, the only place of a
// published text that says what is specific to this project.
const projectSection = "\n## About this project\n"

var (
	// The short list of allowed links: this repository, its site and the tools
	// partition works with.
	allowedRepositories = []string{"partition", "agent-events", "pinax", "poimen"}
	repositoryLink      = regexp.MustCompile(`https://github\.com/GravionLabs/([\w-]+)`)
	siteLink            = regexp.MustCompile(`(https://)?\bgravionlabs\.github\.io/partition\b`)
	// The commands that download a release and install the skill name the
	// repository without a link.
	releaseDownload = regexp.MustCompile(`gh release download --repo GravionLabs/partition\b`)
	// So do the options of gh attestation verify, which checks a release.
	releaseCheck = regexp.MustCompile(`--(repo|signer-workflow) GravionLabs/partition(/\.github/workflows/release\.yml)?( |$|\\)`)
	skillInstall = regexp.MustCompile(`npx skills add GravionLabs/partition\b`)
	// The image a release publishes has a name with no link to it.
	releaseImage = regexp.MustCompile(`\bghcr\.io/gravionlabs/partition\b([^\w/-]|$)`)
	// A test in deploy/ imports a package of this module, whose path is the
	// address of this repository.
	ownImport = regexp.MustCompile(`"github\.com/GravionLabs/partition/internal/[\w/]+"`)

	// The app of deploy/macos and its LaunchAgent have an identifier, which is
	// no link either.
	bundleIdentifier = regexp.MustCompile(`\bio\.gravionlabs\.partition-worker\b`)

	ownName = regexp.MustCompile(`(?i)gravion|cartouche|delivery[- ]sandbox|deliver[- ]loop|deliver\.json|DELIVER_|ready-mark\.mts|ADR 0(013|029)\b|\b(corax|helix|agentlens)\b`)
)

// ownNames returns the lines of a text that name something of GravionLabs
// outside the allowed links.
func ownNames(text string) []string {
	var found []string
	for line := range strings.Lines(text) {
		rest := repositoryLink.ReplaceAllStringFunc(line, func(link string) string {
			if slices.Contains(allowedRepositories, repositoryLink.FindStringSubmatch(link)[1]) {
				return ""
			}
			return link
		})
		rest = siteLink.ReplaceAllString(rest, "")
		rest = releaseDownload.ReplaceAllString(rest, "")
		rest = releaseCheck.ReplaceAllString(rest, "")
		rest = skillInstall.ReplaceAllString(rest, "")
		rest = releaseImage.ReplaceAllString(rest, "$1")
		rest = bundleIdentifier.ReplaceAllString(rest, "")
		rest = ownImport.ReplaceAllString(rest, "")
		if ownName.MatchString(rest) {
			found = append(found, strings.TrimSpace(line))
		}
	}
	return found
}

// publishedPages returns the files that site/pages.mjs publishes, from docs/.
func publishedPages(t *testing.T) []string {
	t.Helper()
	script := read(t, "../site/pages.mjs")
	_, list, found := strings.Cut(script, "export const pages = {\n")
	list, _, end := strings.Cut(list, "\n};")
	if !found || !end {
		t.Fatal("site/pages.mjs has no list of pages")
	}
	var names []string
	for _, match := range regexp.MustCompile(`(?m)^\s*'?([\w-]+)'?:`).FindAllStringSubmatch(list, -1) {
		if match[1] == "glossary" {
			names = append(names, glossaryPath)
			continue
		}
		names = append(names, match[1]+".md")
	}
	if len(names) == 0 {
		t.Fatal("site/pages.mjs publishes no page")
	}
	return names
}

// ownPages returns the own pages of the site. The pages written from the
// published files lie beside them.
func ownPages(t *testing.T, published []string) []string {
	t.Helper()
	var own []string
	for _, path := range filesBelow(t, "../site/src/content/docs") {
		// The written glossary has another name than its source.
		if name := filepath.Base(path); !slices.Contains(published, name) && name != "glossary.md" {
			own = append(own, path)
		}
	}
	return own
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// filesBelow returns the files of a folder, without a local .env.
func filesBelow(t *testing.T, folder string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && entry.Name() != ".env" {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestPublishedTextsNameNothingOfOurs(t *testing.T) {
	t.Parallel()
	pages := publishedPages(t)
	texts := map[string]string{}
	for _, page := range pages {
		texts[page] = read(t, page)
	}
	for _, path := range ownPages(t, pages) {
		texts[path] = read(t, path)
	}
	for _, path := range filesBelow(t, "../skills") {
		texts[path] = read(t, path)
	}
	for _, path := range append(filesBelow(t, "../deploy"), "../site/src/components/Workflow.astro", "../site/src/components/Loop.astro", "../site/src/components/Factory.astro", "../site/src/components/Stations.astro", "../site/src/lib/stations.ts", "../site/src/components/Picture.astro", "../site/src/assets/hero.svg", "../site/src/assets/logo.svg") {
		texts[path] = read(t, path)
	}

	readme, project, found := strings.Cut(read(t, "../README.md"), projectSection)
	if !found || strings.Contains(project, "\n## ") {
		t.Errorf("README.md has no last section %q", strings.TrimSpace(projectSection))
	}
	texts["../README.md"] = readme

	for path, text := range texts {
		for _, line := range ownNames(text) {
			t.Errorf("%s names something of GravionLabs: %s", path, line)
		}
	}
}

func TestOwnNames(t *testing.T) {
	t.Parallel()
	for _, fine := range []string{
		"[partition](https://github.com/GravionLabs/partition/releases)",
		"[agent-events](https://github.com/GravionLabs/agent-events) and https://github.com/GravionLabs/pinax.",
		"[poimen](https://github.com/GravionLabs/poimen), a desktop app",
		"Documentation: [gravionlabs.github.io/partition](https://gravionlabs.github.io/partition/)",
		"gh release download --repo GravionLabs/partition --pattern x",
		"gh attestation verify x --repo GravionLabs/partition \\",
		"--signer-workflow GravionLabs/partition/.github/workflows/release.yml",
		"npx skills add GravionLabs/partition --skill partition -g",
		"image: ghcr.io/gravionlabs/partition:1.2.3",
		"<string>io.gravionlabs.partition-worker</string>",
		"repo: acme/shop",
		`	"github.com/GravionLabs/partition/internal/browsertest"`,
	} {
		if found := ownNames(fine); len(found) != 0 {
			t.Errorf("%q is refused", fine)
		}
	}
	for _, bad := range []string{
		"repo: GravionLabs/partition",
		"item = 'GravionLabs/partition#147'",
		"[skills](https://github.com/GravionLabs/skills)",
		"https://github.com/GravionLabs/partition-other",
		"https://github.com/GravionLabs/pinax and GravionLabs/cartouche",
		"ghcr.io/gravionlabs/partition-other",
		"the delivery-sandbox",
		"as the deliver loop does",
		"as in ADR 0029",
		"~/.config/gravionlabs/app.json",
		`"github.com/GravionLabs/skills/internal/x"`,
	} {
		if len(ownNames(bad)) != 1 {
			t.Errorf("%q passes", bad)
		}
	}
}
