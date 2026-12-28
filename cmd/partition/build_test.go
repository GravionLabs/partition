package main

import (
	"crypto/sha256"
	"fmt"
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
	done map[string]*made
}

// made is one of builds. Its lock is held while it is made, so another one is
// made meanwhile.
type made struct {
	sync.Mutex
	done bool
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
// call that failed the test is made again.
func once(t *testing.T, key string, build func(path string)) string {
	t.Helper()
	path, one := builtAt(t, key)
	one.Lock()
	defer one.Unlock()
	if !one.done {
		build(path)
		one.done = true
	}
	return path
}

// builtAt returns where the build of key is, and its state.
func builtAt(t *testing.T, key string) (string, *made) {
	t.Helper()
	builds.Lock()
	defer builds.Unlock()
	if builds.dir == "" {
		dir, err := os.MkdirTemp("", "partition-builds")
		if err != nil {
			t.Fatal(err)
		}
		builds.dir, builds.done = dir, map[string]*made{}
	}
	path := filepath.Join(builds.dir, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
	if builds.done[path] == nil {
		builds.done[path] = &made{}
	}
	return path, builds.done[path]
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
	data, err := os.ReadFile(once(t, key, build))
	if err != nil {
		t.Fatal(err)
	}
	next := path + ".copy"
	if err := writeProgram(next, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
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
