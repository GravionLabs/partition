package worker

// Nothing a session started outlives it (docs/worker.md). Two things prove that
// something belongs to a job, and nothing else is removed: the mark in the
// environment of a process, and a Compose project whose working directory lies
// in the worktree of the job.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// markVariable holds the marks of the sessions a process belongs to, comma
	// separated: a worker that a session started keeps the marks it got.
	markVariable = "PARTITION_SESSION_MARK"

	composeProject    = "com.docker.compose.project"
	composeWorkingDir = "com.docker.compose.project.working_dir"

	dockerTimeout = time.Minute
	// killRounds is how often the processes of a session are looked for again,
	// as one may start another while it is ended.
	killRounds = 10
	killPause  = 100 * time.Millisecond
)

// mark is what the environment of the processes of one session carries.
type mark struct {
	// worker is the same for every run of a worker, and no other worker's.
	worker string
	// pid and run are those of the running worker.
	pid        int
	run        string
	job, lease string
}

func (m mark) String() string {
	return strings.Join([]string{"v1", m.worker, strconv.Itoa(m.pid), m.run, m.job, m.lease}, "/")
}

func parseMark(s string) (mark, bool) {
	f := strings.Split(s, "/")
	if len(f) != 6 || f[0] != "v1" {
		return mark{}, false
	}
	pid, err := strconv.Atoi(f[2])
	return mark{worker: f[1], pid: pid, run: f[3], job: f[4], lease: f[5]}, err == nil
}

// marksIn returns the marks of the entries NAME=value of an environment.
func marksIn(environ []string) []string {
	for _, entry := range environ {
		if value, ok := strings.CutPrefix(entry, markVariable+"="); ok && value != "" {
			return strings.Split(value, ",")
		}
	}
	return nil
}

// workerID names a worker across its runs: by its dispatcher and what the
// dispatcher knows it as. It holds no secret.
func workerID(dispatcher, user, name string) string {
	sum := sha256.Sum256([]byte(dispatcher + "\x00" + user + "\x00" + name))
	return hex.EncodeToString(sum[:8])
}

func newWorkerRun() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// endProcesses ends every process whose marks match, in whatever process group
// or session it is, and reports what only looks left over: a process without a
// mark that works in one of dirs. The process of the worker and those above it
// are never touched.
func (w *Worker) endProcesses(log *slog.Logger, match func(mark) bool, dirs ...string) {
	matches := func(marks []string) bool {
		return slices.ContainsFunc(marks, func(s string) bool {
			m, ok := parseMark(s)
			return ok && match(m)
		})
	}
	ended := map[int]string{}
	refused := map[int]error{}
	var left, others []process
	// The look after the last round says what still runs.
	for round := range killRounds + 1 {
		all, err := w.processes()
		if err != nil {
			log.Warn("left over processes not looked for", "error", err)
			return
		}
		own := ancestors(all, os.Getpid())
		left, others = left[:0], others[:0]
		for _, p := range all {
			switch {
			case own[p.pid]:
			case matches(p.marks):
				left = append(left, p)
			case len(p.marks) == 0 && p.cwd != "" && slices.ContainsFunc(dirs, func(d string) bool { return within(d, p.cwd) }):
				others = append(others, p)
			}
		}
		if len(left) == 0 || round == killRounds {
			break
		}
		for _, p := range left {
			// The handle holds this very process, so that the signal cannot
			// reach another one that got its number after the marks were read.
			handle, err := os.FindProcess(p.pid)
			if err != nil {
				continue
			}
			if now, ok := w.readProcess(p.pid); ok && matches(now.marks) {
				if err := handle.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
					refused[p.pid] = err
				} else {
					ended[p.pid] = p.name
				}
			}
			_ = handle.Release()
		}
		time.Sleep(killPause)
	}
	for _, p := range left {
		delete(ended, p.pid)
		why := "it still runs"
		if err := refused[p.pid]; err != nil {
			why = err.Error()
		}
		log.Warn("left over process not ended", "pid", p.pid, "process", p.name, "error", why)
	}
	for _, pid := range slices.Sorted(maps.Keys(ended)) {
		log.Info("left over process ended", "pid", pid, "process", ended[pid])
	}
	for _, p := range others {
		reason := "its environment has no mark"
		if !p.readable {
			reason = "its environment cannot be read"
		}
		log.Warn("process looks left over, not ended", "pid", p.pid, "process", p.name, "reason", reason)
	}
}

