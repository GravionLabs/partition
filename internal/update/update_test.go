package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/update/testdata/updatetest"
)

func TestParseVersion(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"1.2.3": "1.2.3", "v1.2.3-rc.1": "1.2.3-rc.1"} {
		if got, err := ParseVersion(in); err != nil || got != want {
			t.Errorf("ParseVersion(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "1.2", "latest", "1.2.3/../x", "study-1"} {
		if _, err := ParseVersion(in); err == nil {
			t.Errorf("ParseVersion(%q) passes", in)
		}
	}
}

// installed is a binary 1.0.0 with a version 0.9.0 kept beside it, and a
// server with a release 1.1.0.
func installed(t *testing.T) (*Updater, Release) {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	content := script("1.1.0")
	if err := tw.WriteHeader(&tar.Header{Name: "partition", Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	archive := b.Bytes()
	sum := sha256.Sum256(archive)
	const name, bundles = "partition-1.1.0-os-arch.tar.gz", "partition-1.1.0.sigstore.jsonl"
	sigstore := updatetest.New(t)
	attestation := sigstore.Attest(t, updatetest.Release(), archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/"+name {
			_, _ = w.Write(archive)
			return
		}
		if r.URL.Path == "/"+bundles {
			_, _ = w.Write(attestation)
			return
		}
		_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  " + name + "\n"))
	}))
	t.Cleanup(server.Close)

	path := filepath.Join(t.TempDir(), "partition")
	for file, v := range map[string]string{path: "1.0.0", path + previousSuffix: "0.9.0"} {
		if err := os.WriteFile(file, []byte(script(v)), mode); err != nil {
			t.Fatal(err)
		}
	}
	u := &Updater{Path: path, Installed: "1.0.0", OS: "os", Arch: "arch", Signature: Signature{Trusted: sigstore}}
	release := Release{Version: "1.1.0", assets: map[string]string{
		name: server.URL + "/" + name, name + ".sha256": server.URL + "/" + name + ".sha256",
		bundles: server.URL + "/" + bundles,
	}}
	return u, release
}

// script is a binary that answers version as a partition of that version.
func script(v string) string { return "#!/bin/sh\necho 'partition " + v + "'\n" }

// wantUnchanged checks that the directory is as installed made it, apart from
// the entries named in also.
func wantUnchanged(t *testing.T, path string, also ...string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := append([]string{"partition"}, also...)
	files := map[string]string{path: "1.0.0"}
	if len(also) == 0 {
		want = append(want, "partition.previous")
		files[path+previousSuffix] = "0.9.0"
	}
	if !slices.Equal(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}
	for file, v := range files {
		if got, err := os.ReadFile(file); err != nil || string(got) != script(v) {
			t.Errorf("%s holds %q (%v), want version %s", file, got, err, v)
		}
	}
}

func TestInstallTooBigChangesNothing(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*Updater){
		"archive": func(u *Updater) { u.maxArchive = 10 },
		"binary":  func(u *Updater) { u.maxBinary = 10 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u, release := installed(t)
			set(u)
			_, err := u.Install(context.Background(), release, false)
			if err == nil || !strings.Contains(err.Error(), "too big") {
				t.Errorf("err = %v", err)
			}
			wantUnchanged(t, u.Path)
		})
	}
}

// As for a binary of another owner in a sticky directory: files can be made
// beside it, but the rename onto it is refused.
func TestInstallRefusedRenameChangesNothing(t *testing.T) {
	t.Parallel()
	u, release := installed(t)
	path, err := resolve(u.Path)
	if err != nil {
		t.Fatal(err)
	}
	u.rename = func(from, to string) error {
		if to == path {
			return fs.ErrPermission
		}
		return os.Rename(from, to)
	}
	_, err = u.Install(context.Background(), release, false)
	if !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), "cannot replace") {
		t.Errorf("err = %v", err)
	}
	wantUnchanged(t, u.Path)
}

func TestInstallThatCannotKeepChangesNothing(t *testing.T) {
	t.Parallel()
	u, release := installed(t)
	previous := u.Path + previousSuffix
	// No file can be renamed onto a directory.
	if err := errors.Join(os.Remove(previous), os.Mkdir(previous, mode)); err != nil {
		t.Fatal(err)
	}
	_, err := u.Install(context.Background(), release, false)
	if err == nil || !strings.Contains(err.Error(), "keeping the binary before") {
		t.Errorf("err = %v", err)
	}
	wantUnchanged(t, u.Path, "partition.previous")
}

// A release from before the first signed one has no signature.
func TestInstallBeforeSigning(t *testing.T) {
	t.Parallel()
	u, release := installed(t)
	release.Version = "0.16.0"
	// Without the flag nothing is fetched.
	_, err := u.Install(context.Background(), release, false)
	if err == nil || !strings.Contains(err.Error(), "--allow-unsigned") {
		t.Errorf("err = %v", err)
	}
	wantUnchanged(t, u.Path)
}

func TestBeforeSigning(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]bool{
		"0.16.0": true, "0.16.9-rc.1": true, "0.17.0-rc.1": false, "0.17.0": false, "1.0.0": false,
	} {
		if got := beforeSigning(version); got != want {
			t.Errorf("beforeSigning(%s) = %v", version, got)
		}
	}
}

// Linux does not run a file that is open for writing; elsewhere this passes at
// once.
func TestVersionOfWaitsForABusyBinary(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "partition")
	if err := os.WriteFile(path, []byte(script("1.0.0")), mode); err != nil {
		t.Fatal(err)
	}
	writer, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	time.AfterFunc(100*time.Millisecond, func() { closed <- writer.Close() })
	if got, err := versionOf(context.Background(), path); err != nil || got != "1.0.0" {
		t.Errorf("versionOf = %q, %v", got, err)
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
}
