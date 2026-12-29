package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"

	"github.com/GravionLabs/partition/internal/store/storetest"
)

// builds are the binaries of this test binary, each built once.
var builds struct {
	sync.Mutex
	dir  string
	done map[string]bool
}

func TestMain(m *testing.M) {
	gh, err := guard()
	code := 1
	if err != nil {
		fmt.Fprintln(os.Stderr, "no guard against the real gh:", err)
	} else {
		code = storetest.Run(m)
	}
	os.RemoveAll(gh)
	if builds.dir != "" {
		os.RemoveAll(builds.dir)
	}
	os.Exit(code)
}

// once returns the path of what key names and makes it at the first call. A
// call that failed the test is made again. One is made at a time: each build
// takes all processors, and the next one uses the packages it compiled.
func once(t *testing.T, key string, build func(path string)) string {
	t.Helper()
	builds.Lock()
	defer builds.Unlock()
	if builds.dir == "" {
		dir, err := os.MkdirTemp("", "partition-builds")
		if err != nil {
			t.Fatal(err)
		}
		builds.dir, builds.done = dir, map[string]bool{}
	}
	path := filepath.Join(builds.dir, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
	if !builds.done[path] {
		build(path)
		builds.done[path] = true
	}
	return path
}

// writeProgram writes a file that a test runs. No process starts meanwhile: it
// would hold the open file until its own program runs, and Linux does not run a
// file that is open for writing (ETXTBSY).
func writeProgram(path string, content []byte, mode os.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, content, mode)
}

// cached puts a copy of the binary of key at path, which the test may change or
// replace; build makes the binary at the first call. The copy takes the place
// of a file at path as a new file, so a running one goes on.
func cached(t *testing.T, path, key string, build func(out string)) {
	t.Helper()
	replaceProgram(t, path, once(t, key, build))
}

// replaceProgram puts a copy of the program from in the place of path. Copies
// go from file to file: a binary has some 50 MB, and many tests run at once.
func replaceProgram(t *testing.T, path, from string) {
	t.Helper()
	next := path + ".copy"
	if err := copyProgram(next, from); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
}

// copyProgram is writeProgram with the content of the file from.
func copyProgram(path, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// goBuild is go build of this source with args, to path, once for these args.
func goBuild(t *testing.T, path string, args ...string) {
	t.Helper()
	cached(t, path, fmt.Sprintf("%q", args), func(out string) { runBuild(t, out, args...) })
}

func runBuild(t *testing.T, path string, args ...string) {
	t.Helper()
	cmd := exec.Command("go", append([]string{"build", "-o", path}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
}

// releaseArchive returns the directory with the archive of this platform of
// version v, without the web app. The tests only read it.
func releaseArchive(t *testing.T, v string) string {
	t.Helper()
	return once(t, "archive\x00"+v, func(dir string) {
		t.Helper()
		cmd := exec.Command("../../scripts/release-archives.sh", v, dir)
		cmd.Env = append(os.Environ(), "PARTITION_RELEASE_PLATFORMS="+runtime.GOOS+"/"+runtime.GOARCH, "PARTITION_RELEASE_WITHOUT_APP=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("release-archives.sh: %v\n%s", err, out)
		}
	})
}

func TestABinaryIsBuiltOnceAndCopied(t *testing.T) {
	t.Parallel()
	made := map[string]int{}
	build := func(content string) func(string) {
		return func(out string) {
			made[content]++
			if err := os.WriteFile(out, []byte(content), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	// A key of this call of the test, also with -count.
	dir := t.TempDir()
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	cached(t, filepath.Join(dir, "first"), dir+"one", build("one"))
	if err := os.WriteFile(filepath.Join(dir, "first"), []byte("changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	cached(t, filepath.Join(dir, "second"), dir+"one", build("one"))
	cached(t, filepath.Join(dir, "other"), dir+"two", build("two"))
	if read("second") != "one" || read("other") != "two" || made["one"] != 1 || made["two"] != 1 {
		t.Errorf("second %q, other %q, made %v", read("second"), read("other"), made)
	}
	if info, err := os.Stat(filepath.Join(dir, "second")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("mode %v, %v", info, err)
	}
	// It replaces a file that is there.
	cached(t, filepath.Join(dir, "first"), dir+"two", build("two"))
	if read("first") != "two" || made["two"] != 1 {
		t.Errorf("first %q, made %v", read("first"), made)
	}
}
