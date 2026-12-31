package scripts_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// manualRepo is a repository with check-manual.sh, a release/next of origin and
// an npx that writes down how it is called.
type manualRepo struct{ pruneRepo }

func newManualRepo(t *testing.T) manualRepo {
	t.Helper()
	root := t.TempDir()
	r := manualRepo{pruneRepo{t: t, dir: filepath.Join(root, "repo"), tools: filepath.Join(root, "bin")}}
	script, err := os.ReadFile("check-manual.sh")
	if err != nil {
		t.Fatal(err)
	}
	r.write(filepath.Join(r.tools, "npx"), "#!/bin/sh\necho \"$(basename \"$PWD\") $*\" >>\"$(dirname \"$0\")/calls\"\nexit ${NPX_EXIT:-0}\n")
	r.file("scripts/check-manual.sh", string(script))
	r.file(".gitignore", "node_modules/\n")
	r.file("web/src/app/a.ts", "a\n")
	r.file("site/node_modules/x", "x\n")
	r.git("init", "--quiet", "--initial-branch=main")
	r.git("add", "-A")
	r.git("commit", "--quiet", "-m", "base")
	r.git("update-ref", "refs/remotes/origin/release/next", "HEAD")
	return r
}

func (r manualRepo) write(path, text string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// file writes a file of the repository.
func (r manualRepo) file(name, text string) {
	r.t.Helper()
	r.write(filepath.Join(r.dir, name), text)
}

// check runs the script and returns its output, what it ran and its exit code.
func (r manualRepo) check(env ...string) (out, calls string, code int) {
	r.t.Helper()
	out, err := r.run("env", append(env, "scripts/check-manual.sh")...)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		r.t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(r.tools, "calls"))
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
	}
	return out, strings.TrimSpace(string(data)), code
}

func TestTheWordsOfTheManualAreCheckedWhenTheyCanChange(t *testing.T) {
	t.Parallel()
	const run = "site --no-install vitest run tests/manual-words.spec.ts"
	added := func(name string) func(manualRepo) {
		return func(r manualRepo) { r.file(name, "new\n") }
	}
	committed := func(name string) func(manualRepo) {
		return func(r manualRepo) {
			r.file(name, "new\n")
			r.git("add", "-A")
			r.git("commit", "--quiet", "-m", "c")
		}
	}
	for _, tt := range []struct {
		name   string
		change func(manualRepo)
		want   string
	}{
		{"no change", func(manualRepo) {}, ""},
		{"a new page of the manual", added("docs/web-app-items.md"), run},
		{"the entry of the manual", committed("docs/web-app.md"), run},
		{"a committed file of web/src", committed("web/src/app/b.ts"), run},
		{"an uncommitted change of web/src", added("web/src/app/a.ts"), run},
		{"a removed file of web/src", func(r manualRepo) { r.git("rm", "--quiet", "web/src/app/a.ts") }, run},
		{"a file moved out of web/src", func(r manualRepo) { r.git("mv", "web/src/app/a.ts", "a.ts") }, run},
		{"the test", added("site/tests/manual-words.spec.ts"), run},
		{"the pages the test reads", added("site/tests/manual-pages.ts"), run},
		{"another document", added("docs/queue.md"), ""},
		{"another file of web/ and of site/", func(r manualRepo) {
			r.file("web/package.json", "{}\n")
			r.file("site/tests/pages.spec.ts", "new\n")
		}, ""},
		{"a change of the base after the branch left it", func(r manualRepo) {
			r.git("switch", "--quiet", "--create", "feature")
			r.git("switch", "--quiet", "main")
			committed("web/src/app/b.ts")(r)
			r.git("update-ref", "refs/remotes/origin/release/next", "HEAD")
			r.git("switch", "--quiet", "feature")
		}, ""},
		{"no base", func(r manualRepo) { r.git("update-ref", "-d", "refs/remotes/origin/release/next") }, run},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newManualRepo(t)
			tt.change(r)
			if out, calls, code := r.check(); calls != tt.want || code != 0 {
				t.Errorf("ran %q with exit code %d, want %q and 0:\n%s", calls, code, tt.want, out)
			}
		})
	}
}

func TestTheCheckOfTheManualNamesTheFaultAndWhatToDo(t *testing.T) {
	t.Parallel()
	t.Run("site/node_modules is missing", func(t *testing.T) {
		t.Parallel()
		r := newManualRepo(t)
		r.file("docs/web-app.md", "new\n")
		if err := os.RemoveAll(filepath.Join(r.dir, "site/node_modules")); err != nil {
			t.Fatal(err)
		}
		out, calls, code := r.check()
		if code == 0 || calls != "" || !strings.Contains(out, "site/node_modules is missing: run 'npm ci' in site/") {
			t.Errorf("exit code %d, ran %q:\n%s", code, calls, out)
		}
	})
	t.Run("the test fails", func(t *testing.T) {
		t.Parallel()
		r := newManualRepo(t)
		r.file("docs/web-app.md", "new\n")
		out, _, code := r.check("NPX_EXIT=3")
		if code != 3 || !strings.Contains(out, "noText of site/tests/manual-words.spec.ts") {
			t.Errorf("exit code %d:\n%s", code, out)
		}
	})
}
