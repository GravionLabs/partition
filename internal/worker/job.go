package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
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
	maxResultBytes = 1 << 20
	// eventAttempts bounds how long events hold back a result.
	eventAttempts = 5
	// maxSentences is how many sentences of a summary the protocol takes.
	maxSentences = 3
)

var (
	errTimeLimit = errors.New("the session reached its time limit")
	errShutdown  = errors.New("the worker stops")
)

// ending is what a job reports.
type ending struct {
	outcome protocol.Outcome
	result  json.RawMessage
	summary string
	// usage is nil when the harness did not run.
	usage *protocol.Usage
}

func failed(summary string) ending {
	return ending{outcome: protocol.OutcomeFailed, summary: summary}
}

// jobLog is the log of one job: its lines name the job, its item and its
// lease in the viewer.
func (w *Worker) jobLog(job protocol.Job) *slog.Logger {
	return logs.Context(w.log, jobAttrs(job)...)
}

func jobAttrs(job protocol.Job) []slog.Attr {
	s := job.Session
	return []slog.Attr{
		slog.String("repo", s.Repo), slog.String("item", s.Repo+"#"+s.Item), slog.String("role", s.Role),
		slog.String("job", job.JobID), slog.String("lease", job.LeaseID),
	}
}

// runJob runs one leased job from the worktree to the result, with the
// settings in force at its start. ctx ends when the worker stops it.
func (w *Worker) runJob(ctx context.Context, job protocol.Job, in inForce) {
	log := w.jobLog(job).With("job", job.JobID, "lease", job.LeaseID)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// gone is closed once the lease is lost.
	gone := make(chan struct{})
	l := &lease{
		client: w.client, asking: w.asking,
		ref: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken},
		onLost: func() {
			log.Warn("lease lost, the session is stopped and nothing more is sent")
			close(gone)
			cancel(errLeaseLost)
		},
	}
	events := newEventLog(l, log)
	note := &progressNote{text: "preparing the worktree"}

	stop := make(chan struct{})
	var keeper sync.WaitGroup
	keeper.Go(func() {
		l.keep(stop, w.timing.heartbeat, w.timing.retry, w.timing.leaseTimeout, note.get, func() { events.flush() })
	})
	defer func() {
		close(stop)
		keeper.Wait()
	}()

	s := job.Session
	events.emit("run.started", "neutral", map[string]any{
		"profiles": []string{profile},
		"host":     map[string]string{"partition.worker": w.config.Name},
		"agent":    map[string]string{"harness": s.Harness, "model": s.Model},
		"subject":  map[string]string{"kind": "issue", "id": s.Item, "title": s.Repo + "#" + s.Item},
		"origin":   map[string]string{"repo": s.Repo},
	})
	events.emit("partition.job", "neutral", map[string]any{
		"partition": map[string]string{"job": job.JobID, "lease": job.LeaseID, "item": s.Item},
	})

	end, tree := w.withToken(ctx, l, job, in, gone, events, note)
	if tree != nil {
		// The result goes first, so a slow cleanup does not hold the lease.
		defer func() {
			w.repos.remove(context.Background(), tree)
			w.recountKept()
		}()
	}
	if l.lost.Load() {
		return
	}

	tone := "success"
	switch end.outcome {
	case protocol.OutcomeFailed:
		tone = "danger"
	case protocol.OutcomeCancelled:
		tone = "warning"
	}
	events.emit("progress", "info", map[string]any{"done": 2, "total": 2, "label": "session ended"})
	events.emit("run.finished", tone, map[string]any{"outcome": end.outcome, "text": end.summary})
	note.set("sending the result")
	for range eventAttempts {
		if events.flush() || l.lost.Load() {
			break
		}
		time.Sleep(w.timing.retry)
	}
	w.report(ctx, l, job, end)
}

// withToken runs the session with the token of the job, when it has one: it is
// kept new while the session runs, and its files go with it.
func (w *Worker) withToken(ctx context.Context, l *lease, job protocol.Job, in inForce, lost <-chan struct{}, events *eventLog, note *progressNote) (ending, *worktree) {
	// A session without tools gets no token, also not one that was sent.
	if job.Session.NoTools != nil {
		return w.sessionWithoutTools(ctx, job, in, lost, events, note), nil
	}
	if job.GitHubToken == nil {
		return w.session(ctx, job, in, lost, events, note)
	}
	log := w.jobLog(job).With("job", job.JobID)
	c, err := w.repos.credential(job.Session.Repo, *job.GitHubToken)
	if err != nil {
		// Never the login of the machine instead.
		log.Error("token of the job not kept", "error", err)
		return failed("The worker could not keep the GitHub token of the job."), nil
	}
	defer w.repos.drop(c)
	events.cleanWith(c.clean)
	stop := make(chan struct{})
	var renewing sync.WaitGroup
	renewing.Go(func() { w.renewToken(stop, l, job.JobID, c, log) })
	defer func() {
		close(stop)
		renewing.Wait()
	}()
	return w.session(withCredential(ctx, c), job, in, lost, events, note)
}

