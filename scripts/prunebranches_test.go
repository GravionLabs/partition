package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pruneRepo is a clone with an origin and a gh that answers with the given pull requests.
type pruneRepo struct {
	t          *testing.T
	dir, tools string
}

func newPruneRepo(t *testing.T) pruneRepo {
	t.Helper()
	root := t.TempDir()
	r := pruneRepo{t: t, dir: filepath.Join(root, "clone"), tools: filepath.Join(root, "bin")}
	for _, d := range []string{r.dir, r.tools} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gh := "#!/bin/sh\ncase \"$*\" in\n*'--state open'*) cat \"$(dirname \"$0\")/open\" ;;\n*'--state merged'*) if [ -f \"$(dirname \"$0\")/meanwhile\" ]; then sh \"$(dirname \"$0\")/meanwhile\" || exit 1; fi; cat \"$(dirname \"$0\")/merged\" ;;\n*) exit 1 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(r.tools, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "--quiet", "--bare", "../origin.git")
	r.git("init", "--quiet", "--initial-branch=main")
	r.git("remote", "add", "origin", "../origin.git")
	r.commit()
	return r
}

func (r pruneRepo) run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "PATH="+r.tools+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (r pruneRepo) git(args ...string) string {
	r.t.Helper()
	out, err := r.run("git", args...)
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func (r pruneRepo) commit() string {
	r.t.Helper()
	r.git("commit", "--quiet", "--allow-empty", "-m", "c")
	return r.git("rev-parse", "HEAD")
}

func (r pruneRepo) answer(state string, lines ...string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.tools, state), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r pruneRepo) prune(args ...string) (string, error) {
	r.t.Helper()
	script, err := filepath.Abs("prune-branches.sh")
	if err != nil {
		r.t.Fatal(err)
	}
	return r.run(script, args...)
}

func (r pruneRepo) branches(remote bool) []string {
	r.t.Helper()
	dir := "."
	if remote {
		dir = "../origin.git"
	}
	return strings.Fields(r.git("-C", dir, "for-each-ref", "--format=%(refname:short)", "refs/heads"))
}

// filled has one branch for each reason to stay, and "merged", the only one to go.
func filled(t *testing.T) pruneRepo {
	t.Helper()
	r := newPruneRepo(t)
	old := r.git("rev-parse", "HEAD")
	head := r.commit()
	for _, b := range []string{"release/next", "merged", "moved", "no-pull", "open-head", "open-base"} {
		r.git("branch", b)
	}
	r.git("push", "--quiet", "origin", "--all")
	r.answer("open", "open-head", "open-base")
	r.answer("merged", head+"\tmain", head+"\trelease/next", head+"\tmerged", old+"\tmoved", head+"\topen-head", head+"\topen-base")
	return r
}

func TestPruneBranchesDeletesOnlyWhatIsMerged(t *testing.T) {
	t.Parallel()
	all := []string{"main", "merged", "moved", "no-pull", "open-base", "open-head", "release/next"}
	kept := []string{"main", "moved", "no-pull", "open-base", "open-head", "release/next"}
	for _, c := range []struct {
		name          string
		args          []string
		local, remote []string
	}{
		{"local", nil, kept, all},
		{"remote", []string{"--remote"}, all, kept},
		{"local dry run", []string{"--dry-run"}, all, all},
		{"remote dry run", []string{"--remote", "--dry-run"}, all, all},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := filled(t)
			out, err := r.prune(c.args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if !strings.Contains(out, "1 merged branches found") {
				t.Errorf("output: %s", out)
			}
			if got := r.branches(false); !slices.Equal(got, c.local) {
				t.Errorf("local: %v, want %v", got, c.local)
			}
			if got := r.branches(true); !slices.Equal(got, c.remote) {
				t.Errorf("remote: %v, want %v", got, c.remote)
			}
		})
	}
}

// The script reads the branches before the merged pull requests, so what "meanwhile" does comes in between.
func TestPruneBranchesWhenABranchChangesMeanwhile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, meanwhile, says string
		fails, stays          bool
	}{
		{"deleted", "git -C ../origin.git update-ref -d refs/heads/merged", "already gone merged ", false, false},
		{"moved", "git -C ../origin.git update-ref refs/heads/merged refs/heads/main~1", "stale info", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := filled(t)
			r.answer("meanwhile", c.meanwhile)
			out, err := r.prune("--remote")
			if (err != nil) != c.fails {
				t.Errorf("error %v, want one: %v\n%s", err, c.fails, out)
			}
			if !strings.Contains(out, c.says) {
				t.Errorf("output without %q: %s", c.says, out)
			}
			if got := slices.Contains(r.branches(true), "merged"); got != c.stays {
				t.Errorf("the branch stays: %v, want %v", got, c.stays)
			}
		})
	}
}

func TestPruneBranchesKeepsABranchOfAWorktree(t *testing.T) {
	t.Parallel()
	r := filled(t)
	r.git("worktree", "add", "--quiet", "../other", "merged")
	if out, err := r.prune(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !slices.Contains(r.branches(false), "merged") {
		t.Error("the branch of a worktree is gone")
	}
}

func TestPruneBranchesDeletesNothingWithoutThePullRequests(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"open", "merged"} {
		r := filled(t)
		if err := os.Remove(filepath.Join(r.tools, state)); err != nil {
			t.Fatal(err)
		}
		if out, err := r.prune("--remote"); err == nil {
			t.Errorf("without the %s ones it succeeds: %s", state, out)
		}
		if !slices.Contains(r.branches(true), "merged") {
			t.Errorf("without the %s ones a branch is gone", state)
		}
	}
}
