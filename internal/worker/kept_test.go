package worker

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

const keptBranch = "partition/kept/job-17-lease-31"

// nextJob is another job on the branch of job.
func nextJob(prompt string) protocol.Job {
	j := job(prompt)
	j.JobID, j.LeaseID, j.FencingToken = "job-18", "lease-32", 32
	return j
}

func (f *fixture) prepare(j protocol.Job) *worktree {
	f.t.Helper()
	tree, err := f.worker.repos.prepare(context.Background(), j, f.worker.inForce().places)
	if err != nil {
		f.t.Fatal(err)
	}
	return tree
}

// refused prepares j, wants it to fail and returns the cause.
func (f *fixture) refused(j protocol.Job) string {
	f.t.Helper()
	tree, err := f.worker.repos.prepare(context.Background(), j, f.worker.inForce().places)
	if err == nil {
		f.t.Fatalf("prepared %s", tree.Path)
	}
	return causeOf(err)
}

func (f *fixture) remove(tree *worktree) {
	f.t.Helper()
	f.worker.repos.remove(context.Background(), tree)
}

// die forgets the running sessions, as the end of the process does.
func (f *fixture) die() {
	f.worker.repos.mu.Lock()
	defer f.worker.repos.mu.Unlock()
	f.worker.repos.active = map[string]bool{}
}

func (f *fixture) logged(text string) int {
	f.logsMu.Lock()
	defer f.logsMu.Unlock()
	return strings.Count(f.logs.String(), text)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// commit commits content as file and returns the commit.
func commit(t *testing.T, dir, content string) string {
	t.Helper()
	write(t, filepath.Join(dir, "file"), content)
	git(t, dir, "add", "file")
	git(t, dir, "commit", "-q", "-m", content)
	return git(t, dir, "rev-parse", "HEAD")
}

// fails runs a git command that has to fail, such as a merge with a conflict.
func fails(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("git %v succeeded: %s", args, out)
	}
}

func wantReachable(t *testing.T, clone string, commits ...string) {
	t.Helper()
	for _, c := range commits {
		if git(t, clone, "for-each-ref", "--contains", c, "refs/heads") == "" {
			t.Errorf("no branch holds %s", c)
		}
	}
}

func wantAt(t *testing.T, dir, ref, commit string) {
	t.Helper()
	if got := git(t, dir, "rev-parse", ref); got != commit {
		t.Errorf("%s is at %s, want %s", ref, got, commit)
	}
}

func wantDetached(t *testing.T, dir string) {
	t.Helper()
	if got := git(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD" {
		t.Errorf("%s is on %s", dir, got)
	}
}

func TestTheNextSessionStartsAfterACancelledOneWithUnpushedCommits(t *testing.T) {
	f := newFixture(t)
	stop, now, done := start(t, f, "commithang")
	stop()
	close(now)
	finish(t, done)
	if r := f.result(); r.Outcome != protocol.OutcomeCancelled {
		t.Fatalf("result: %+v", r)
	}
	unfinished := f.traced("commit")

	f.run(nextJob("ok"))
	f.dispatcher.snapshot(func() {
		if r := f.dispatcher.results[1]; r.Outcome != protocol.OutcomeSucceeded {
			t.Errorf("result: %+v", r)
		}
	})
	if got, want := f.traced("head"), git(t, f.origin, "rev-parse", "main"); got != want || f.traced("branch") != "feat/new" {
		t.Errorf("the session began at %s of %s, want %s", got, f.traced("branch"), want)
	}

	kept := filepath.Join(f.clone, ".worktrees", "partition-job-17-lease-31")
	for range 2 {
		wantAt(t, f.clone, keptBranch, unfinished)
		wantAt(t, kept, "HEAD", unfinished)
		wantDetached(t, kept)
		if read(t, filepath.Join(kept, "file")) != "changed\n" || read(t, filepath.Join(kept, "untracked")) != "new\n" {
			t.Error("the uncommitted changes are gone")
		}
		if got := f.worktrees(); len(got) != 1 || got[0] != kept {
			t.Errorf("worktrees: %v", got)
		}
		// Also when a remote has the commits by now, the changes stay.
		git(t, f.clone, "push", "-q", "origin", keptBranch+":refs/heads/rescued")
		f.worker.repos.sweep(context.Background(), f.worker.inForce().places)
	}
	if n := f.logged("worktree kept"); n != 1 {
		t.Errorf("reported %d times", n)
	}
	if git(t, f.origin, "for-each-ref", "refs/heads/partition") != "" {
		t.Error("a kept branch was pushed")
	}
}

