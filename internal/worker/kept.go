package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// keptPrefix begins the local branches that hold the commits a session left
// unpushed.
const keptPrefix = "partition/kept/"

// causeError is a failed preparation. The cause is a fixed sentence without a
// path, URL or output of git, so it may leave the machine; the error may not.
type causeError struct {
	cause string
	err   error
}

func (e *causeError) Error() string {
	if e.err == nil {
		return e.cause
	}
	return e.cause + " " + e.err.Error()
}

func (e *causeError) Unwrap() error { return e.err }

func because(cause string, err error) error { return &causeError{cause, err} }

// causeOf is the sentence about err that may leave the machine.
func causeOf(err error) string {
	var c *causeError
	if errors.As(err, &c) {
		return c.cause
	}
	return "The log of the worker holds the cause."
}

// writeMarker writes the marker of w in one step, so no reader sees half of it.
func writeMarker(w *worktree) error {
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return replaceFile(w.Path+markerSuffix, data)
}

func replaceFile(path string, data []byte) error {
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

// keepCommits makes sure that each commit is reachable from a remote or from
// a kept branch. It only adds branches and moves nothing.
func (r *repositories) keepCommits(ctx context.Context, clone, name string, commits ...string) error {
	for _, commit := range commits {
		loose, err := r.in(ctx, clone, "rev-list", "--max-count=1", commit, "--not", "--remotes", "--glob=refs/heads/"+keptPrefix+"*")
		if err != nil {
			return err
		}
		if loose == "" {
			continue
		}
		branch, err := r.keptBranch(ctx, clone, name, commit)
		if err != nil {
			return err
		}
		r.logger(ctx).Warn("unpushed commits kept", "clone", clone, "branch", branch, "commit", commit)
	}
	return nil
}

// keptBranch creates the kept branch of name at commit. A branch of that name
// at another commit is left alone, and the next free name is taken.
func (r *repositories) keptBranch(ctx context.Context, clone, name, commit string) (string, error) {
	for n := 1; n <= 100; n++ {
		branch := keptPrefix + name
		if n > 1 {
			branch = fmt.Sprintf("%s-%d", branch, n)
		}
		ref := "refs/heads/" + branch
		if r.has(ctx, clone, ref) {
			at, err := r.in(ctx, clone, "rev-parse", "--verify", ref+"^{commit}")
			if err != nil {
				return "", err
			}
			if at == commit {
				return branch, nil
			}
			continue
		}
		// The empty old value makes git refuse a ref that exists by now.
		if _, err := r.in(ctx, clone, "update-ref", ref, commit, ""); err != nil {
			return "", err
		}
		return branch, nil
	}
	return "", fmt.Errorf("no free name for the kept branch of %s", name)
}

// operationFiles name the branch a rebase or bisect began on. Git counts that
// branch as in use although HEAD is detached.
var operationFiles = []string{"rebase-merge/head-name", "rebase-apply/head-name", "BISECT_START"}

// operations returns the operation files of a worktree. It fails when path is
// not the top of a worktree: git would then act on the clone around it.
func (r *repositories) operations(ctx context.Context, path string) ([]string, error) {
	args := []string{"rev-parse", "--show-toplevel"}
	for _, file := range operationFiles {
		args = append(args, "--git-path", file)
	}
	out, err := r.in(ctx, path, args...)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(out, "\n")
	if len(lines) != len(operationFiles)+1 {
		return nil, fmt.Errorf("unexpected answer about the worktree %s", path)
	}
	if !sameFile(lines[0], path) {
		return nil, fmt.Errorf("%s is not a worktree", path)
	}
	files := lines[1:]
	for i, file := range files {
		if !filepath.IsAbs(file) {
			files[i] = filepath.Join(path, file)
		}
	}
	return files, nil
}

// begunOn reports whether an operation file names branch.
func begunOn(file, branch string) bool {
	data, err := os.ReadFile(file)
	return err == nil && branch != "" && strings.TrimPrefix(strings.TrimSpace(string(data)), "refs/heads/") == branch
}

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// detach frees branch from a worktree whose session ended. First every
// unpushed commit of HEAD and of the branch gets a kept branch, then HEAD is
// detached where it is. Index, files and a merge, rebase or bisect under way
// stay as they are, which git checkout --detach would refuse.
func (r *repositories) detach(ctx context.Context, clone, path, branch, name string) error {
	files, err := r.operations(ctx, path)
	if err != nil {
		return err
	}
	head, err := r.in(ctx, path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return err
	}
	commits, tip := []string{head}, ""
	if ref := "refs/heads/" + branch; branch != "" && r.has(ctx, clone, ref) {
		if tip, err = r.in(ctx, clone, "rev-parse", "--verify", ref+"^{commit}"); err != nil {
			return err
		}
		commits = append(commits, tip)
	}
	if err := r.keepCommits(ctx, clone, name, commits...); err != nil {
		return err
	}
	if _, err := r.in(ctx, path, "update-ref", "--no-deref", "HEAD", head, head); err != nil {
		return err
	}
	for _, file := range files {
		if !begunOn(file, branch) {
			continue
		}
		// What git itself writes when these begin on a detached HEAD.
		start := "detached HEAD"
		if filepath.Base(file) == "BISECT_START" {
			if start = tip; tip == "" {
				start = head
			}
		}
		if err := replaceFile(file, []byte(start+"\n")); err != nil {
			return err
		}
	}
	return nil
}

// user is a worktree that uses a branch.
type user struct {
	path string
	// own is set for a worktree of partition.
	own bool
}

// users returns the worktrees git counts as using branch.
func (r *repositories) users(ctx context.Context, clone string, at places, branch string) ([]user, error) {
	out, err := r.in(ctx, clone, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(clone, at.WorktreeDir)
	var found []user
	for entry := range strings.SplitSeq(out, "\n\n") {
		var path string
		uses, detached := false, false
		for line := range strings.SplitSeq(entry, "\n") {
			key, value, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				path = value
			case "branch":
				uses = value == "refs/heads/"+branch
			case "detached":
				detached = true
			}
		}
		if detached {
			// A broken worktree is no reason to fail: git still refuses the
			// branch when it is in use there.
			files, _ := r.operations(ctx, path)
			for _, file := range files {
				uses = uses || begunOn(file, branch)
			}
		}
		if !uses {
			continue
		}
		u := user{path: path}
		name := filepath.Base(path)
		if strings.HasPrefix(name, worktreePrefix) && sameFile(filepath.Dir(path), dir) {
			// Git resolves links in its paths; markers do not.
			u = user{path: filepath.Join(dir, name), own: true}
		} else if _, err := os.Stat(path + markerSuffix); err == nil && strings.HasPrefix(name, worktreePrefix) {
			// Of a worktree directory that was in force before.
			u = user{path: path, own: true}
		}
		found = append(found, u)
	}
	return found, nil
}

// running reports whether the session of a worktree of partition may still
// run, in this process or in another one. Every worktree has a marker until
// its session ended and its cleanup is done.
func (r *repositories) running(path string) bool {
	if r.isActive(path) {
		return true
	}
	data, err := os.ReadFile(path + markerSuffix)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	var w worktree
	if err != nil || json.Unmarshal(data, &w) != nil {
		return true
	}
	// The marker names the path as the session has it, which git may resolve.
	return r.isActive(w.Path) || w.inUse()
}

// inUse reports whether another running worker made the worktree.
func (w *worktree) inUse() bool { return w.PID != os.Getpid() && alive(w.PID) }

// freeBranch makes branch ready to be reset: no worktree uses it and none of
// its commits is only there. name names the kept branch of commits that no
// worktree of partition has. It changes nothing when it may not free every
// worktree.
func (r *repositories) freeBranch(ctx context.Context, clone string, at places, branch, name string) error {
	const notKept = "The unpushed commits on the branch could not be moved to a kept branch."
	users, err := r.users(ctx, clone, at, branch)
	if err != nil {
		return because("The worktrees of the clone could not be listed.", err)
	}
	for _, u := range users {
		if !u.own {
			return because("The branch is checked out in a worktree that partition did not make.", errors.New(u.path))
		}
		if r.running(u.path) {
			return because("Another session on this machine still uses the branch.", errors.New(u.path))
		}
	}
	for _, u := range users {
		if _, err := os.Stat(u.path); errors.Is(err, fs.ErrNotExist) {
			// Removed by hand: only the entry of git is left.
			if _, err := r.in(ctx, clone, "worktree", "remove", "--force", u.path); err != nil {
				return because("A removed worktree still holds the branch.", err)
			}
			continue
		}
		kept := strings.TrimPrefix(filepath.Base(u.path), worktreePrefix)
		if err := r.detach(ctx, clone, u.path, branch, kept); err != nil {
			return because(notKept, err)
		}
	}
	if ref := "refs/heads/" + branch; r.has(ctx, clone, ref) {
		tip, err := r.in(ctx, clone, "rev-parse", "--verify", ref+"^{commit}")
		if err == nil {
			err = r.keepCommits(ctx, clone, name, tip)
		}
		if err != nil {
			return because(notKept, err)
		}
	}
	return nil
}
