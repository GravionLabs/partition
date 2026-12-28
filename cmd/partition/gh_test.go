package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The tests never run the gh of the person. TestMain puts guardGh first on PATH;
// a test that starts a worker puts the fake of newGhFake before it.

// guardGh refuses every call and names it.
const guardGh = `#!/bin/sh
echo "a test of cmd/partition ran gh without a fake: gh $*" >&2
exit 1
`

// guard puts guardGh first on the PATH of this process and returns its
// directory.
func guard() (string, error) {
	dir, err := os.MkdirTemp("", "partition-gh")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(guardGh), 0o700); err != nil {
		return dir, err
	}
	return dir, os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// workerGh answers gh api rate_limit with fixed numbers in the form the worker
// reads, and says of the login that the preconditions ask for that there is
// none. Every other call is written down and refused.
const workerGh = `#!/bin/sh
dir=${0%/*}
if [ "$*" = "api rate_limit" ]; then
	echo "$*" >> "$dir/answered"
	echo '{"resources":{"core":{"used":1,"limit":5000,"reset":1900000000},"graphql":{"used":2,"limit":5000,"reset":1900000000}}}'
	exit 0
fi
if [ "$*" = "api --method GET user" ]; then
	exit 4
fi
echo "$*" >> "$dir/refused"
echo "the fake gh of the test refuses: gh $*" >&2
exit 1
`

// ghTest is what the fake needs of a test.
type ghTest interface {
	Helper()
	TempDir() string
	Cleanup(func())
	Errorf(format string, args ...any)
	Fatal(args ...any)
}

// ghFake is the gh of one started worker.
type ghFake struct {
	t   ghTest
	dir string
}

// newGhFake writes the fake. The test fails at its end if the fake refused a
// call, so make it before the cleanup that stops the worker.
func newGhFake(t ghTest) *ghFake {
	t.Helper()
	g := &ghFake{t: t, dir: t.TempDir()}
	if err := writeProgram(filepath.Join(g.dir, "gh"), []byte(workerGh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, call := range g.calls("refused") {
			t.Errorf("the worker ran gh %s", call)
		}
	})
	return g
}

// path is the entry of an environment that has the fake first on PATH, and
// then the folders dirs.
func (g *ghFake) path(dirs ...string) string { return pathWith(append([]string{g.dir}, dirs...)...) }

// pathWith is the entry of an environment that has dirs first on PATH.
func pathWith(dirs ...string) string {
	return "PATH=" + strings.Join(append(dirs, os.Getenv("PATH")), string(os.PathListSeparator))
}

// calls are the arguments of the calls the fake answered or refused.
func (g *ghFake) calls(kind string) []string {
	g.t.Helper()
	data, err := os.ReadFile(filepath.Join(g.dir, kind))
	if err != nil {
		if !os.IsNotExist(err) {
			g.t.Fatal(err)
		}
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestTheGuardRefusesGhAndNamesTheCall(t *testing.T) {
	t.Parallel()
	out, err := exec.Command("gh", "no-such-command").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "without a fake: gh no-such-command") {
		t.Errorf("%v: %s", err, out)
	}
}

// recordedTest is a test whose failures another test reads.
type recordedTest struct {
	*testing.T
	cleanups []func()
	failures []string
}

func (r *recordedTest) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }

func (r *recordedTest) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func TestTheFakeGhAnswersTheQuotaAndFailsTheTestOnAnotherCall(t *testing.T) {
	t.Parallel()
	r := &recordedTest{T: t}
	g := newGhFake(r)
	run := func(args ...string) ([]byte, error) {
		return exec.Command(filepath.Join(g.dir, "gh"), args...).Output()
	}
	out, err := run("api", "rate_limit")
	var answer struct {
		Resources map[string]struct{ Used, Limit, Reset int64 }
	}
	if err != nil || json.Unmarshal(out, &answer) != nil || answer.Resources["core"].Limit == 0 || answer.Resources["graphql"].Limit == 0 {
		t.Errorf("rate_limit: %s, %v", out, err)
	}
	for _, args := range [][]string{{"api", "user"}, {"api", "rate_limit", "--verbose"}} {
		if _, err := run(args...); err == nil {
			t.Errorf("gh %v is not refused", args)
		}
	}
	for _, f := range r.cleanups {
		f()
	}
	want := []string{"the worker ran gh api user", "the worker ran gh api rate_limit --verbose"}
	if !slices.Equal(r.failures, want) {
		t.Errorf("failures %q, want %q", r.failures, want)
	}
}
