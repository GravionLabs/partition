package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/web"
)

func TestReleaseArchiveHoldsTheVersionedBinary(t *testing.T) {
	dir := t.TempDir()
	build := exec.Command("../../scripts/release-archives.sh", "9.8.7", dir)
	build.Env = append(os.Environ(), "PARTITION_RELEASE_PLATFORMS="+runtime.GOOS+"/"+runtime.GOARCH, "PARTITION_RELEASE_WITHOUT_APP=1")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("release-archives.sh: %v\n%s", err, out)
	}

	name := "partition-9.8.7-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	got, err := os.ReadFile(filepath.Join(dir, name+".sha256"))
	if err != nil {
		t.Fatal(err)
	}
	if want := hex.EncodeToString(sum[:]) + "  " + name + "\n"; string(got) != want {
		t.Errorf("SHA-256 file = %q, want %q", got, want)
	}

	unpacked := t.TempDir()
	files := unpack(t, filepath.Join(dir, name), unpacked)
	if want := []string{"LICENSE", "README.md", "partition"}; !slices.Equal(files, want) {
		t.Errorf("archive holds %v, want %v", files, want)
	}
	out, err := exec.Command(filepath.Join(unpacked, "partition"), "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "partition 9.8.7\n" {
		t.Errorf("partition version = %q", out)
	}
	// The release workflow looks for the same name in the binary.
	binary, err := os.ReadFile(filepath.Join(unpacked, "partition"))
	if err != nil {
		t.Fatal(err)
	}
	if got := bytes.Contains(binary, []byte("static/app/index.html")); got != web.Built() {
		t.Errorf("the binary names the web app: %v, want %v", got, web.Built())
	}
}

func TestReleaseArchivesNeedTheWebApp(t *testing.T) {
	if web.Built() {
		t.Skip("the web app is built")
	}
	dir := t.TempDir()
	build := exec.Command("../../scripts/release-archives.sh", "9.8.7", dir)
	build.Env = append(os.Environ(), "PARTITION_RELEASE_WITHOUT_APP=")
	out, err := build.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "the web app is not built") {
		t.Errorf("release-archives.sh without the app: %v\n%s", err, out)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("it left %d files", len(files))
	}
}

// unpack writes the files of a tar.gz into dir and returns their names, sorted.
func unpack(t *testing.T, archive, dir string) []string {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for r := tar.NewReader(zr); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(h.Name)), content, os.FileMode(h.Mode)); err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
	slices.Sort(names)
	return names
}