func TestTheWorktreeOfARunningSessionIsNotTouched(t *testing.T) {
	for _, other := range []bool{false, true} {
		t.Run("other process "+strconv.FormatBool(other), func(t *testing.T) {
			f := newFixture(t)
			tree := f.prepare(job("ok"))
			commit(t, tree.Path, "unpushed")
			write(t, filepath.Join(tree.Path, "file"), "changed")
			if other {
				process := exec.Command("sleep", "60")
				if err := process.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					_ = process.Process.Kill()
					_ = process.Wait()
				})
				f.die()
				tree.PID = process.Process.Pid
				if err := writeMarker(tree); err != nil {
					t.Fatal(err)
				}
			}
			state := func() string {
				return git(t, f.clone, "for-each-ref") + git(t, f.clone, "worktree", "list", "--porcelain") +
					git(t, tree.Path, "status", "--porcelain", "--branch") + read(t, tree.Path+markerSuffix)
			}
			before := state()
			if cause := f.refused(nextJob("ok")); !strings.Contains(cause, "Another session") {
				t.Errorf("cause: %s", cause)
			}
			if after := state(); after != before {
				t.Errorf("before:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func TestALocalBranchWithoutAWorktreeIsKeptToo(t *testing.T) {
	f := newFixture(t)
	f.remove(f.prepare(job("ok")))
	git(t, f.clone, "switch", "-q", "feat/new")
	unpushed := commit(t, f.clone, "unpushed")
	git(t, f.clone, "switch", "-q", "main")

	tree := f.prepare(nextJob("ok"))
	wantAt(t, tree.Path, "feat/new", git(t, f.origin, "rev-parse", "main"))
	wantAt(t, f.clone, "partition/kept/job-18-lease-32", unpushed)
	// The kept branch has the name of this session, whose worktree still goes.
	f.remove(tree)
	if left := f.worktrees(); len(left) != 0 {
		t.Errorf("left over: %v", left)
	}
}

func TestAWorktreeOfAPersonIsLeftAlone(t *testing.T) {
	for _, place := range []string{"the clone", "a worktree", "a rebase"} {
		t.Run(place, func(t *testing.T) {
			f := newFixture(t)
			f.remove(f.prepare(job("ok")))
			dir := f.clone
			if place == "the clone" {
				git(t, f.clone, "switch", "-q", "feat/new")
			} else {
				dir = filepath.Join(f.clone, ".worktrees", "mine")
				git(t, f.clone, "worktree", "add", "-q", dir, "feat/new")
			}
			commit(t, dir, "mine")
			if place == "a rebase" {
				git(t, f.clone, "switch", "-q", "-c", "theirs")
				commit(t, f.clone, "theirs")
				fails(t, dir, "rebase", "theirs")
			}
			before := git(t, f.clone, "for-each-ref") + git(t, dir, "status")
			if cause := f.refused(nextJob("ok")); !strings.Contains(cause, "partition did not make") {
				t.Errorf("cause: %s", cause)
			}
			if after := git(t, f.clone, "for-each-ref") + git(t, dir, "status"); after != before {
				t.Errorf("before:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// Whatever a session was in the middle of, its commits, its files and the
// operation itself stay, and the branch is free.
func TestAnInterruptedOperationStaysInTheKeptWorktree(t *testing.T) {
	for name, interrupt := range map[string]func(t *testing.T, dir string){
		"merge":        func(t *testing.T, dir string) { fails(t, dir, "merge", "theirs") },
		"rebase":       func(t *testing.T, dir string) { fails(t, dir, "rebase", "theirs") },
		"apply rebase": func(t *testing.T, dir string) { fails(t, dir, "rebase", "--apply", "theirs") },
		"bisect":       func(t *testing.T, dir string) { git(t, dir, "bisect", "start", "HEAD", "origin/main") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tree := f.prepare(job("ok"))
			commit(t, tree.Path, "ours one")
			tip := commit(t, tree.Path, "ours two")
			git(t, f.clone, "switch", "-q", "-c", "theirs")
			commit(t, f.clone, "theirs")
			interrupt(t, tree.Path)
			head := git(t, tree.Path, "rev-parse", "HEAD")
			changes := git(t, tree.Path, "status", "--porcelain")
			content := read(t, filepath.Join(tree.Path, "file"))

			f.remove(tree)
			next := f.prepare(nextJob("ok"))
			wantAt(t, next.Path, "feat/new", git(t, f.origin, "rev-parse", "main"))
			git(t, f.clone, "switch", "-q", "main")
			git(t, f.clone, "branch", "-q", "-D", "theirs")
			wantReachable(t, f.clone, tip, head)
			wantAt(t, tree.Path, "HEAD", head)
			wantDetached(t, tree.Path)
			if got := git(t, tree.Path, "status", "--porcelain"); got != changes || read(t, filepath.Join(tree.Path, "file")) != content {
				t.Errorf("changes %q, want %q", got, changes)
			}
			// The operation can still be ended, without moving the branch.
			if name == "bisect" {
				git(t, tree.Path, "bisect", "reset")
			} else {
				git(t, tree.Path, strings.TrimPrefix(name, "apply "), "--abort")
			}
			wantAt(t, tree.Path, "HEAD", tip)
			wantDetached(t, tree.Path)
			wantAt(t, next.Path, "feat/new", next.Start)
		})
	}
}

func TestHeadAndBranchAreBothKept(t *testing.T) {
	f := newFixture(t)
	tree := f.prepare(job("ok"))
	onBranch := commit(t, tree.Path, "on the branch")
	git(t, tree.Path, "switch", "-q", "--detach", "origin/main")
	onHead := commit(t, tree.Path, "on HEAD")
	f.remove(tree)
	f.prepare(nextJob("ok"))
	wantAt(t, f.clone, keptBranch, onHead)
	wantAt(t, f.clone, keptBranch+"-2", onBranch)
}

func TestADetachedSessionKeepsItsUnpushedCommits(t *testing.T) {
	f := newFixture(t)
	j := job("commit")
	j.Session.Ref = git(t, f.origin, "rev-parse", "feat/pr")
	f.run(j)
	if len(f.worktrees()) != 1 {
		t.Fatalf("worktrees: %v", f.worktrees())
	}
	wantAt(t, f.clone, keptBranch, git(t, f.worktrees()[0], "rev-parse", "HEAD"))
	wantAt(t, f.clone, keptBranch+"~1", j.Session.Ref)
}

func TestAKeptBranchIsNeverOverwritten(t *testing.T) {
	f := newFixture(t)
	tree := f.prepare(job("ok"))
	taken := git(t, f.origin, "rev-parse", "feat/pr")
	git(t, f.clone, "branch", "--no-track", keptBranch, taken)
	unpushed := commit(t, tree.Path, "unpushed")
	f.remove(tree)
	wantAt(t, f.clone, keptBranch, taken)
	wantAt(t, f.clone, keptBranch+"-2", unpushed)
}

// A branch named partition leaves no room for the kept branches.
func TestNothingMovesWithoutAKeptBranch(t *testing.T) {
	f := newFixture(t)
	tree := f.prepare(job("ok"))
	git(t, f.clone, "branch", "--no-track", "partition", "origin/main")
	unpushed := commit(t, tree.Path, "unpushed")
	f.remove(tree)
	if cause := f.refused(nextJob("ok")); !strings.Contains(cause, "could not be moved to a kept branch") {
		t.Errorf("cause: %s", cause)
	}
	wantAt(t, f.clone, "feat/new", unpushed)
	if got := git(t, tree.Path, "rev-parse", "--abbrev-ref", "HEAD"); got != "feat/new" {
		t.Errorf("HEAD on %s", got)
	}
	git(t, f.clone, "branch", "-q", "-D", "partition")
	f.prepare(nextJob("ok"))
	wantAt(t, f.clone, keptBranch, unpushed)
}

// Earlier versions left the kept worktree on its branch, without a marker.
func TestAWorktreeKeptByAnEarlierVersionIsFreed(t *testing.T) {
	for _, gone := range []bool{false, true} {
		t.Run("removed by hand "+strconv.FormatBool(gone), func(t *testing.T) {
			f := newFixture(t)
			tree := f.prepare(job("ok"))
			unpushed := commit(t, tree.Path, "unpushed")
			f.die()
			if err := os.Remove(tree.Path + markerSuffix); err != nil {
				t.Fatal(err)
			}
			if gone {
				if err := os.RemoveAll(tree.Path); err != nil {
					t.Fatal(err)
				}
			}
			next := f.prepare(nextJob("ok"))
			wantAt(t, next.Path, "HEAD", git(t, f.origin, "rev-parse", "main"))
			if gone {
				wantAt(t, f.clone, "partition/kept/job-18-lease-32", unpushed)
				return
			}
			wantAt(t, f.clone, keptBranch, unpushed)
			wantAt(t, tree.Path, "HEAD", unpushed)
			wantDetached(t, tree.Path)
		})
	}
}

// Inside a directory that lost its .git, git acts on the clone around it.
func TestABrokenWorktreeDoesNotTouchTheClone(t *testing.T) {
	f := newFixture(t)
	tree := f.prepare(job("ok"))
	unpushed := commit(t, tree.Path, "unpushed")
	if err := os.Remove(filepath.Join(tree.Path, ".git")); err != nil {
		t.Fatal(err)
	}
	f.remove(tree)
	if got := git(t, f.clone, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Errorf("the clone is on %s", got)
	}
	wantReachable(t, f.clone, unpushed)
}

// The process dies after each git command that changes something, first in
// the cleanup, then in the preparation of the next session.
func TestACrashBetweenAnyTwoStepsLosesNothing(t *testing.T) {
	for _, phase := range []string{"cleanup", "preparation"} {
		for steps, crashed := 0, true; crashed; steps++ {
			t.Run(phase+" after "+strconv.Itoa(steps), func(t *testing.T) {
				f := newFixture(t)
				tree := f.prepare(job("ok"))
				onBranch := commit(t, tree.Path, "on the branch")
				git(t, tree.Path, "switch", "-q", "--detach", "origin/main")
				onHead := commit(t, tree.Path, "on HEAD")
				if phase == "preparation" {
					// What an earlier version left: HEAD on the branch.
					git(t, tree.Path, "switch", "-q", "feat/new")
					onHead = onBranch
					if err := os.Remove(tree.Path + markerSuffix); err != nil {
						t.Fatal(err)
					}
				}
				write(t, filepath.Join(tree.Path, "file"), "changed")

				count := filepath.Join(f.trace, "count")
				crash := filepath.Join(f.trace, "git")
				script(t, crash, `#!/bin/sh
n=$(cat '`+count+`' 2>/dev/null || echo 0)
[ "$n" = dead ] && exit 1
case "$1 $2" in
"update-ref "*|"worktree add"|"worktree remove"|"worktree prune")
  if [ "$n" -ge `+strconv.Itoa(steps)+` ]; then echo dead > '`+count+`'; exit 1; fi
  echo $((n+1)) > '`+count+`' ;;
esac
exec git "$@"
`)
				f.worker.repos.git = crash
				if phase == "cleanup" {
					f.remove(tree)
				} else {
					f.die()
					_, _ = f.worker.repos.prepare(context.Background(), nextJob("ok"), f.worker.inForce().places)
				}
				f.worker.repos.git = "git"
				f.die()
				crashed = exists(count) && strings.TrimSpace(read(t, count)) == "dead"
				if steps == 0 && !crashed {
					t.Fatal("no step was counted")
				}
				wantReachable(t, f.clone, onBranch)
				if git(t, f.clone, "for-each-ref", "--contains", onHead) == "" {
					wantAt(t, tree.Path, "HEAD", onHead)
				}

				j := nextJob("ok")
				j.LeaseID = "lease-33"
				next := f.prepare(j)
				wantAt(t, next.Path, "feat/new", git(t, f.origin, "rev-parse", "main"))
				wantReachable(t, f.clone, onBranch, onHead)
				wantAt(t, tree.Path, "HEAD", onHead)
				if read(t, filepath.Join(tree.Path, "file")) != "changed" {
					t.Error("the uncommitted change is gone")
				}
				if exists(tree.Path + markerSuffix) {
					t.Error("the marker is still there")
				}
			})
			if t.Failed() {
				return
			}
		}
	}
}

// The worker died after it had decided to keep the worktree. The commits
// reach a remote before the next sweep, which must not delete the changes.
func TestADecisionToKeepOutlivesTheWorker(t *testing.T) {
	f := newFixture(t)
	tree := f.prepare(job("ok"))
	commit(t, tree.Path, "unpushed")
	write(t, filepath.Join(tree.Path, "file"), "changed")
	if err := f.worker.repos.tryRemove(context.Background(), tree); err != nil {
		t.Fatal(err)
	}
	f.die()
	var marker worktree
	if err := json.Unmarshal([]byte(read(t, tree.Path+markerSuffix)), &marker); err != nil || !marker.Kept {
		t.Fatalf("marker %+v, %v", marker, err)
	}
	git(t, tree.Path, "push", "-q", "origin", "HEAD:refs/heads/feat/new")
	f.worker.repos.sweep(context.Background(), f.worker.inForce().places)
	if read(t, filepath.Join(tree.Path, "file")) != "changed" || exists(tree.Path+markerSuffix) {
		t.Error("the change is gone or the marker is still there")
	}
}

func TestAFailedPreparationNamesItsCause(t *testing.T) {
	for name, c := range map[string]struct {
		cause string
		spoil func(f *fixture)
	}{
		"fetch": {"The fetch from origin failed.", func(f *fixture) {
			git(f.t, f.clone, "remote", "set-url", "origin", "http://user:secret-token@127.0.0.1:1/owner/repo")
		}},
		"person": {"The branch is checked out in a worktree that partition did not make.", func(f *fixture) {
			git(f.t, f.clone, "switch", "-q", "feat/new")
		}},
		"clone": {"The repository could not be cloned.", func(f *fixture) {
			if err := os.RemoveAll(f.clone); err != nil {
				f.t.Fatal(err)
			}
			script(f.t, f.worker.repos.gh, "#!/bin/sh\necho 'https://user:secret-token@github.com' \"$HOME\" >&2\nexit 1\n")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			t.Setenv("HOME", filepath.Dir(filepath.Dir(filepath.Dir(f.clone))))
			f.remove(f.prepare(job("ok")))
			c.spoil(f)
			f.run(nextJob("ok"))
			r := f.result()
			if want := "The worker could not prepare the worktree. " + c.cause; r.Outcome != protocol.OutcomeFailed || r.Summary != want {
				t.Errorf("%s with %q, want %q", r.Outcome, r.Summary, want)
			}
			f.dispatcher.snapshot(func() {
				for _, body := range f.dispatcher.bodies {
					if strings.Contains(body, "secret-token") || strings.Contains(body, os.Getenv("HOME")) {
						t.Errorf("sent: %s", body)
					}
				}
			})
		})
	}
}
