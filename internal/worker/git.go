package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	worktreePrefix = "partition-"
	markerSuffix   = ".cleanup"
)

var (
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	commitPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	namePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// repositories makes and removes the worktrees of the jobs. A marker file
// beside each worktree names it until it is removed, so a failed cleanup, or
// that of a worker that died, is tried again.
type repositories struct {
	pattern     string
	worktreeDir string
	git, gh     string
	timeout     time.Duration
	clone       time.Duration
	log         *slog.Logger

	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	active map[string]bool
}

// worktree is one prepared checkout; it is also the content of its marker.
type worktree struct {
	Clone  string `json:"clone"`
	Path   string `json:"path"`
	Branch string `json:"branch,omitempty"`
	// Start is the commit the session started at.
	Start string `json:"start"`
	PID   int    `json:"pid"`
}

// lock serializes the git commands of one clone.
func (r *repositories) lock(clone string) func() {
	r.mu.Lock()
	if r.locks == nil {
		r.locks, r.active = map[string]*sync.Mutex{}, map[string]bool{}
	}
	l := r.locks[clone]
	if l == nil {
		l = &sync.Mutex{}
		r.locks[clone] = l
	}
	r.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (r *repositories) setActive(path string, active bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if active {
		r.active[path] = true
	} else {
		delete(r.active, path)
	}
}

func (r *repositories) isActive(path string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active[path]
}

func (r *repositories) cloneDir(owner, repo string) string {
	return strings.NewReplacer("{owner}", owner, "{repo}", repo).Replace(r.pattern)
}

func (r *repositories) in(ctx context.Context, dir string, args ...string) (string, error) {
	return tool(ctx, r.timeout, dir, r.git, args...)
}

func (r *repositories) has(ctx context.Context, clone, ref string) bool {
	_, err := r.in(ctx, clone, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// prepare makes the worktree of a job: detached at a commit, on the branch of
// the job when the remote has it, else on a new branch from base.
func (r *repositories) prepare(ctx context.Context, job protocol.Job) (*worktree, error) {
	s := job.Session
	owner, repo, _ := strings.Cut(s.Repo, "/")
	if !repoPattern.MatchString(s.Repo) || repo == "." || repo == ".." {
		return nil, fmt.Errorf("repository %q is not owner/name", s.Repo)
	}
	name := worktreePrefix + job.JobID + "-" + job.LeaseID
	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("ids %q and %q do not make a directory name", job.JobID, job.LeaseID)
	}
	clone := r.cloneDir(owner, repo)
	defer r.lock(clone)()

	if _, err := os.Stat(filepath.Join(clone, ".git")); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(clone), 0o755); err != nil {
			return nil, err
		}
		if _, err := tool(ctx, r.clone, filepath.Dir(clone), r.gh, "repo", "clone", s.Repo, clone); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	r.sweepLocked(ctx, clone)

	commit := commitPattern.MatchString(s.Ref)
	for _, branch := range []string{s.Ref, s.Base} {
		if branch == s.Ref && commit {
			continue
		}
		if strings.HasPrefix(branch, "-") {
			return nil, fmt.Errorf("%q is not a branch name", branch)
		}
		if _, err := r.in(ctx, clone, "check-ref-format", "refs/heads/"+branch); err != nil {
			return nil, fmt.Errorf("%q is not a branch name: %w", branch, err)
		}
	}
	if _, err := r.in(ctx, clone, "fetch", "--prune", "origin"); err != nil {
		return nil, err
	}

	w := &worktree{Clone: clone, Path: filepath.Join(clone, r.worktreeDir, name), PID: os.Getpid()}
	var add []string
	var start string
	if commit {
		start = s.Ref
		if !r.has(ctx, clone, start) {
			if _, err := r.in(ctx, clone, "fetch", "origin", start); err != nil {
				return nil, err
			}
		}
		add = []string{"worktree", "add", "--detach", w.Path, start}
	} else {
		w.Branch = s.Ref
		start = "refs/remotes/origin/" + s.Ref
		if !r.has(ctx, clone, start) {
			start = "refs/remotes/origin/" + s.Base
		}
		flag := "-b"
		if local := "refs/heads/" + s.Ref; r.has(ctx, clone, local) {
			// Resetting the branch must not lose a commit no remote has.
			unpushed, err := r.in(ctx, clone, "rev-list", "--max-count=1", local, "--not", "--remotes")
			if err != nil {
				return nil, err
			}
			if unpushed != "" {
				return nil, fmt.Errorf("local branch %s of %s holds unpushed commits", s.Ref, clone)
			}
			flag = "-B"
		}
		add = []string{"worktree", "add", "--no-track", flag, s.Ref, w.Path, start}
	}
	resolved, err := r.in(ctx, clone, "rev-parse", "--verify", start+"^{commit}")
	if err != nil {
		return nil, err
	}
	w.Start = resolved

	if err := os.MkdirAll(filepath.Dir(w.Path), 0o755); err != nil {
		return nil, err
	}
	data, err := json.Marshal(w)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(w.Path+markerSuffix, data, 0o600); err != nil {
		return nil, err
	}
	r.setActive(w.Path, true)
	if _, err := r.in(ctx, clone, add...); err != nil {
		r.setActive(w.Path, false)
		r.removeLocked(context.WithoutCancel(ctx), w)
		return nil, err
	}
	return w, nil
}

// remove drops the worktree of a finished job. A failure is logged and tried
// again later.
func (r *repositories) remove(ctx context.Context, w *worktree) {
	defer r.lock(w.Clone)()
	r.setActive(w.Path, false)
	r.removeLocked(ctx, w)
}

func (r *repositories) removeLocked(ctx context.Context, w *worktree) {
	if err := r.tryRemove(ctx, w); err != nil {
		r.log.Warn("worktree not removed, tried again later", "worktree", w.Path, "error", err)
		return
	}
	if err := os.Remove(w.Path + markerSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.log.Warn("worktree marker not removed", "worktree", w.Path, "error", err)
	}
}

// tryRemove removes a worktree unless it holds unpushed commits, which keeps
// it for the owner.
func (r *repositories) tryRemove(ctx context.Context, w *worktree) error {
	if _, err := os.Stat(w.Path); errors.Is(err, fs.ErrNotExist) {
		_, err := r.in(ctx, w.Clone, "worktree", "prune")
		return err
	} else if err != nil {
		return err
	}
	args := []string{"rev-list", "--max-count=1", "HEAD"}
	if w.Branch != "" && r.has(ctx, w.Clone, "refs/heads/"+w.Branch) {
		args = append(args, "refs/heads/"+w.Branch)
	}
	unpushed, err := r.in(ctx, w.Path, append(args, "--not", "--remotes", w.Start)...)
	if err != nil {
		return err
	}
	if unpushed != "" {
		r.log.Warn("worktree kept: it holds unpushed commits", "worktree", w.Path)
		return nil
	}
	_, err = r.in(ctx, w.Clone, "worktree", "remove", "--force", w.Path)
	return err
}

// sweep retries the cleanups left over in every clone.
func (r *repositories) sweep(ctx context.Context) {
	clones, err := filepath.Glob(r.cloneDir("*", "*"))
	if err != nil {
		r.log.Warn("leftover worktrees not looked for", "error", err)
		return
	}
	for _, clone := range clones {
		unlock := r.lock(clone)
		r.sweepLocked(ctx, clone)
		unlock()
	}
}

func (r *repositories) sweepLocked(ctx context.Context, clone string) {
	markers, err := filepath.Glob(filepath.Join(clone, r.worktreeDir, worktreePrefix+"*"+markerSuffix))
	if err != nil {
		return
	}
	for _, marker := range markers {
		data, err := os.ReadFile(marker)
		var w worktree
		if err == nil {
			err = json.Unmarshal(data, &w)
		}
		if err != nil || w.Path+markerSuffix != marker || w.Clone != clone {
			r.log.Warn("worktree marker ignored", "marker", marker, "error", err)
			continue
		}
		// Another running worker still uses its worktrees.
		if r.isActive(w.Path) || (w.PID != os.Getpid() && alive(w.PID)) {
			continue
		}
		r.removeLocked(ctx, &w)
	}
}
