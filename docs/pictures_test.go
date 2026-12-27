package docs_test

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// publishedPictures is where the website publishes the pictures of the web app.
const publishedPictures = "https://gravionlabs.github.io/partition/pictures/"

// takenPictures lists the files scripts/screenshots.sh takes: those of the
// pages, from their files, and those of the diagrams of docs/diagrams/.
func takenPictures(t *testing.T) []string {
	t.Helper()
	pages, err := filepath.Glob("../deploy/page_*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	entries := 0
	for _, page := range pages {
		list := read(t, page)
		entries += strings.Count(list, `", "/`)
		// Each page is taken in both themes and widths (picturesOf).
		for _, m := range regexp.MustCompile(`(?m)^\t+\{"([a-z-]+)", "/`).FindAllStringSubmatch(list, -1) {
			for _, theme := range []string{"light", "dark"} {
				files = append(files, m[1]+"-"+theme+".png", m[1]+"-narrow-"+theme+".png")
			}
		}
	}
	// A list that is read only in part would hide a committed picture.
	if len(files) != 4*entries || len(files) < 60 {
		t.Fatalf("%d pictures in the files of the pages: %v", len(files), files)
	}
	return append(files, diagramPictures(t)...)
}

// diagramPictures lists the files scripts/diagrams.sh draws.
func diagramPictures(t *testing.T) []string {
	t.Helper()
	diagrams, err := filepath.Glob("diagrams/*.uml.yaml")
	if err != nil || len(diagrams) == 0 {
		t.Fatalf("no diagram: %v", err)
	}
	var files []string
	for _, path := range diagrams {
		name := "diagram-" + strings.TrimSuffix(filepath.Base(path), ".uml.yaml")
		files = append(files, name+"-light.png", name+"-dark.png")
	}
	return files
}

// committedPictures returns the files of a list of tracked files that are
// pictures a release takes.
func committedPictures(tracked, taken []string) []string {
	var out []string
	for _, file := range tracked {
		name := file[strings.LastIndex(file, "/")+1:]
		if strings.HasPrefix(file, "docs/images/") || slices.Contains(taken, name) {
			out = append(out, file)
		}
	}
	return out
}

func TestNoPictureOfTheWebAppIsCommitted(t *testing.T) {
	t.Parallel()
	taken := takenPictures(t)
	out, err := exec.Command("git", "-C", "..", "ls-files", "-z").Output()
	if err != nil {
		t.Skipf("no list of the tracked files: %v", err)
	}
	if got := committedPictures(strings.Split(string(out), "\x00"), taken); len(got) != 0 {
		t.Errorf("committed pictures, which a release takes: %v", got)
	}
	added := []string{"docs/images/any.png", "site/public/board-light.png", "docs/diagrams/diagram-parts-dark.png", "site/public/favicon.svg"}
	if got := committedPictures(added, taken); !slices.Equal(got, added[:3]) {
		t.Errorf("of %v found %v", added, got)
	}
	if !strings.Contains(read(t, "../.gitignore"), "\n/docs/images/\n") {
		t.Error("git does not ignore docs/images/")
	}
}

// Every diagram is shown: no file is drawn for nothing.
func TestEveryDiagramIsShownOnTheArchitecturePage(t *testing.T) {
	t.Parallel()
	for _, name := range diagramPictures(t) {
		if !strings.Contains(read(t, architecture), publishedPictures+name) {
			t.Errorf("docs/architecture.md does not link %s", name)
		}
	}
}

// Every picture a document or the start page shows is one of the website that a
// release takes, with a text.
func TestThePicturesOfTheDocumentsAreThoseOfTheWebsite(t *testing.T) {
	t.Parallel()
	taken := takenPictures(t)
	paths := []string{"../README.md", "../site/src/components/ControlRoom.astro"}
	for _, path := range filesBelow(t, ".") {
		if strings.HasSuffix(path, ".md") && !strings.HasPrefix(path, "study-1") {
			paths = append(paths, path)
		}
	}
	link := regexp.MustCompile(regexp.QuoteMeta(publishedPictures) + `([a-z0-9-]+\.png)|picture\('([a-z0-9-]+\.png)'`)
	image := regexp.MustCompile(`!\[([^\]]*)\]\(` + regexp.QuoteMeta(publishedPictures))
	links := 0
	for _, path := range paths {
		text := read(t, path)
		for _, m := range link.FindAllStringSubmatch(text, -1) {
			links++
			if name := m[1] + m[2]; !slices.Contains(taken, name) {
				t.Errorf("%s: %s is no picture of a page or a diagram", path, name)
			}
		}
		for _, m := range image.FindAllStringSubmatch(text, -1) {
			if len(m[1]) <= 20 {
				t.Errorf("%s: a picture with the text %q", path, m[1])
			}
		}
		if strings.Contains(text, "](images/") {
			t.Errorf("%s links a committed picture", path)
		}
	}
	if links < 20 {
		t.Fatalf("only %d links found", links)
	}
}
