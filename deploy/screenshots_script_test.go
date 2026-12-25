package deploy

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pageNames are the names screenshots.sh takes as arguments.
func pageNames() []string {
	var names []string
	for _, p := range picturePages {
		names = append(names, p.name)
	}
	return names
}

// files lists the pictures of the named pages by their file names.
func files(t *testing.T, names ...string) []string {
	t.Helper()
	pictures, err := picturesOf(names)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range pictures {
		out = append(out, p.file)
	}
	slices.Sort(out)
	return out
}

func TestPicturesOfNamedPages(t *testing.T) {
	// A page has four pictures, also when it is named twice.
	want := []string{"board-dark.png", "board-light.png", "board-narrow-dark.png", "board-narrow-light.png",
		"settings-dark.png", "settings-light.png", "settings-narrow-dark.png", "settings-narrow-light.png"}
	if got := files(t, "settings", "board", "board"); !slices.Equal(got, want) {
		t.Errorf("settings and board: %v", got)
	}
	// Without a name all of them.
	if got := files(t); len(got) != 4*len(picturePages) || !slices.Equal(got, files(t, pageNames()...)) {
		t.Errorf("%d pictures of all pages: %v", len(got), got)
	}
	if _, err := picturesOf([]string{"board", "board-narrow"}); err == nil {
		t.Error("board-narrow is no page")
	}
}

// screenshotsScript is screenshots.sh in a tree of its own, with a docker, a go
// and a demo.sh that only pretend.
type screenshotsScript struct {
	t            *testing.T
	root, target string
}

func newScreenshotsScript(t *testing.T) *screenshotsScript {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	s := &screenshotsScript{t: t, root: t.TempDir(), target: t.TempDir()}
	s.write("scripts/screenshots.sh", readFile(t, "../scripts/screenshots.sh"))
	s.write("scripts/demo.sh", "touch \"$STUB/called\"\nprintf 'Address: https://localhost:1\\nUser: u\\nPassword: p\\n'\n")
	s.write("bin/docker", "#!/bin/sh\ntouch \"$STUB/called\"\n")
	// The test of the pictures: one file a page, then the answer of STUB_EXIT.
	s.write("bin/go", `#!/bin/sh
touch "$STUB/called"
printf '%s' "$PARTITION_PICTURES_PAGES" >"$STUB/pages"
printf '%s|%s' "$PARTITION_DEMO_CLOCK" "$PARTITION_PICTURES_CLOCK" >"$STUB/clock"
for page in ${PARTITION_PICTURES_PAGES:-all}; do echo new >"$PARTITION_PICTURES_DIR/$page-light.png"; done
exit "${STUB_EXIT:-0}"
`)
	for _, name := range []string{"board-light.png", "items-light.png", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(s.target, name), []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *screenshotsScript) write(name, text string) {
	s.t.Helper()
	path := filepath.Join(s.root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

func (s *screenshotsScript) run(exit string, args ...string) (string, error) {
	cmd := exec.Command("bash", append([]string{filepath.Join(s.root, "scripts/screenshots.sh")}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(s.root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"STUB="+s.root, "STUB_EXIT="+exit, "PARTITION_CHROME=chrome", "PARTITION_DEMO_IMAGE=image",
		"PARTITION_SCREENSHOTS_PROJECT=stub", "PARTITION_SCREENSHOTS_DIR="+s.target,
		// Pages of the caller must not reach the pictures.
		"PARTITION_PICTURES_PAGES=settings")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (s *screenshotsScript) contents() map[string]string {
	s.t.Helper()
	entries, err := os.ReadDir(s.target)
	if err != nil {
		s.t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		out[e.Name()] = readFile(s.t, filepath.Join(s.target, e.Name()))
	}
	return out
}

func TestScreenshotsRefusesAnUnknownPage(t *testing.T) {
	list := "the pages are: " + strings.Join(pageNames(), " ") + "\n"
	for _, args := range [][]string{{"boards"}, {"board", "board-narrow"}, {""}, {"board items"}, {"*"}, {"--help"}} {
		s := newScreenshotsScript(t)
		out, err := s.run("0", args...)
		if err == nil || !strings.HasSuffix(out, list) {
			t.Errorf("%q: %v\n%s", args, err, out)
		}
		// Neither Docker nor the demo nor Go was asked.
		if _, err := os.Stat(filepath.Join(s.root, "called")); !os.IsNotExist(err) {
			t.Errorf("%q: something started: %v", args, err)
		}
	}
}

func TestScreenshotsWritesOnlyTheNamedPages(t *testing.T) {
	old := map[string]string{"board-light.png": "old\n", "items-light.png": "old\n", "notes.txt": "old\n"}

	s := newScreenshotsScript(t)
	if out, err := s.run("0", "board", "settings"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(s.root, "pages")); got != "board settings" {
		t.Errorf("pages taken: %q", got)
	}
	// The demo and the pages get the same fixed clock.
	if got := readFile(t, filepath.Join(s.root, "clock")); got != "2026-01-15T14:00:00Z|2026-01-15T14:00:00Z" {
		t.Errorf("clock: %q", got)
	}
	want := maps.Clone(old)
	want["board-light.png"], want["settings-light.png"] = "new\n", "new\n"
	if got := s.contents(); !maps.Equal(got, want) {
		t.Errorf("after a run: %q", got)
	}

	s = newScreenshotsScript(t)
	if out, err := s.run("0"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(s.root, "pages")); got != "" {
		t.Errorf("without a name: %q", got)
	}

	// A run that fails with some pictures taken writes none.
	s = newScreenshotsScript(t)
	if out, err := s.run("1", "board", "settings"); err == nil {
		t.Errorf("a failed run succeeded:\n%s", out)
	}
	if got := s.contents(); !maps.Equal(got, old) {
		t.Errorf("after a failed run: %q", got)
	}
}

// The release workflow quotes the end of the output, so the removal of the demo
// does not come after the cause, unless it fails itself.
func TestScreenshotsEndsWithTheCause(t *testing.T) {
	for name, c := range map[string]struct {
		down  string
		shown bool
	}{
		"removed":     {"0", false},
		"not removed": {"1", true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newScreenshotsScript(t)
			s.write("scripts/demo.sh", `if [ "$1" = down ]; then
	i=0
	while [ $i -lt 52 ]; do echo "Container $i Removed" >&2; i=$((i + 1)); done
	exit `+c.down+`
fi
printf 'Address: https://localhost:1\\nUser: u\\nPassword: p\\n'
`)
			s.write("bin/go", "#!/bin/sh\necho 'the page shows an error'\nexit 1\n")
			out, err := s.run("0", "board")
			if err == nil {
				t.Fatalf("a failed run succeeded:\n%s", out)
			}
			if c.shown {
				if !strings.Contains(out, "Container 51 Removed\nscreenshots: could not remove the project stub\n") {
					t.Errorf("the failed removal is not shown:\n%s", out)
				}
			} else if !strings.HasSuffix(out, "the page shows an error\n") {
				t.Errorf("the cause is not at the end:\n%s", out)
			}
		})
	}
}