// session prepares the worktree, runs the harness and reads the result. The
// worktree is nil when none was made.
func (w *Worker) session(ctx context.Context, job protocol.Job, in inForce, lost <-chan struct{}, events *eventLog, note *progressNote) (result ending, tree *worktree) {
	s := job.Session
	log := w.jobLog(job).With("job", job.JobID)
	harness, ok := w.harness(s.Harness)
	if !ok {
		return failed("The worker does not have the harness of the job."), nil
	}
	if _, ok := shapes[s.ResultSchema]; !ok {
		return failed("The worker does not know the result schema of the job."), nil
	}
	var err error
	tree, err = w.repos.prepare(ctx, job, w.config.places())
	// It may have cleaned up what an earlier session left.
	w.recountKept()
	if err != nil {
		if errors.Is(context.Cause(ctx), errShutdown) {
			return ending{outcome: protocol.OutcomeCancelled, summary: "The worker stopped before the session started."}, nil
		}
		// The error stays on this machine: it may hold paths or URLs.
		log.Error("worktree not prepared", "error", err)
		return failed("The worker could not prepare the worktree. " + causeOf(err)), nil
	}

	// What the session changes in the clone it shares is named, however it ends.
	defer w.repos.watch(ctx, tree.Clone, log.With("lease", job.LeaseID))()

	temp, err := os.MkdirTemp("", "partition-session-")
	if err != nil {
		log.Error("no temporary directory", "error", err)
		return failed("The worker could not prepare the session."), tree
	}
	defer os.RemoveAll(temp)
	run := harnessRun{
		agent: w.agents[harness.Harness], harness: w.tune(harness, in), inherit: w.config.Inherit, session: s, dir: tree.Path, temp: temp,
		resultFile: filepath.Join(temp, "result.json"), eventsDir: filepath.Join(temp, "events"),
		killAfter: w.timing.killAfter, lost: lost, token: credentialOf(ctx), user: job.User,
	}
	own := mark{worker: w.repos.worker, pid: os.Getpid(), run: w.runID, job: job.JobID, lease: job.LeaseID}
	run.mark = own.String()
	if err := os.Mkdir(run.eventsDir, 0o700); err != nil {
		log.Error("no events directory", "error", err)
		return failed("The worker could not prepare the session."), tree
	}
	events.mu.Lock()
	events.dir = run.eventsDir
	events.mu.Unlock()
	environ, _ := w.config.Inherit.split(os.Environ())
	git, off, err := w.repos.sessionGit(ctx, tree, temp, environ)
	if err != nil {
		log.Error("git settings of the session not made", "error", err)
		return failed("The worker could not prepare the git settings of the session. " + causeOf(err)), tree
	}
	run.git = git
	if len(off) > 0 {
		log.Warn("hooks of the clone are switched off for the session",
			"lease", job.LeaseID, "clone", tree.Clone, "hooks", strings.Join(off, ", "))
	}
	// The last events are read before the directory goes.
	defer func() {
		events.collect()
		events.mu.Lock()
		events.dir = ""
		events.mu.Unlock()
	}()

	tools := 0
	run.onTool = func(name string) {
		tools++
		if len(name) > 100 {
			name = name[:100]
		}
		events.emit("step.started", "info", map[string]any{"step": map[string]any{"name": name, "n": tools}})
		note.set(fmt.Sprintf("tool call %d: %s", tools, name))
	}
	run.course = w.course(job)
	// The named result is what the job reports, however the session ended.
	defer func() { run.course.end(result) }()
	note.set("session running")
	events.emit("progress", "info", map[string]any{"done": 1, "total": 2, "label": "session running"})
	events.flush()

	// The session is told the very time it is stopped at.
	run.deadline = time.Now().Add(in.timeLimit)
	limited, stop := context.WithDeadlineCause(ctx, run.deadline, errTimeLimit)
	defer stop()
	readLast := w.watchQuota(context.WithoutCancel(ctx), log, events)
	end := run.run(limited)
	// Whatever way it ended; the containers go with the worktree.
	w.endProcesses(log, func(m mark) bool { return m == own }, tree.Path)
	atLimit := end.err != nil && !end.resetsAt.IsZero()
	if atLimit {
		w.pulling.Lock()
		w.limits.set(harness, end.resetsAt)
		w.pulling.Unlock()
		// Before the result frees the slot, also for a helper that pulls.
		w.tell()
	}
	// Nothing is sent under a lost lease, so nothing is read for it.
	readLast(!errors.Is(context.Cause(ctx), errLeaseLost))
	// Every way a session ends reports what it used.
	defer func() { result.usage = end.usage }()

	switch {
	case errors.Is(end.err, errTimeLimit):
		return failed("The session reached its time limit and was stopped."), tree
	case errors.Is(end.err, errShutdown):
		return ending{outcome: protocol.OutcomeCancelled, summary: "The worker stopped the session."}, tree
	case atLimit:
		// Nothing is wrong with the work: it runs again on a free account.
		return ending{outcome: protocol.OutcomeCancelled, summary: "The account of the harness is at its limit."}, tree
	case end.err != nil:
		log.Error("session failed", "error", end.err)
		return failed("The session ended with an error."), tree
	}
	data, summary, err := readResult(run.resultFile, s.ResultSchema, run.token.clean)
	if err != nil {
		log.Error("no valid result", "error", err)
		return failed(noResult(s.ResultSchema, err)), tree
	}
	data = w.complete(context.WithoutCancel(ctx), tree, run, data, log)
	return ending{outcome: protocol.OutcomeSucceeded, result: data, summary: summary}, tree
}