// ancestors are pid and every process above it.
func ancestors(all []process, pid int) map[int]bool {
	parents := map[int]int{}
	for _, p := range all {
		parents[p.pid] = p.ppid
	}
	own := map[int]bool{}
	for pid > 0 && !own[pid] {
		own[pid] = true
		pid = parents[pid]
	}
	return own
}

// sweepProcesses ends what sessions of earlier runs of this worker left behind.
// A run that still lives, of this worker or another one, keeps its processes.
func (w *Worker) sweepProcesses(at places) {
	var dirs []string
	markers, _ := filepath.Glob(filepath.Join(at.clone("*", "*"), at.WorktreeDir, worktreePrefix+"*"+markerSuffix))
	for _, marker := range markers {
		var tree worktree
		data, err := os.ReadFile(marker)
		if err == nil && json.Unmarshal(data, &tree) == nil && tree.Path+markerSuffix == marker &&
			tree.Worker == w.repos.worker && !w.repos.isActive(tree.Path) && !tree.inUse() {
			dirs = append(dirs, tree.Path)
		}
	}
	id, self := w.repos.worker, os.Getpid()
	w.endProcesses(w.log, func(m mark) bool {
		// The same number with another run is a run before an exchange, or one
		// whose number this process got.
		return m.worker == id && m.run != w.runID && (m.pid == self || !alive(m.pid))
	}, dirs...)
}

// within reports whether path is dir or lies below it, with symbolic links
// resolved.
func within(dir, path string) bool {
	if !filepath.IsAbs(dir) || !filepath.IsAbs(path) {
		return false
	}
	root, _, err := resolve(dir)
	if err != nil {
		return false
	}
	real, _, err := resolve(path)
	return err == nil && (real == root || below(root, real))
}

// dockerCommand runs docker; ok is false on a machine without it.
func dockerCommand(ctx context.Context, args ...string) (out string, ok bool, err error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", false, nil
	}
	out, err = tool(ctx, dockerTimeout, "", "docker", args...)
	return out, true, err
}

// container is what the worker reads of docker inspect.
type container struct {
	ID      string `json:"Id"`
	Name    string
	Created time.Time
	Config  struct{ Labels map[string]string }
	Mounts  []struct{ Source string }
}

// containers lists every container; ok is false on a machine without docker.
func (r *repositories) containers(ctx context.Context) (all []container, ok bool, err error) {
	// One may be removed between the list and the look at it.
	for range 2 {
		var ids, out string
		ids, ok, err = r.docker(ctx, "ps", "--all", "--quiet", "--no-trunc")
		if !ok || err != nil || ids == "" {
			return nil, ok, err
		}
		out, ok, err = r.docker(ctx, append([]string{"inspect", "--type", "container", "--format", "{{json .}}"}, strings.Fields(ids)...)...)
		if err != nil {
			continue
		}
		all = all[:0]
		for line := range strings.SplitSeq(out, "\n") {
			var c container
			if err := json.Unmarshal([]byte(line), &c); err != nil {
				return nil, ok, fmt.Errorf("docker inspect: %w", err)
			}
			all = append(all, c)
		}
		return all, ok, nil
	}
	return nil, ok, err
}

