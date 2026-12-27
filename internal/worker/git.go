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

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	worktreePrefix = "partition-"
	markerSuffix   = ".cleanup"
	// gitTimeout is how long one command of git may take.
	gitTimeout = 2 * time.Minute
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
	git, gh string
	timeout time.Duration
	clone   time.Duration
	log     *slog.Logger

	// worker names the worker in the markers, see workerID.
	worker string
	docker func(ctx context.Context, args ...string) (string, bool, error)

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
	// Repo, Item, Role, Job and Lease name the job in the log, also for a
	// cleanup of a later run. A marker of an earlier version has none.
	Repo  string `json:"repo,omitempty"`
	Item  string `json:"item,omitempty"`
	Role  string `json:"role,omitempty"`
	Job   string `json:"job,omitempty"`
	Lease string `json:"lease,omitempty"`
	// Kept is set before the commits of the session move to a kept branch.
	// From then on the worktree is never removed.
	Kept bool `json:"kept,omitempty"`
	// Worker is who made the worktree and Created when, before its session.
	// Ended is when its containers were first looked for, and Projects are the
	// Compose projects that could not be removed yet.
	Worker   string     `json:"worker,omitempty"`
	Created  time.Time  `json:"created,omitzero"`
	Ended    *time.Time `json:"ended,omitempty"`
	Projects []string   `json:"projects,omitempty"`
	// Settled is set when the worktree itself is done with and only its
	// containers are tried again: a kept one is not detached a second time.
	Settled bool `json:"settled,omitempty"`

	// removed, when set, is what removeContainers said of this worktree.
	removed *bool
}

type logKey struct{}

