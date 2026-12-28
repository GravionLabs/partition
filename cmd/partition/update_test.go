package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/update"
	"github.com/GravionLabs/partition/internal/update/testdata/updatetest"
)

// fakeBinary is a script that answers version as a partition of that version.
func fakeBinary(v string) string { return "#!/bin/sh\necho 'partition " + v + "'\n" }

type entry struct{ name, content string }

// targz is an archive of entries. It is not compressed: a built binary took
// most of the time of a test with the race detector.
func targz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	zw, err := gzip.NewWriterLevel(&b, gzip.NoCompression)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type fakeRelease struct {
	archive []byte
	sum     string // of the archive when empty
	noFiles bool
	body    string // the text of the release
	// signed makes the attestation of the archive; nil signs it as a release,
	// and an answer of nil leaves the release without one.
	signed func(s *updatetest.Sigstore, archive []byte) []byte
	// lost has the attestation listed, but the download of it fails.
	lost bool
}

// releaseServer serves releases as the API of GitHub does and points update at
// it and at a binary of the test, which it returns.
func releaseServer(t *testing.T, installed, latest string, releases map[string]fakeRelease) string {
	t.Helper()
	files := map[string][]byte{}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	sigstore := updatetest.New(t)
	oldSignature := signature
	t.Cleanup(func() { signature = oldSignature })
	signature = update.Signature{Trusted: sigstore}
	for v, r := range releases {
		name := "partition-" + v + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
		sum := r.sum
		if sum == "" {
			h := sha256.Sum256(r.archive)
			sum = hex.EncodeToString(h[:])
		}
		var assets []map[string]string
		if !r.noFiles {
			files[name] = r.archive
			files[name+".sha256"] = []byte(sum + "  " + name + "\n")
			names := []string{name, name + ".sha256"}
			sign := r.signed
			if sign == nil {
				sign = func(s *updatetest.Sigstore, archive []byte) []byte {
					return s.Attest(t, updatetest.Release(), archive)
				}
			}
			if attestation := sign(sigstore, r.archive); attestation != nil {
				bundles := "partition-" + v + ".sigstore.jsonl"
				names = append(names, bundles)
				if !r.lost {
					files[bundles] = attestation
				}
			}
			for _, n := range names {
				assets = append(assets, map[string]string{"name": n, "browser_download_url": server.URL + "/files/" + n})
			}
		}
		answer, err := json.Marshal(map[string]any{"tag_name": "v" + v, "assets": assets, "body": r.body})
		if err != nil {
			t.Fatal(err)
		}
		serve := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(answer) }
		mux.HandleFunc("/releases/tags/v"+v, serve)
		if v == latest {
			mux.HandleFunc("/releases/latest", serve)
		}
	}
	mux.HandleFunc("/files/{name}", func(w http.ResponseWriter, r *http.Request) {
		file, ok := files[r.PathValue("name")]
		if !ok {
			http.Error(w, "gone", http.StatusBadGateway)
			return
		}
		_, _ = w.Write(file)
	})

	path := filepath.Join(t.TempDir(), "partition")
	if err := os.WriteFile(path, []byte(fakeBinary(installed)), 0o755); err != nil {
		t.Fatal(err)
	}
	oldURL, oldExecutable, oldVersion := releasesURL, executable, version
	t.Cleanup(func() { releasesURL, executable, version = oldURL, oldExecutable, oldVersion })
	releasesURL, version = server.URL+"/releases", installed
	executable = func() (string, error) { return path, nil }
	// --back asks a database only when a test names one.
	t.Setenv(envDatabaseURL, "")
	return path
}

func good(t *testing.T, v string) fakeRelease {
	return fakeRelease{archive: targz(t, entry{"partition", fakeBinary(v)}, entry{"LICENSE", "l"})}
}