// removeContainers removes the Compose projects of a worktree, with their
// containers, networks and volumes. It reports whether nothing is left to try
// again; a failure is logged. When silent is set, docker is not asked, and it
// is set when the containers cannot be listed.
func (r *repositories) removeContainers(ctx context.Context, w *worktree, silent *bool) bool {
	// A marker of an earlier version names no worker: nothing is known of it.
	if w.Worker == "" {
		return true
	}
	log := r.logger(ctx)
	// A link in place of the worktree would lead somewhere else.
	if info, err := os.Lstat(w.Path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		log.Warn("containers not looked for: the worktree is a symbolic link", "worktree", w.Path)
		return true
	}
	// What appears after the first try is not of the session, which had ended.
	// The time is set before docker is asked: it reaches the marker also when
	// the containers cannot be listed.
	var until time.Time
	if w.Ended != nil {
		until = *w.Ended
	} else {
		now := time.Now()
		w.Ended = &now
	}
	later := func(t time.Time) bool { return !until.IsZero() && t.After(until) }

	if *silent {
		return false
	}
	all, ok, err := r.containers(ctx)
	if !ok {
		return true
	}
	if err != nil {
		log.Warn("left over containers not looked for, tried again later", "worktree", w.Path, "error", err)
		*silent = true
		return false
	}

	mine := func(c container) bool {
		dir := c.Config.Labels[composeWorkingDir]
		return dir != "" && within(w.Path, dir)
	}
	// A worker that shares the clone cleans up its own.
	if w.Worker != r.worker {
		left := false
		for _, c := range all {
			if mine(c) {
				left = true
				log.Warn("container looks left over, not removed", "container", strings.TrimPrefix(c.Name, "/"),
					"reason", "another worker made the worktree")
			}
		}
		return !left
	}

	projects := slices.Clone(w.Projects)
	for _, c := range all {
		labels := c.Config.Labels
		switch {
		case mine(c) && !later(c.Created):
			if p := labels[composeProject]; p != "" && !slices.Contains(projects, p) {
				projects = append(projects, p)
			}
		case labels[composeWorkingDir] == "" && !later(c.Created) && (!c.Created.Before(w.Created) ||
			slices.ContainsFunc(c.Mounts, func(m struct{ Source string }) bool { return within(w.Path, m.Source) })):
			log.Warn("container looks left over, not removed", "container", strings.TrimPrefix(c.Name, "/"),
				"reason", "it has no working directory of Compose")
		}
	}

	done := true
	var pending []string
	for _, project := range projects {
		var own []container
		shared := false
		for _, c := range all {
			if c.Config.Labels[composeProject] != project {
				continue
			}
			if mine(c) && !later(c.Created) {
				own = append(own, c)
			} else {
				shared = true
			}
		}
		ok := true
		for _, c := range own {
			name := strings.TrimPrefix(c.Name, "/")
			// --volumes takes the anonymous ones only.
			if _, _, err := r.docker(ctx, "rm", "--force", "--volumes", c.ID); err != nil {
				log.Warn("left over container not removed", "container", name, "project", project, "error", err)
				ok = false
				continue
			}
			log.Info("left over container removed", "container", name, "project", project)
		}
		if shared {
			log.Warn("networks and volumes of a Compose project not removed: it has containers outside the worktree", "project", project)
		} else {
			for _, kind := range []struct{ name, created string }{{"network", "{{json .Created}}"}, {"volume", "{{json .CreatedAt}}"}} {
				ok = r.removeOfProject(ctx, kind.name, kind.created, project, w.Created, until) && ok
			}
		}
		if !ok {
			done = false
			pending = append(pending, project)
		}
	}
	w.Projects = pending
	return done
}

// removeOfProject removes the networks or volumes of a project that were made
// since the worktree: an older one of the same name holds what was there before
// the session, such as the data of a database of the person.
func (r *repositories) removeOfProject(ctx context.Context, kind, format, project string, since, until time.Time) bool {
	log := r.logger(ctx)
	out, _, err := r.docker(ctx, kind, "ls", "--quiet", "--filter", "label="+composeProject+"="+project)
	if err != nil {
		log.Warn("left over "+kind+"s not looked for", "project", project, "error", err)
		return false
	}
	done := true
	for _, id := range strings.Fields(out) {
		var text string
		var created time.Time
		answer, _, err := r.docker(ctx, kind, "inspect", "--format", format, id)
		if err == nil {
			err = json.Unmarshal([]byte(answer), &text)
		}
		if err == nil {
			created, err = time.Parse(time.RFC3339Nano, text)
		}
		switch {
		case err != nil:
		// Docker tells the time of a volume in whole seconds.
		case created.Before(since.Truncate(time.Second)) || !until.IsZero() && created.After(until):
			log.Warn(kind+" looks left over, not removed", kind, id, "project", project, "reason", "it was not made during the session")
			continue
		default:
			_, _, err = r.docker(ctx, kind, "rm", id)
		}
		if err != nil {
			log.Warn("left over "+kind+" not removed", kind, id, "project", project, "error", err)
			done = false
			continue
		}
		log.Info("left over "+kind+" removed", kind, id, "project", project)
	}
	return done
}