// logger is the log of the job ctx works for, else that of the repositories.
func (r *repositories) logger(ctx context.Context) *slog.Logger {
	if log, ok := ctx.Value(logKey{}).(*slog.Logger); ok {
		return log
	}
	return r.log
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

// in runs git in dir so that it executes no program the clone names: see
// guard.go.
func (r *repositories) in(ctx context.Context, dir string, args ...string) (string, error) {
	g, err := r.guard(ctx, dir)
	if err != nil {
		return "", err
	}
	return r.guarded(ctx, dir, g, args...)
}

// addWorktree runs the worktree add of args without a checkout and checks the
// files out inside the new worktree. A conditional include of the config can
// name a filter there that does not show in the clone.
func (r *repositories) addWorktree(ctx context.Context, clone string, w *worktree, args []string) error {
	if _, err := r.in(ctx, clone, append([]string{"worktree", "add", "--no-checkout"}, args...)...); err != nil {
		return err
	}
	g, err := r.guard(ctx, w.Path)
	if err != nil {
		return err
	}
	if _, err := r.guarded(ctx, w.Path, g, "reset", "--hard", "--quiet", "--no-recurse-submodules"); err != nil {
		return err
	}
	// Without a checkout git runs no post-checkout hook of the person.
	if !g.hooks["post-checkout"] {
		return nil
	}
	head, err := r.in(ctx, w.Path, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	_, err = r.guarded(ctx, w.Path, g, "hook", "run", "--ignore-missing", "post-checkout", "--", strings.Repeat("0", len(head)), head, "1")
	return err
}

func (r *repositories) has(ctx context.Context, clone, ref string) bool {
	_, err := r.in(ctx, clone, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// ensureClone clones repo into clone when it is missing. For a job with a
// token the clone must bring no login of its own.
func (r *repositories) ensureClone(ctx context.Context, clone, repo string) error {
	const failed = "The repository could not be cloned."
	if _, err := os.Stat(filepath.Join(clone, ".git")); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(clone), 0o755); err != nil {
			return because(failed, err)
		}
		if _, err := tool(ctx, r.clone, filepath.Dir(clone), r.gh, "repo", "clone", repo, clone); err != nil {
			return because(failed, err)
		}
	} else if err != nil {
		return because(failed, err)
	}
	if credentialOf(ctx) == nil {
		return nil
	}
	if err := r.ownLogin(ctx, clone); err != nil {
		return because("The origin of the clone brings a login of its own, which a job with a token does not use.", err)
	}
	return nil
}

// prepare makes the worktree of a job: detached at a commit, on the branch of
// the job when the remote has it, else on a new branch from base. at says where.
func (r *repositories) prepare(ctx context.Context, job protocol.Job, at places) (*worktree, error) {
	s := job.Session
	ctx = context.WithValue(ctx, logKey{}, logs.Context(r.log, jobAttrs(job)...))
	owner, repo, _ := strings.Cut(s.Repo, "/")
	if !repoPattern.MatchString(s.Repo) || repo == "." || repo == ".." {
		return nil, because("The repository of the job is not owner/name.", fmt.Errorf("%q", s.Repo))
	}
	name := worktreePrefix + job.JobID + "-" + job.LeaseID
	if !namePattern.MatchString(name) {
		return nil, because("The ids of the job do not make a directory name.", fmt.Errorf("%q and %q", job.JobID, job.LeaseID))
	}
	clone := at.clone(owner, repo)
	defer r.lock(clone)()
	const outside = "The clone or its worktree directory does not lie below the root of the worker."
	if err := at.within(clone); err != nil {
		return nil, because(outside, err)
	}
	if err := at.within(filepath.Join(clone, at.WorktreeDir)); err != nil {
		return nil, because(outside, err)
	}

	if err := r.ensureClone(ctx, clone, s.Repo); err != nil {
		return nil, err
	}
	r.sweepLocked(ctx, clone, at, new(bool))

	const notABranch = "The ref or the base of the job is not a branch name."
	commit := commitPattern.MatchString(s.Ref)
	for _, branch := range []string{s.Ref, s.Base} {
		if branch == s.Ref && commit {
			continue
		}
		if strings.HasPrefix(branch, "-") {
			return nil, because(notABranch, fmt.Errorf("%q", branch))
		}
		if _, err := r.in(ctx, clone, "check-ref-format", "refs/heads/"+branch); err != nil {
			return nil, because(notABranch, err)
		}
	}
	if _, err := r.in(ctx, clone, "fetch", "--prune", "origin"); err != nil {
		return nil, because("The fetch from origin failed.", err)
	}

	w := &worktree{
		Clone: clone, Path: filepath.Join(clone, at.WorktreeDir, name), PID: os.Getpid(),
		Repo: s.Repo, Item: s.Repo + "#" + s.Item, Role: s.Role, Job: job.JobID, Lease: job.LeaseID,
		Worker: r.worker, Created: time.Now(),
	}
	var add []string
	var start string
	if commit {
		start = s.Ref
		if !r.has(ctx, clone, start) {
			if _, err := r.in(ctx, clone, "fetch", "origin", start); err != nil {
				return nil, because("The commit of the job could not be fetched from origin.", err)
			}
		}
		add = []string{"--detach", w.Path, start}
	} else {
		w.Branch = s.Ref
		start = "refs/remotes/origin/" + s.Ref
		if !r.has(ctx, clone, start) {
			start = "refs/remotes/origin/" + s.Base
		}
		// Resetting the branch must not lose a commit no remote has.
		if err := r.freeBranch(ctx, clone, at, s.Ref, job.JobID+"-"+job.LeaseID); err != nil {
			return nil, err
		}
		flag := "-b"
		if r.has(ctx, clone, "refs/heads/"+s.Ref) {
			flag = "-B"
		}
		add = []string{"--no-track", flag, s.Ref, w.Path, start}
	}
	resolved, err := r.in(ctx, clone, "rev-parse", "--verify", start+"^{commit}")
	if err != nil {
		return nil, because("Origin has neither the ref nor the base of the job.", err)
	}
	w.Start = resolved

	const notWritten = "The worktree directory of the clone could not be written."
	if err := os.MkdirAll(filepath.Dir(w.Path), 0o755); err != nil {
		return nil, because(notWritten, err)
	}
	if err := writeMarker(w); err != nil {
		return nil, because(notWritten, err)
	}
	r.setActive(w.Path, true)
	if err := r.addWorktree(ctx, clone, w, add); err != nil {
		r.setActive(w.Path, false)
		r.removeLocked(context.WithoutCancel(ctx), w, new(bool))
		return nil, because("Git could not add the worktree.", err)
	}
	return w, nil
}

// remove drops the worktree of a finished job. A failure is logged and tried
// again later.
func (r *repositories) remove(ctx context.Context, w *worktree) {
	// Without the lock: other jobs of the clone need not wait for docker. The
	// worktree is still active, so no sweep touches it.
	r.cleanContainers(context.WithValue(ctx, logKey{}, r.jobLogger(w)), w, new(bool))
	defer r.lock(w.Clone)()
	r.setActive(w.Path, false)
	r.removeLocked(ctx, w, new(bool))
}

func (r *repositories) jobLogger(w *worktree) *slog.Logger {
	return logs.Context(r.log,
		slog.String("repo", w.Repo), slog.String("item", w.Item), slog.String("role", w.Role),
		slog.String("job", w.Job), slog.String("lease", w.Lease))
}

// cleanContainers removes the containers of a worktree once and records in the
// marker what is left to try.
func (r *repositories) cleanContainers(ctx context.Context, w *worktree, silent *bool) bool {
	if w.removed != nil {
		return *w.removed
	}
	done := r.removeContainers(ctx, w, silent)
	w.removed = &done
	if !done {
		if err := writeMarker(w); err != nil {
			r.logger(ctx).Warn("worktree marker not written", "worktree", w.Path, "error", err)
		}
	}
	return done
}

func (r *repositories) removeLocked(ctx context.Context, w *worktree, silent *bool) {
	log := r.jobLogger(w)
	ctx = context.WithValue(ctx, logKey{}, log)
	// Before the worktree: a container may hold files of it.
	done := r.cleanContainers(ctx, w, silent)
	if !w.Settled {
		if err := r.tryRemove(ctx, w); err != nil {
			log.Warn("worktree not removed, tried again later", "worktree", w.Path, "error", err)
			return
		}
	}
	// The marker is what brings the next try.
	if !done {
		w.Settled = true
		if err := writeMarker(w); err != nil {
			log.Warn("worktree marker not written", "worktree", w.Path, "error", err)
		}
		return
	}
	if err := os.Remove(w.Path + markerSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Warn("worktree marker not removed", "worktree", w.Path, "error", err)
	}
}

// tryRemove removes a worktree unless it holds unpushed commits. Then these
// get a kept branch, and the worktree stays for the owner, detached. It may
// stop between any two steps and run again.
func (r *repositories) tryRemove(ctx context.Context, w *worktree) error {
	if _, err := os.Stat(w.Path); errors.Is(err, fs.ErrNotExist) {
		_, err := r.in(ctx, w.Clone, "worktree", "prune")
		return err
	} else if err != nil {
		return err
	}
	if !w.Kept {
		args := []string{"rev-list", "--max-count=1", "HEAD"}
		if w.Branch != "" && r.has(ctx, w.Clone, "refs/heads/"+w.Branch) {
			args = append(args, "refs/heads/"+w.Branch)
		}
		unpushed, err := r.in(ctx, w.Path, append(args, "--not", "--remotes", w.Start)...)
		if err != nil {
			return err
		}
		if unpushed == "" {
			_, err = r.in(ctx, w.Clone, "worktree", "remove", "--force", w.Path)
			return err
		}
		w.Kept = true
		if err := writeMarker(w); err != nil {
			return err
		}
	}
	name := strings.TrimPrefix(filepath.Base(w.Path), worktreePrefix)
	if err := r.detach(ctx, w.Clone, w.Path, w.Branch, name); err != nil {
		return err
	}
	r.logger(ctx).Warn("worktree kept: its session left unpushed commits", "worktree", w.Path)
	return nil
}

// sweep retries the cleanups left over in every clone.
func (r *repositories) sweep(ctx context.Context, at places) {
	r.sweepTokens()
	clones, err := filepath.Glob(at.clone("*", "*"))
	if err != nil {
		r.log.Warn("leftover worktrees not looked for", "error", err)
		return
	}
	var silent bool
	for _, clone := range clones {
		unlock := r.lock(clone)
		// Nothing is removed through a link that leaves the root.
		if err := at.within(filepath.Join(clone, at.WorktreeDir)); err != nil {
			r.log.Warn("leftover worktrees not looked for", "clone", clone, "error", err)
		} else {
			r.sweepLocked(ctx, clone, at, &silent)
		}
		unlock()
	}
}

// sweepLocked retries the cleanups left over in one clone. silent says that
// docker did not answer in this pass, and is set when it does not: it is asked
// no more, so that the cost does not grow with the number of markers.
func (r *repositories) sweepLocked(ctx context.Context, clone string, at places, silent *bool) {
	markers, err := filepath.Glob(filepath.Join(clone, at.WorktreeDir, worktreePrefix+"*"+markerSuffix))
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
		if r.isActive(w.Path) || w.inUse() {
			continue
		}
		r.removeLocked(ctx, &w, silent)
	}
}
