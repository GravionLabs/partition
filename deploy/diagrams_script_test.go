package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// diagramsScript is diagrams.sh in a tree of its own, with a curl, a sha256sum
// and a node that only pretend. The sum is right unless STUB_SUM says no, and a
// check without a file is refused, as the sha256sum of macOS does. The check of the diagrams finds an error when STUB_LINT does.
func diagramsScript(t *testing.T, env ...string) (root, target, out string, err error) {
	t.Helper()
	for _, name := range []string{"bash", "tar"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s is not installed", name)
		}
	}
	root, target = t.TempDir(), t.TempDir()
	s := &screenshotsScript{t: t, root: root}
	s.write("scripts/diagrams.sh", readFile(t, "../scripts/diagrams.sh"))
	s.write("docs/diagrams/parts.uml.yaml", "kind: component-diagram\n")
	s.write("archive/package/file", "x")
	if out, err := exec.Command("tar", "-czf", filepath.Join(root, "package.tgz"), "-C", filepath.Join(root, "archive"), "package").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	s.write("bin/curl", `#!/bin/sh
while [ "$1" != --output ]; do shift; done
cp "$STUB/package.tgz" "$2"
echo "$3" >>"$STUB/addresses"
`)
	s.write("bin/sha256sum", `#!/bin/sh
for file; do :; done
case $file in -*?) echo "usage: sha256sum [-bctwz] [files ...]" >&2; exit 1 ;; esac
cat >/dev/null
[ "$STUB_SUM" != wrong ]
`)
	s.write("bin/node", `#!/bin/sh
shift
echo "$*" | sed "s#$STUB/##g; s#/[^ ]*/pictures#PICTURES#" >>"$STUB/calls"
[ "$1" != lint ] || { [ "$STUB_LINT" != error ]; exit; }
while [ "$1" != --theme ]; do shift; done
echo new >"$4/diagram-parts-$2.png"
`)
	if err := os.WriteFile(filepath.Join(target, "board-light.png"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", filepath.Join(root, "scripts/diagrams.sh"))
	cmd.Env = append(append(os.Environ(), "PATH="+filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"STUB="+root, "STUB_SUM=", "STUB_LINT=", "PARTITION_SCREENSHOTS_DIR="+target), env...)
	output, err := cmd.CombinedOutput()
	return root, target, string(output), err
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestDiagramsAreDrawnLightAndDark(t *testing.T) {
	root, target, out, err := diagramsScript(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := names(t, target); !slices.Equal(got, []string{"board-light.png", "diagram-parts-dark.png", "diagram-parts-light.png"}) {
		t.Errorf("pictures: %v", got)
	}
	want := "lint docs/diagrams/parts.uml.yaml\n"
	for _, theme := range []string{"light", "dark"} {
		want += "export docs/diagrams/parts.uml.yaml --to png --theme " + theme + " --out-dir PICTURES --name diagram-{name}-{theme}\n"
	}
	if got := readFile(t, filepath.Join(root, "calls")); got != want {
		t.Errorf("the tool was run with\n%s\nnot\n%s", got, want)
	}
	// The tool is one version of a release on GitHub.
	if got := readFile(t, filepath.Join(root, "addresses")); !strings.HasPrefix(got, "https://github.com/") ||
		!strings.Contains(got, "/releases/download/v0.3.0/") {
		t.Errorf("downloaded %s", got)
	}
}

// Nothing runs from an archive with another sum, and no picture is written for
// a diagram with an error.
func TestDiagramsAreNotDrawnAfterAFailure(t *testing.T) {
	root, target, out, err := diagramsScript(t, "STUB_SUM=wrong")
	if err == nil || !strings.Contains(out, "does not have the SHA-256") {
		t.Errorf("a wrong sum: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(root, "calls")); !os.IsNotExist(err) {
		t.Errorf("a wrong sum: node ran: %v", err)
	}
	if got := names(t, target); !slices.Equal(got, []string{"board-light.png"}) {
		t.Errorf("a wrong sum: %v", got)
	}

	_, target, out, err = diagramsScript(t, "STUB_LINT=error")
	if err == nil {
		t.Errorf("a lint error succeeded:\n%s", out)
	}
	if got := names(t, target); !slices.Equal(got, []string{"board-light.png"}) {
		t.Errorf("a lint error: %v", got)
	}
}