func updateRun(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"update"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// wantFiles checks the directory of the binary: the versions in it and no
// leftover file.
func wantFiles(t *testing.T, path string, want map[string]string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names, wantNames []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	for name, v := range want {
		wantNames = append(wantNames, name)
		got, err := os.ReadFile(filepath.Join(filepath.Dir(path), name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != fakeBinary(v) {
			t.Errorf("%s holds %q, want version %s", name, got, v)
		}
	}
	slices.Sort(wantNames)
	if !slices.Equal(names, wantNames) {
		t.Errorf("files = %v, want %v", names, wantNames)
	}
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateInstallsAndGoesBack(t *testing.T) {
	path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.1.0": good(t, "1.1.0")})

	code, out, errOut := updateRun()
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"partition 1.1.0 is installed", "still have the old version", "start it again"} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q has no %q", out, want)
		}
	}
	wantFiles(t, path, map[string]string{"partition": "1.1.0", "partition.previous": "1.0.0"})
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v", info.Mode())
	}

	version = "1.1.0"
	if code, again, _ := updateRun(); code != 0 || !strings.Contains(again, "installed already") {
		t.Errorf("same version again: %d %q", code, again)
	}
	wantFiles(t, path, map[string]string{"partition": "1.1.0", "partition.previous": "1.0.0"})

	code, out, errOut = updateRun("--back")
	if code != 0 || !strings.Contains(out, "partition 1.0.0 is back") || !strings.Contains(out, "still have the old version") {
		t.Fatalf("--back: %d %q %q", code, out, errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0", "partition.previous": "1.1.0"})

	// The kept version can do it too, when the installed one has no update.
	executable = func() (string, error) { return path + ".previous", nil }
	if code, _, errOut := updateRun("--back"); code != 0 {
		t.Fatalf("--back of the kept one: %s", errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.1.0", "partition.previous": "1.0.0"})
}

// running is a program that stays alive: it answers version as partition 1.0.0
// and else repeats each line it reads.
const running = `package main

import (
	"bufio"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("partition 1.0.0")
		return
	}
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		fmt.Println(in.Text())
	}
}
`

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateWhileTheOldBinaryRuns(t *testing.T) {
	path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.1.0": good(t, "1.1.0")})
	source := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(source, []byte(running), 0o600); err != nil {
		t.Fatal(err)
	}
	cached(t, path, "running\x00"+running, func(out string) { runBuild(t, out, source) })
	old := exec.Command(path)
	in, err := old.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := old.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = old.Process.Kill(); _ = old.Wait() })
	lines := bufio.NewReader(out)
	wantAlive := func(word string) {
		t.Helper()
		if _, err := io.WriteString(in, word+"\n"); err != nil {
			t.Fatalf("the old process is gone: %v", err)
		}
		if got, err := lines.ReadString('\n'); err != nil || got != word+"\n" {
			t.Fatalf("the old process answers %q, %v", got, err)
		}
	}
	wantAlive("before")

	if code, _, errOut := updateRun(); code != 0 {
		t.Fatal(errOut)
	}
	wantAlive("after")
	if got, err := exec.Command(path, "version").Output(); err != nil || string(got) != "partition 1.1.0\n" {
		t.Errorf("version = %q, %v", got, err)
	}
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateVersionAndCheck(t *testing.T) {
	releases := map[string]fakeRelease{"1.0.0": good(t, "1.0.0"), "1.1.0": good(t, "1.1.0"), "1.2.0-rc.1": good(t, "1.2.0-rc.1")}
	path := releaseServer(t, "1.0.0", "1.1.0", releases)

	code, out, errOut := updateRun("--check")
	if code != 0 || out != "installed: 1.0.0\nlatest release: 1.1.0\n" {
		t.Errorf("--check: %d %q %q", code, out, errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0"})

	if code, _, errOut := updateRun("--version", "v1.2.0-rc.1"); code != 0 {
		t.Fatalf("--version: %s", errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.2.0-rc.1", "partition.previous": "1.0.0"})
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateChangesNothing(t *testing.T) {
	ok := good(t, "1.1.0")
	tests := []struct {
		name      string
		installed string
		release   fakeRelease
		args      []string
		want      string
	}{
		{name: "wrong sum", release: fakeRelease{archive: ok.archive, sum: strings.Repeat("0", 64)}, want: "does not match its SHA-256 file"},
		{name: "missing archive", release: fakeRelease{noFiles: true}, want: "has no partition-1.1.0-"},
		{name: "path outside", release: fakeRelease{archive: targz(t, entry{"partition", fakeBinary("1.1.0")}, entry{"../evil", "x"})}, want: "outside the archive"},
		{name: "no binary", release: fakeRelease{archive: targz(t, entry{"LICENSE", "l"})}, want: "holds no partition"},
		{name: "no archive at all", release: fakeRelease{archive: []byte("text")}, want: "unexpected EOF"},
		{name: "other version", release: good(t, "9.9.9"), want: `names the version "9.9.9"`},
		{name: "does not run", release: fakeRelease{archive: targz(t, entry{"partition", "#!/bin/sh\nexit 1\n"})}, want: "does not run"},
		{name: "build of its own", installed: "dev", release: ok, want: "--force replaces it"},
		{name: "no such release", release: ok, args: []string{"--version", "7.0.0"}, want: "there is no release v7.0.0"},
		{name: "nothing to go back to", release: ok, args: []string{"--back"}, want: "there is no version before"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installed := tt.installed
			if installed == "" {
				installed = "1.0.0"
			}
			path := releaseServer(t, installed, "1.1.0", map[string]fakeRelease{"1.1.0": tt.release})
			code, _, errOut := updateRun(tt.args...)
			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("exit %d, stderr %q, want %q", code, errOut, tt.want)
			}
			wantFiles(t, path, map[string]string{"partition": installed})
		})
	}
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateForceReplacesABuildOfItsOwn(t *testing.T) {
	path := releaseServer(t, "dev", "1.1.0", map[string]fakeRelease{"1.1.0": good(t, "1.1.0")})
	if code, _, errOut := updateRun("--force"); code != 0 {
		t.Fatal(errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.1.0", "partition.previous": "dev"})
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateNamesABinaryItMayNotReplace(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write everywhere")
	}
	path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.1.0": good(t, "1.1.0")})
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	code, _, errOut := updateRun()
	if code != 1 || !strings.Contains(errOut, "cannot replace") || !strings.Contains(errOut, "partition") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0"})
}

func TestUpdateUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--back", "--check"}, {"--back", "--allow-unsigned"}, {"--back", "--version", "1.0.0"}, {"--version", "../x"}, {"extra"}} {
		if code, _, errOut := updateRun(args...); code != 2 || errOut == "" {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

// The command works on the archive scripts/release-archives.sh builds.
// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateInstallsAReleaseArchive(t *testing.T) {
	dir := releaseArchive(t, "9.8.7")
	archive, err := os.ReadFile(filepath.Join(dir, "partition-9.8.7-"+runtime.GOOS+"-"+runtime.GOARCH+".tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	path := releaseServer(t, "1.0.0", "9.8.7", map[string]fakeRelease{"9.8.7": {archive: archive}})
	if code, _, errOut := updateRun(); code != 0 {
		t.Fatal(errOut)
	}
	out, err := exec.Command(path, "version").Output()
	if err != nil || string(out) != "partition 9.8.7\n" {
		t.Errorf("version = %q, %v", out, err)
	}
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary and changes the current directory.
func TestUpdateBackAsksTheVersionBefore(t *testing.T) {
	path := releaseServer(t, "1.1.0", "1.1.0", nil)
	// The version before answers db pending with what it cannot run on.
	before := "#!/bin/sh\ncase $1 in\nversion) echo 'partition 1.0.0' ;;\n*) echo 'unknown store 13' ;;\nesac\n"
	if err := os.WriteFile(path+".previous", []byte(before), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv(envDatabaseURL, "postgres://unused")
	code, _, errOut := updateRun("--back")
	for _, want := range []string{"store 13", "nothing is changed", "backup.command of partition.yaml", "pg_restore"} {
		if code != 1 || !strings.Contains(errOut, want) {
			t.Errorf("exit %d, stderr %q, want %q", code, errOut, want)
		}
	}
	wantVersion(t, path, "1.1.0")

	if err := os.WriteFile(path+".previous", []byte(fakeBinary("1.0.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	// It does not answer as partition does: nothing is changed.
	if code, _, errOut := updateRun("--back"); code != 1 || !strings.Contains(errOut, "cannot tell") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	runs := "#!/bin/sh\n[ \"$1\" = version ] && echo 'partition 1.0.0'\nexit 0\n"
	if err := os.WriteFile(path+".previous", []byte(runs), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := updateRun("--back"); code != 0 || !strings.Contains(out, "partition 1.0.0 is back") {
		t.Errorf("exit %d, %q %q", code, out, errOut)
	}
	wantVersion(t, path, "1.0.0")
}

func withdrawn(t *testing.T, v, reason string) fakeRelease {
	r := good(t, v)
	r.body = update.WithdrawnMark + "\nText.\n\nReason:\n\n```\n" + reason + "\n```\n\n" + update.WithdrawnEnd + "\n"
	return r
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateRefusesAWithdrawnRelease(t *testing.T) {
	path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{
		"1.0.0": good(t, "1.0.0"), "1.1.0": withdrawn(t, "1.1.0", "rows \x1b[2Jget lost"),
	})
	for _, args := range [][]string{{}, {"--version", "1.1.0"}, {"--version", "1.1.0", "--force"},
		{"--version", "1.1.0", "--restart", "no.pid"}} {
		code, _, errOut := updateRun(args...)
		if code != 1 || !strings.Contains(errOut, "v1.1.0 is withdrawn") || !strings.Contains(errOut, `rows \u{001B}[2Jget lost`) {
			t.Errorf("%q: %d %q", args, code, errOut)
		}
	}
	code, out, _ := updateRun("--check")
	if code != 0 || !strings.Contains(out, "1.1.0 is withdrawn: rows") || strings.ContainsRune(out, '\x1b') {
		t.Errorf("--check: %d %q", code, out)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0"})
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateSaysThatTheInstalledVersionIsWithdrawn(t *testing.T) {
	// A newer release is there.
	releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.0.0": withdrawn(t, "1.0.0", "broken"), "1.1.0": good(t, "1.1.0")})
	for _, args := range [][]string{{"--check"}, {}} {
		if code, out, errOut := updateRun(args...); code != 0 || !strings.Contains(out, "installed 1.0.0 is withdrawn: broken") {
			t.Errorf("%q: %d %q %q", args, code, out, errOut)
		}
	}
	// None is newer.
	releaseServer(t, "1.0.0", "1.0.0", map[string]fakeRelease{"1.0.0": withdrawn(t, "1.0.0", "broken")})
	if code, out, _ := updateRun("--check"); code != 0 || !strings.Contains(out, "installed 1.0.0 is withdrawn: broken") {
		t.Errorf("--check: %d %q", code, out)
	}
	if code, out, errOut := updateRun(); code != 1 || !strings.Contains(out, "installed 1.0.0 is withdrawn") || !strings.Contains(errOut, "withdrawn") {
		t.Errorf("update: %d %q %q", code, out, errOut)
	}
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateGoesOnWhenTheInstalledVersionCannotBeRead(t *testing.T) {
	path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.1.0": good(t, "1.1.0")})
	for _, args := range [][]string{{"--check"}, {}} {
		code, out, errOut := updateRun(args...)
		if code != 0 || !strings.Contains(out, "Whether the installed 1.0.0 is withdrawn cannot be read") {
			t.Errorf("%q: %d %q %q", args, code, out, errOut)
		}
	}
	wantFiles(t, path, map[string]string{"partition": "1.1.0", "partition.previous": "1.0.0"})
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateGoesToNoOlderVersionByItself(t *testing.T) {
	path := releaseServer(t, "1.1.0", "1.0.0", map[string]fakeRelease{"1.0.0": good(t, "1.0.0")})
	for _, args := range [][]string{{}, {"--force"}, {"--restart", "no.pid"}} {
		code, _, errOut := updateRun(args...)
		if code != 1 || !strings.Contains(errOut, "older than the installed 1.1.0") ||
			!strings.Contains(errOut, "partition update --back") || !strings.Contains(errOut, "partition update --version 1.0.0") {
			t.Errorf("%q: %d %q", args, code, errOut)
		}
	}
	wantFiles(t, path, map[string]string{"partition": "1.1.0"})
	if code, _, errOut := updateRun("--version", "1.0.0"); code != 0 {
		t.Fatalf("--version: %s", errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0", "partition.previous": "1.1.0"})
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateRefusesAWrongSignature(t *testing.T) {
	claims := func(change func(*updatetest.Claims)) func(*updatetest.Sigstore, []byte) []byte {
		return func(s *updatetest.Sigstore, archive []byte) []byte {
			c := updatetest.Release()
			change(&c)
			return s.Attest(t, c, archive)
		}
	}
	const wrong = "does not hold, so nothing is installed"
	for _, tt := range []struct {
		name   string
		signed func(*updatetest.Sigstore, []byte) []byte
		lost   bool
		want   string
	}{
		{name: "another repository", signed: claims(func(c *updatetest.Claims) { c.Repository = "https://github.com/someone/partition" }), want: wrong},
		{name: "another workflow", signed: claims(func(c *updatetest.Claims) { c.Workflow = ".github/workflows/candidate.yml" }), want: wrong},
		{name: "another branch", signed: claims(func(c *updatetest.Claims) { c.Ref = "refs/heads/release/next" }), want: wrong},
		{name: "another file", signed: func(s *updatetest.Sigstore, _ []byte) []byte {
			return s.Attest(t, updatetest.Release(), []byte("another"))
		}, want: wrong},
		{name: "none", signed: func(*updatetest.Sigstore, []byte) []byte { return nil }, want: "has no signature"},
		{name: "cannot be read", lost: true, want: "cannot be checked, so nothing is installed: downloading partition-1.1.0.sigstore.jsonl: the server answered 502"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			release := good(t, "1.1.0")
			release.signed, release.lost = tt.signed, tt.lost
			path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.1.0": release})
			// The flag is for releases from before the signature only.
			for _, args := range [][]string{{}, {"--force", "--allow-unsigned"}} {
				code, _, errOut := updateRun(args...)
				if code != 1 || !strings.Contains(errOut, tt.want) {
					t.Errorf("%q: exit %d, stderr %q, want %q", args, code, errOut, tt.want)
				}
			}
			wantFiles(t, path, map[string]string{"partition": "1.0.0"})
		})
	}
}

// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateToAReleaseFromBeforeTheSignature(t *testing.T) {
	old := good(t, "0.16.0")
	old.signed = func(*updatetest.Sigstore, []byte) []byte { return nil }
	path := releaseServer(t, "1.0.0", "1.0.0", map[string]fakeRelease{"0.16.0": old})

	code, _, errOut := updateRun("--version", "0.16.0", "--force")
	if code != 1 || !strings.Contains(errOut, "--allow-unsigned") {
		t.Errorf("without the flag: %d %q", code, errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0"})
	if code, _, errOut := updateRun("--version", "0.16.0", "--allow-unsigned"); code != 0 {
		t.Fatal(errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "0.16.0", "partition.previous": "1.0.0"})
}

// The way back needs no server and no signature.
// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestUpdateBackWithoutANetwork(t *testing.T) {
	path := releaseServer(t, "1.1.0", "1.1.0", nil)
	releasesURL = "http://127.0.0.1:1/releases"
	signature = update.Signature{}
	if err := os.WriteFile(path+".previous", []byte(fakeBinary("1.0.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := updateRun("--back"); code != 0 {
		t.Fatal(errOut)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0", "partition.previous": "1.1.0"})
}
