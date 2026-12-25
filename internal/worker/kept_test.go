package worker

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// listKept lists what is kept, as the command does, with a configuration file
// beside which a record can lie.
func (f *fixture) listKept() []Kept {
	f.t.Helper()
	all, err := ListKept(context.Background(), f.worker.config, true)
	if err != nil {
		f.t.Fatal(err)
	}
	return all
}

// keep leaves a kept worktree with one unpushed commit and uncommitted changes.
func (f *fixture) keep() (tree *worktree, unpushed string) {
	f.t.Helper()
	tree = f.prepare(job("ok"))
	unpushed = commit(f.t, tree.Path, "unpushed")
	write(f.t, filepath.Join(tree.Path, "untracked"), "new")
	f.remove(tree)
	return tree, unpushed
}

// live is a process that runs as long as the test.
func live(t *testing.T) int {
	t.Helper()
	process := exec.Command("sleep", "60")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = process.Process.Kill()
		_ = process.Wait()
	})
	return process.Process.Pid
}

func TestAKeptWorktreeIsListedAndRemovedWithAllItsBranches(t *testing.T) {
	f := newFixture(t)
	tree := f.prepare(job("ok"))
	onBranch := commit(t, tree.Path, "on the branch")
	git(t, tree.Path, "switch", "-q", "--detach", "origin/main")
	onHead := commit(t, tree.Path, "on HEAD")
	write(t, filepath.Join(tree.Path, "untracked"), "new")
	f.remove(tree)
	f.die()

	all := f.listKept()
	if len(all) != 1 {
		t.Fatalf("listed %+v", all)
	}
	k := all[0]
	if k.Name != "job-17-lease-31" || k.Repo != "owner/repo" || k.Clone != f.clone || k.InUse || !k.Listed() {
		t.Errorf("listed %+v", k)
	}
	if k.Worktree == nil || k.Worktree.Path != tree.Path || k.Worktree.Size <= 0 {
		t.Fatalf("worktree: %+v", k.Worktree)
	}
	if len(k.Branches) != 2 || k.Branches[0].Name != keptBranch || k.Branches[0].Commit != onHead ||
		k.Branches[1].Name != keptBranch+"-2" || k.Branches[1].Commit != onBranch || k.Branches[0].CommittedAt.IsZero() {
		t.Errorf("branches: %+v", k.Branches)
	}
	loss, err := k.Loss(context.Background())
	if err != nil || loss.Commits != 2 || !loss.Changes {
		t.Errorf("loss %+v, %v", loss, err)
	}

	done, err := k.Remove(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if done.Worktree != tree.Path || !slices.Equal(done.Branches, []string{keptBranch, keptBranch + "-2"}) || len(done.Left) != 0 {
		t.Errorf("removed %+v", done)
	}
	// The local branch of the item still has the first commit.
	if !slices.Equal(done.Holders, []string{"feat/new"}) {
		t.Errorf("holders: %v", done.Holders)
	}
	wantAt(t, f.clone, "feat/new", onBranch)
	if exists(tree.Path) || git(t, f.clone, "for-each-ref", "refs/heads/partition") != "" || len(f.listKept()) != 0 {
		t.Error("something is left")
	}
}

func TestWhatAPersonMadeIsNeitherListedNorRemoved(t *testing.T) {
	f := newFixture(t)
	f.keep()
	mine := filepath.Join(f.clone, ".worktrees", "partition-mine")
	git(t, f.clone, "worktree", "add", "-q", "--detach", mine, "main")
	commit(t, mine, "mine")
	git(t, f.clone, "branch", "partition/kept/mine", "main")
	git(t, f.clone, "branch", "partition/other", "main")

	all := f.listKept()
	if len(all) != 1 || len(all[0].Branches) != 1 {
		t.Fatalf("listed %+v", all)
	}
	if _, err := all[0].Remove(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !exists(mine) {
		t.Error("the worktree of the person is gone")
	}
	for _, branch := range []string{"partition/kept/mine", "partition/other"} {
		git(t, f.clone, "rev-parse", "--verify", branch)
	}
}

func TestAWorktreeWithALiveMarkerIsNotRemoved(t *testing.T) {
	for _, withBranch := range []bool{false, true} {
		t.Run("kept branch "+strconv.FormatBool(withBranch), func(t *testing.T) {
			f := newFixture(t)
			tree := f.prepare(job("ok"))
			if withBranch {
				git(t, f.clone, "branch", "--no-track", keptBranch, "origin/main")
			}
			tree.PID = live(t)
			if err := writeMarker(tree); err != nil {
				t.Fatal(err)
			}
			all := f.listKept()
			if len(all) != 1 || !all[0].InUse || all[0].Listed() != withBranch {
				t.Fatalf("listed %+v", all)
			}
			if _, err := all[0].Loss(context.Background()); !errors.Is(err, ErrKeptInUse) {
				t.Errorf("loss: %v", err)
			}
			if _, err := all[0].Remove(context.Background()); !errors.Is(err, ErrKeptInUse) {
				t.Errorf("remove: %v", err)
			}
			if !exists(tree.Path) || !exists(tree.Path+markerSuffix) {
				t.Error("the worktree or its marker is gone")
			}
		})
	}
}

func TestAMarkerWrittenAfterTheListingStopsTheRemoval(t *testing.T) {
	f := newFixture(t)
	tree, _ := f.keep()
	k := f.listKept()[0]
	tree.PID = live(t)
	if err := writeMarker(tree); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Remove(context.Background()); !errors.Is(err, ErrKeptInUse) {
		t.Errorf("remove: %v", err)
	}
	if !exists(tree.Path) {
		t.Error("the worktree is gone")
	}
}

func TestWhatMovedSinceTheListingIsLeft(t *testing.T) {
	f := newFixture(t)
	tree, unpushed := f.keep()
	k := f.listKept()[0]

	later := commit(t, tree.Path, "later")
	if _, err := k.Remove(context.Background()); err == nil || !strings.Contains(err.Error(), "moved") {
		t.Errorf("moved worktree: %v", err)
	}
	wantAt(t, tree.Path, "HEAD", later)
	wantAt(t, f.clone, keptBranch, unpushed)

	k = f.listKept()[0]
	git(t, f.clone, "update-ref", "refs/heads/"+keptBranch, later)
	done, err := k.Remove(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(done.Branches) != 0 || len(done.Left) != 1 || !strings.Contains(done.Left[0], keptBranch+" moved") {
		t.Errorf("removed %+v", done)
	}
	wantAt(t, f.clone, keptBranch, later)
}

func TestACheckedOutKeptBranchIsLeft(t *testing.T) {
	f := newFixture(t)
	_, unpushed := f.keep()
	git(t, f.clone, "switch", "-q", keptBranch)
	done, err := f.listKept()[0].Remove(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(done.Branches) != 0 || len(done.Left) != 1 || !strings.Contains(done.Left[0], "checked out") {
		t.Errorf("removed %+v", done)
	}
	wantAt(t, f.clone, keptBranch, unpushed)
}

// A removal that stopped after the worktree, or one by hand, leaves branches
// that the same command still finds.
func TestARemovedWorktreeLeavesItsBranchesToRemove(t *testing.T) {
	for _, pruned := range []bool{false, true} {
		t.Run("pruned "+strconv.FormatBool(pruned), func(t *testing.T) {
			f := newFixture(t)
			tree, _ := f.keep()
			if err := os.RemoveAll(tree.Path); err != nil {
				t.Fatal(err)
			}
			if pruned {
				git(t, f.clone, "worktree", "prune")
			}
			git(t, f.clone, "switch", "-q", "main")
			git(t, f.clone, "branch", "-q", "-D", "feat/new")
			all := f.listKept()
			if len(all) != 1 || all[0].Worktree != nil || len(all[0].Branches) != 1 {
				t.Fatalf("listed %+v", all)
			}
			done, err := all[0].Remove(context.Background())
			if err != nil || done.Worktree != "" || len(done.Branches) != 1 || len(done.Holders) != 0 {
				t.Errorf("removed %+v, %v", done, err)
			}
			if got := git(t, f.clone, "worktree", "list"); strings.Contains(got, "partition-") {
				t.Errorf("worktrees: %s", got)
			}
		})
	}
}

// A kept worktree needs no kept branch when a remote has its commits.
func TestAKeptWorktreeWithoutABranchIsListed(t *testing.T) {
	f := newFixture(t)
	tree := f.prepare(job("ok"))
	commit(t, tree.Path, "pushed meanwhile")
	tree.Kept = true
	if err := writeMarker(tree); err != nil {
		t.Fatal(err)
	}
	git(t, tree.Path, "push", "-q", "origin", "HEAD:refs/heads/feat/new")
	f.remove(tree)
	f.die()
	all := f.listKept()
	if len(all) != 1 || all[0].Worktree == nil || len(all[0].Branches) != 0 || !all[0].Listed() {
		t.Fatalf("listed %+v", all)
	}
	if loss, err := all[0].Loss(context.Background()); err != nil || loss.Commits != 0 || loss.Changes {
		t.Errorf("loss %+v, %v", loss, err)
	}
}

func TestABrokenKeptWorktreeKeepsItsBranches(t *testing.T) {
	f := newFixture(t)
	tree, unpushed := f.keep()
	if err := os.Remove(filepath.Join(tree.Path, ".git")); err != nil {
		t.Fatal(err)
	}
	k := f.listKept()[0]
	if _, err := k.Loss(context.Background()); err == nil {
		t.Error("a broken worktree can be removed")
	}
	if _, err := k.Remove(context.Background()); err == nil {
		t.Error("a broken worktree was removed")
	}
	wantAt(t, f.clone, keptBranch, unpushed)
}

func TestKeptIsListedAtTheRecordedPathsAndEachCloneOnce(t *testing.T) {
	f := newFixture(t)
	tree, _ := f.keep()
	root := filepath.Dir(filepath.Dir(filepath.Dir(f.clone)))
	former := filepath.Join(root, "Former", "{owner}", "{repo}")
	other := filepath.Join(root, "Former", "owner", "other")
	git(t, root, "clone", "-q", f.origin, other)
	git(t, other, "branch", "--no-track", "partition/kept/job-2-lease-3", "origin/main")
	// The same clone under a second path.
	linked := filepath.Join(root, "Linked")
	if err := os.Symlink(filepath.Join(root, "Source"), linked); err != nil {
		t.Fatal(err)
	}
	f.worker.config.source = filepath.Join(root, "worker.yaml")
	record, err := json.Marshal([]places{
		f.worker.config.fromFile().places,
		{Repositories: former, WorktreeDir: ".worktrees"},
		{Repositories: filepath.Join(linked, "{owner}", "{repo}"), WorktreeDir: ".worktrees"},
	})
	if err != nil {
		t.Fatal(err)
	}
	write(t, f.worker.config.source+formerSuffix, string(record))

	all := f.listKept()
	if len(all) != 2 || all[0].Repo != "owner/other" || all[1].Repo != "owner/repo" || all[1].Worktree.Path != tree.Path {
		t.Fatalf("listed %+v", all)
	}

	write(t, f.worker.config.source+formerSuffix, "{")
	all, err = ListKept(context.Background(), f.worker.config, false)
	if err == nil || !strings.Contains(err.Error(), "former paths") || len(all) != 1 {
		t.Errorf("listed %+v, %v", all, err)
	}
}

// A worktree on a branch without a commit does not stop the listing.
func TestAKeptWorktreeWithoutACommitIsListed(t *testing.T) {
	f := newFixture(t)
	tree, _ := f.keep()
	git(t, tree.Path, "switch", "-q", "--orphan", "empty")
	k := f.listKept()[0]
	if k.Worktree == nil || k.Worktree.Head != "" || !k.Worktree.CommittedAt.IsZero() {
		t.Fatalf("worktree: %+v", k.Worktree)
	}
	if loss, err := k.Loss(context.Background()); err != nil || loss.Commits != 1 {
		t.Errorf("loss %+v, %v", loss, err)
	}
	if done, err := k.Remove(context.Background()); err != nil || done.Worktree != tree.Path || len(done.Branches) != 1 {
		t.Errorf("removed %+v, %v", done, err)
	}
}