// complete adds to the result of a session what the worker knows: the files
// that conflicted, and on the pull request of a job with a token the user of
// its item.
func (w *Worker) complete(ctx context.Context, tree *worktree, run harnessRun, data json.RawMessage, log *slog.Logger) json.RawMessage {
	schema := run.session.ResultSchema
	// What conflicted is what git says, never what the session wrote.
	var conflicts []string
	if schema == protocol.ResultCommits || schema == protocol.ResultPullRequest {
		conflicts = w.repos.conflictFiles(ctx, tree, data, log)
	}
	data = protocol.WithConflictFiles(data, conflicts)
	if run.token != nil && schema == protocol.ResultPullRequest {
		w.nameUser(ctx, run.session.Repo, run.user, run.temp, data, log)
	}
	return data
}

// noResult is what the failed session says. Of a breakdown it says why, so the
// task can name what a body lacks.
func noResult(schema string, err error) string {
	const text = "The session wrote no valid result file."
	if schema != protocol.ResultBreakdown {
		return text
	}
	why := []rune(strings.Join(strings.Fields(err.Error()), " "))
	return text + " " + string(why[:min(len(why), 300)])
}

// readResult reads the result file of a session and splits off its summary.
func readResult(path, schema string, clean func([]byte) []byte) (json.RawMessage, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", errors.New("the result file is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxResultBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxResultBytes {
		return nil, "", errors.New("the result file is too large")
	}
	// Before the check, whose error quotes the file.
	return parseResult(clean(data), schema)
}

// parseResult checks a result of a session against its schema and splits off
// its summary.
func parseResult(data []byte, schema string) (json.RawMessage, string, error) {
	if err := protocol.ValidateResult(schema, data); err != nil {
		return nil, "", err
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, "", err
	}
	var summary string
	_ = json.Unmarshal(object["summary"], &summary)
	delete(object, "summary")
	result, err := json.Marshal(object)
	return result, summary, err
}

// sentenceEnd ends a sentence as the pattern of the summary in
// result.schema.json does.
var sentenceEnd = regexp.MustCompile(`[.!?]+(?:\s+|$)`)

// firstSentences keeps of a summary the three sentences the protocol takes.
func firstSentences(summary string) string {
	ends := sentenceEnd.FindAllStringIndex(summary, maxSentences)
	if len(ends) < maxSentences {
		return summary
	}
	return strings.TrimSpace(summary[:ends[len(ends)-1][1]])
}

// report sends the result until the dispatcher takes or refuses it or the
// lease is lost. When the worker stops, it gives up after a few attempts.
func (w *Worker) report(ctx context.Context, l *lease, job protocol.Job, end ending) {
	log := w.jobLog(job)
	req := &protocol.ResultRequest{Header: header, Lease: l.ref, Outcome: end.outcome, Result: end.result, Summary: end.summary, Usage: end.usage}
	// The usage never costs a session its result.
	if _, err := protocol.Encode(&protocol.ResultRequest{Header: header, Lease: l.ref, Outcome: protocol.OutcomeFailed, Summary: "Usage.", Usage: end.usage}); err != nil {
		log.Warn("usage dropped", "job", job.JobID, "error", err)
		req.Usage = nil
	}
	req.Summary = firstSentences(end.summary)
	// A summary the protocol still refuses, such as an empty one, is replaced.
	if _, err := protocol.Encode(req); err != nil {
		req.Summary = "The session wrote its result."
		if end.outcome != protocol.OutcomeSucceeded {
			req.Summary = "The session did not succeed."
		}
	}
	for attempt := 1; ; attempt++ {
		var resp protocol.ResultResponse
		err := l.send(protocol.PathResult, req, &resp, func() protocol.LeaseStatus { return resp.Status })
		switch {
		case err == nil:
			log.Info("result sent", "job", job.JobID, "outcome", req.Outcome)
			return
		case errors.Is(err, errLeaseLost):
			return
		case hasStatus(err, http.StatusBadRequest):
			log.Error("result refused as invalid", "job", job.JobID, "error", err)
			return
		}
		log.Warn("result not sent, sent again", "job", job.JobID, "error", err)
		if errors.Is(context.Cause(ctx), errShutdown) && attempt >= eventAttempts {
			return
		}
		time.Sleep(w.timing.retry)
	}
}

// progressNote is the note of the next heartbeat.
type progressNote struct {
	mu   sync.Mutex
	text string
}

func (n *progressNote) set(text string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.text = text
}

func (n *progressNote) get() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text
}
