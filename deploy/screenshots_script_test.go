package deploy

import (
	"bufio"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/turn"
)

// pageNames are the names screenshots.sh takes as arguments.
func pageNames() []string {
	var names []string
	for _, p := range picturePages() {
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
	if got := files(t); len(got) != 4*len(picturePages()) || !slices.Equal(got, files(t, pageNames()...)) {
		t.Errorf("%d pictures of all pages: %v", len(got), got)
	}
	if _, err := picturesOf([]string{"board", "board-narrow"}); err == nil {
		t.Error("board-narrow is no page")
	}
}

// pageFiles are the files of the pages of the web app.
func pageFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("page_*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no file of a page: %v", err)
	}
	return files
}

// A new page is a file of its own: screenshots.sh takes it without a change of
// a list, and no page is declared anywhere else.
func TestANewPageIsAFileOfItsOwn(t *testing.T) {
	declared := 0
	for _, file := range pageFiles(t) {
		declared += len(pictureLine.FindAllString(readFile(t, file), -1))
	}
	if declared != len(picturePages()) {
		t.Errorf("%d pictures in the files page_*_test.go, %d pictures in all", declared, len(picturePages()))
	}

	s := newScreenshotsScript(t)
	s.write("deploy/page_new_test.go", "\t\t\t{\"new-page\", \"/new\", newData},\n")
	if out, err := s.run("0", "new-page", "board"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := s.contents()["new-page-light.png"]; got != "new\n" {
		t.Errorf("new-page-light.png = %q", got)
	}
}

// pictureLine is the line screenshots.sh reads the name of a picture from.
var pictureLine = regexp.MustCompile(`(?m)^\t+\{"[a-z-]+", "/`)

// stubGo starts the go of a screenshotsScript: the turn is taken by the real
// program of the repository.
const stubGo = `#!/bin/sh
if [ "$1" = run ]; then exec "$REAL_GO" -C "$REAL_REPO" "$@"; fi
`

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
	// The script reads the names of the pages from their files.
	for _, file := range pageFiles(t) {
		s.write("deploy/"+file, readFile(t, file))
	}
	s.write("scripts/demo.sh", "touch \"$STUB/called\" \"$STUB/demo\"\nprintf 'Address: https://localhost:1\\nUser: u\\nPassword: p\\n'\n")
	s.write("scripts/diagrams.sh", `touch "$STUB/diagrams"
echo new >"$PARTITION_SCREENSHOTS_DIR/diagram-parts-light.png"
exit "${STUB_DIAGRAMS_EXIT:-0}"
`)
	s.write("bin/docker", "#!/bin/sh\ntouch \"$STUB/called\"\n")
	// The test of the pictures: one file a page, then the answer of STUB_EXIT.
	s.write("bin/go", stubGo+`touch "$STUB/called"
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
	out, err := s.command(exit, args...).CombinedOutput()
	return string(out), err
}

func (s *screenshotsScript) command(exit string, args ...string) *exec.Cmd {
	s.t.Helper()
	real, err := exec.LookPath("go")
	if err != nil {
		s.t.Fatal(err)
	}
	repo, err := filepath.Abs("..")
	if err != nil {
		s.t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{filepath.Join(s.root, "scripts/screenshots.sh")}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(s.root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"STUB="+s.root, "STUB_EXIT="+exit, "PARTITION_CHROME=chrome", "PARTITION_DEMO_IMAGE=image",
		"PARTITION_SCREENSHOTS_PROJECT=stub", "PARTITION_SCREENSHOTS_DIR="+s.target,
		// Pages of the caller must not reach the pictures.
		"PARTITION_PICTURES_PAGES=settings",
		// A turn of its own: that of the machine may be held by the caller.
		"PARTITION_TURN_FILE="+filepath.Join(s.root, "turn"), "PARTITION_TURN_HELD=",
		"REAL_GO="+real, "REAL_REPO="+repo)
	return cmd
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

// screenshots.sh waits for a heavy test that runs, and starts nothing before.
func TestScreenshotsWaitsForItsTurn(t *testing.T) {
	s := newScreenshotsScript(t)
	lock := filepath.Join(s.root, "turn")
	first := startHolder(t, lock)
	await(t, first.lines, "has the turn")

	cmd := s.command("0", "board")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	lines, ended := make(chan string, 100), make(chan error, 1)
	go func() {
		for scanner := bufio.NewScanner(stderr); scanner.Scan(); {
			lines <- scanner.Text()
		}
		ended <- cmd.Wait()
	}()
	if line := await(t, lines, "waiting for the turn"); !strings.Contains(line, "held by TestHoldsTheTurn") {
		t.Errorf("%q does not name the holder", line)
	}
	if _, err := os.Stat(filepath.Join(s.root, "demo")); !os.IsNotExist(err) {
		t.Errorf("the demo started beside the holder: %v", err)
	}
	first.stdin.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Minute):
		t.Fatal("the script did not take its turn")
	}
	if got := s.contents()["board-light.png"]; got != "new\n" {
		t.Errorf("board-light.png = %q", got)
	}
	// The script made the file of the turn for others and freed it at its end.
	heavy := startHolder(t, lock)
	await(t, heavy.lines, "has the turn")

	if want := `${PARTITION_TURN_FILE:-` + turn.Path() + `}`; os.Getenv("PARTITION_TURN_FILE") == "" &&
		!strings.Contains(readFile(t, "../scripts/screenshots.sh"), want) {
		t.Errorf("screenshots.sh lacks %s", want)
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
printf 'Address: https://localhost:1\nUser: u\nPassword: p\n'
`)
			s.write("bin/go", stubGo+"echo 'the page shows an error'\nexit 1\n")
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

// A failed run prints the logs of its demo before it removes it, without a
// secret, and ends with what failed; its status is that of the failure. A run
// that succeeds prints none.
func TestScreenshotsPrintsTheLogsOfAFailedRun(t *testing.T) {
	secret := strings.Repeat("0a1b2c3d", 6)
	// demo stands for a demo.sh whose logs end with the status.
	demo := func(logs string) string {
		return `case "${1:-}" in
logs)
	echo "logs $*" >>"$STUB/calls"
	cat <<'END'
dispatcher-1  | level=ERROR msg=first-line-of-the-log
postgres-1    | STATEMENT: CREATE ROLE keycloak LOGIN PASSWORD 'word-one'
postgres-1    | ` + secret + `
keycloak-1    | redirect https://user:word-two@localhost/cb?code=word-three&state=word-four failed
keycloak-1    | "access_token":"word-five" Authorization: Bearer word-six
keycloak-1    | eyJhbGciOiJ9.eyJzdWIiOiJ9.word-seven client_secret=word-eight
END
	exit ` + logs + ` ;;
down) echo down >>"$STUB/calls"; exit 0 ;;
esac
printf 'Address: https://localhost:1\nUser: u\nPassword: p\n'
`
	}
	run := func(t *testing.T, logs, test string) (string, int, string) {
		t.Helper()
		s := newScreenshotsScript(t)
		s.write("scripts/demo.sh", demo(logs))
		s.write("bin/go", stubGo+`for page in ${PARTITION_PICTURES_PAGES:-all}; do echo new >"$PARTITION_PICTURES_DIR/$page-light.png"; done
echo 'the page shows an error'
exit `+test+"\n")
		cmd := s.command("0", "board")
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode(), readFile(t, filepath.Join(s.root, "calls"))
	}
	const calls = "logs logs --no-color --timestamps --tail 200\ndown\n"

	out, status, called := run(t, "0", "3")
	if status != 3 || called != calls {
		t.Errorf("status %d, calls %q", status, called)
	}
	if !strings.Contains(out, "first-line-of-the-log") || !strings.HasSuffix(out, "\nthe page shows an error\n") {
		t.Errorf("got %s", out)
	}
	if strings.Contains(out, secret) || strings.Contains(out, "word-") {
		t.Errorf("a secret: %s", out)
	}

	out, status, called = run(t, "7", "3")
	if status != 3 || called != calls || !strings.Contains(out, "could not read the logs of the demo\n") ||
		!strings.HasSuffix(out, "\nthe page shows an error\n") {
		t.Errorf("unreadable logs: status %d, calls %q\n%s", status, called, out)
	}

	out, status, called = run(t, "0", "0")
	if status != 0 || called != "down\n" || strings.Contains(out, "first-line-of-the-log") {
		t.Errorf("a run that succeeds: status %d, calls %q\n%s", status, called, out)
	}
}

// A demo that does not start has its logs printed too, and its error last.
func TestScreenshotsEndsWithWhyTheDemoDidNotStart(t *testing.T) {
	s := newScreenshotsScript(t)
	s.write("scripts/demo.sh", `case "${1:-}" in
logs) echo "the log" ;;
down) ;;
*) echo "the proxy is unhealthy" >&2; exit 4 ;;
esac
`)
	cmd := s.command("0", "board")
	out, _ := cmd.CombinedOutput()
	if status := cmd.ProcessState.ExitCode(); status != 4 || !strings.HasSuffix(string(out), "the log\nthe proxy is unhealthy\n") {
		t.Errorf("status %d\n%s", status, out)
	}
}

// Without a page the diagrams are drawn into the same folder as the pages; with
// names only those pages are taken. Diagrams that fail leave the folder as it was.
func TestScreenshotsDrawsTheDiagramsWithoutAPage(t *testing.T) {
	s := newScreenshotsScript(t)
	if out, err := s.run("0"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := s.contents(); got["diagram-parts-light.png"] != "new\n" || got["all-light.png"] != "new\n" {
		t.Errorf("without a name: %q", got)
	}

	s = newScreenshotsScript(t)
	if out, err := s.run("0", "board"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(s.root, "diagrams")); !os.IsNotExist(err) {
		t.Errorf("a named page drew the diagrams: %v", err)
	}

	s = newScreenshotsScript(t)
	before := s.contents()
	cmd := s.command("0")
	cmd.Env = append(cmd.Env, "STUB_DIAGRAMS_EXIT=5")
	out, _ := cmd.CombinedOutput()
	if status := cmd.ProcessState.ExitCode(); status != 5 {
		t.Errorf("status %d\n%s", status, out)
	}
	if got := s.contents(); !maps.Equal(got, before) {
		t.Errorf("after failed diagrams: %q", got)
	}
}
