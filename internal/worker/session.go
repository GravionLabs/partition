package worker

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	maxOutputLine = 8 << 20
	stderrTail    = 8 << 10
)

// maxParts is the limit of a split, as the shapes name it.
var maxParts = strconv.Itoa(protocol.MaxRefinementParts)

// shapes tells a session what to write for each result schema.
var shapes = map[string]string{
	protocol.ResultPullRequest: `{"number": <pull request number>, "head_commit": "<full commit id of its head>", ` +
		`"reproduction": {"test": "...", "command": "...", "failure": "..."} or {"no_test": "why"} (only when the task asks for it)}`,
	protocol.ResultVerdict: `{"verdict": "approve" or "changes", "commit": "<full id of the reviewed commit>", ` +
		`"findings": [{"text": "...", "path": "optional", "line": 1 (optional), "kind": "optional, only when the task asks for it"}], ` +
		`"evidence": [{"criterion": "...", "met": true or false, "test": "optional", "path": "optional", "symbol": "optional", "note": "optional", "pictures": ["optional"]}] ` +
		`(only when the task asks for evidence), ` +
		`"repair_issue": "#<number>" (only when the task asks for it), ` +
		`"faults": [{"title": "...", "check": "...", "run": "...", "error": "...", "issue": <number, optional>}] (only when the task asks for it), ` +
		`"red_cause": "merge", "flaky" or "runner" (only when the task asks for it), ` +
		`"notes": [{"text": "...", "path": "optional"}] (optional: what a review saw that does not block), ` +
		`"items": [{"item": <number of the item>, "criteria": [{"criterion": <number>, "result": "works", "fails" or "untried", "done": "what was done"}]}] and ` +
		`"main_path": {"result": "works", "fails" or "untried", "done": "what was done"} (both only when the task asks for them)}`,
	protocol.ResultCommits: `{"branch": "<branch>", "head_commit": "<full id of its head commit>"}`,
	protocol.ResultReport: `{"entries": [{"kind": "fault" or "improvement", "subject": "at most 200 characters", ` +
		`"events": [<positions of events, at least one>], "figure": "at most 100 characters", "direction": "up" or "down", ` +
		`"size": "at most 100 characters", "text": "at most 1000 characters"}]} with at most 3 entries, none is a good result, ` +
		`and no other field than "summary"`,
	protocol.ResultProposals: `{"proposals": [{"cause": "at most 100 characters", "findings": ["<id of a finding>"], ` +
		`"measure": "gate", "agents", "lesson" or "issue-text", "wording": "at most 2000 characters", ` +
		`"helped": "at most 500 characters"}]}, none is a good result, and no other field than "summary"`,
	protocol.ResultBreakdown: `{"issues": [{"title": "at most 256 characters", "body": "the complete body, at most 60000 characters", ` +
		`"blockers": ["#12", "owner/repo#12" or "part 1"]}]} with at most 10 issues, none is a good result, and no other field than "summary"`,
	protocol.ResultRefinement: `{"verdict": "fine", "changed" or "questions", "text_sha256": "<hash of the title and text you read>", ` +
		`"title": "at most 256 characters", "body": "the complete body, at most 60000 characters", "blockers": ["#12" or "owner/repo#12"], ` +
		`"size": "S", "M" or "L", "same_files": ["#13"], "parts": [{"title": "...", "body": "...", "blockers": ["#12" or "part 1"]}] ` +
		`(optional, 2 to ` + maxParts + `), "questions": [{"question": "at most 500 characters", "options": ["at most 500 characters"] (2 to 6), ` +
		`"recommendation": <number of the option, from 1>, "reason": "at most 500 characters"}] (at most 10)} ` +
		`and no other field than "summary"`,
	protocol.ResultRefineAnswers: `{"questions": [{"number": <number of the question>, "state": "answered" or "open", ` +
		`"text": "the decision in one sentence, or what is unclear; one line, at most 500 characters"}], ` +
		`"issues": [{"issue": <number>, "title": "at most 256 characters", "body": "the complete body, at most 60000 characters", ` +
		`"blockers": ["#12" or "owner/repo#12"], "size": "S", "M" or "L", "same_files": ["#13"], ` +
		`"parts": [{"title": "...", "body": "...", "blockers": ["#12" or "part 1"]}] (optional, 2 to ` + maxParts + `)}], ` +
		`"new_questions": [{"issue": <number>, "question": "at most 500 characters", "options": ["at most 500 characters"] (2 to 6), ` +
		`"recommendation": <number of the option, from 1>, "reason": "at most 500 characters"}]} and no other field than "summary"`,
	protocol.ResultInvestigation: `{"report": {"summary": "at most 2000 characters", ` +
		`"sections": [{"title": "at most 100 characters", "text": "at most 1500 characters"}] (at most 6), ` +
		`"findings": [{"severity": "critical", "high", "medium" or "low", "security": true or false, "title": "at most 100 characters", ` +
		`"place": "at most 200 characters", "evidence": "at most 600 characters", "proposal": "at most 500 characters"}] (at most 20), ` +
		`"sources": ["at most 300 characters"] (at most 20), "untried": ["at most 200 characters"] (at most 10)}} ` +
		`and no other field than "summary"`,
	protocol.ResultProjectReview: `{"report": {"summary": "at most 2000 characters", ` +
		`"findings": [{"part": "state", "gap", "improvement", "comparison" or "structure" (at most 5 of "structure"), "severity": "critical", "high", "medium" or "low", ` +
		`"security": true or false, "title": "at most 100 characters", "evidence": "at most 600 characters", ` +
		`"proposal": "at most 500 characters", "size": "S", "M" or "L", "url": "of a comparison, its page", ` +
		`"path": "of every other part, at most 200 characters", "commit": "of every other part, the full commit id"}] (at most 20), ` +
		`"projects": [{"name": "at most 100 characters", "url": "..."}] (at most 10), ` +
		`"sources": ["at most 300 characters"] (at most 20), "untried": ["at most 200 characters"] (at most 10)}} ` +
		`and no other field than "summary"`,
	protocol.ResultReportCheck: `{"checks": [{"finding": <number of the finding>, "confirmed": true or false, ` +
		`"security": true or false, "note": "at most 200 characters"}]} with one entry per finding, and no other field than "summary"`,
	protocol.ResultReleasePoints: `{"points": [{"point": "the point, at most 500 characters", "holds": true or false, ` +
		`"saw": "what you saw, at most 2000 characters"}]} with at least one and at most 100 entries, and no other field than "summary"`,
	protocol.ResultCandidateReport: `{"commit": "<full id of the tried commit>", "items": [{"item": <number of the item>, "criteria": ` +
		`[{"criterion": <number in the given list>, "result": "works", "fails" or "untried", "done": "what was done"}]}], ` +
		`"faults": [{"title": "...", "steps": "...", "expected": "...", "observed": "...", "item": <optional>, ` +
		`"criterion": <optional>, "issue": <optional>}]} and no other field than "summary"`,
}

// stopNotice tells a session when it is stopped, and one that may write to a
// branch what that costs it.
func stopNotice(role string, deadline time.Time) string {
	notice := "You are stopped at " + deadline.UTC().Format(time.RFC3339) + " (UTC)"
	switch role {
	case flow.RoleImplement, flow.RoleFix, flow.RoleRepair:
		notice += "; what is not pushed by then is lost to the next session"
	}
	return notice + "."
}

// instructions is what a session is told beside its task. user, set for a job
// with a token, is who its pull request names.
func instructions(s protocol.Session, resultFile string, deadline time.Time, user string) string {
	named := ""
	if user != "" && s.ResultSchema == protocol.ResultPullRequest {
		named = " Put the line \"" + userLine(user) + "\" into the description of the pull request."
	}
	return fmt.Sprintf("You are a session of a partition worker: role %s, item %s of %s, base branch %s. "+
		"Before you end, write your result as one JSON object to the file %s (environment variable PARTITION_RESULT), "+
		"in this shape: %s. Add a field \"summary\" with at most three sentences and no secrets. "+
		"Without a valid result file the session counts as failed. %s",
		s.Role, s.Item, s.Repo, s.Base, resultFile, shapes[s.ResultSchema], stopNotice(s.Role, deadline)) + named
}

// harnessRun is one run of the harness.
type harnessRun struct {
	// agent is the coding agent of the harness; nil is Claude Code.
	agent      codingAgent
	harness    Harness
	inherit    Inherit
	session    protocol.Session
	dir        string // the worktree
	temp       string // holds the result file
	resultFile string
	eventsDir  string
	killAfter  time.Duration
	// lost is closed once the lease is lost.
	lost <-chan struct{}
	// token is that of the job, nil for one without; user is who the item
	// belongs to.
	token *credential
	user  string
	// git are the variables under which git runs nothing the clone names, see
	// sessiongit.go.
	git []string
	// mark goes to the environment of the session; "" sets none.
	mark string
	// deadline is when the session is stopped for its time limit.
	deadline time.Time
	// onTool is called for each tool the session uses.
	onTool func(name string)
	// course sends the course of the session to the viewer; nil does not.
	course *course
}

// harnessEnd is how a run of the harness ended.
type harnessEnd struct {
	err error
	// resetsAt is set when the output says the account is at its limit.
	resetsAt time.Time
	// usage is nil when the harness did not start.
	usage *protocol.Usage
}

// start prepares the session of the coding agent and the process that runs it,
// with the environment of a session.
func (h harnessRun) start() (agentSession, *exec.Cmd) {
	tier := h.harness.Tiers[h.session.Tier]
	model := h.session.Model
	if model == "" {
		model = tier.Model
	}
	agent := h.agent
	if agent == nil {
		agent = claudeCode{}
	}
	session := agent.start(sessionStart{
		harness: h.harness, tier: tier, model: model, dir: h.dir, temp: h.temp,
		prompt: h.session.Prompt, instructions: instructions(h.session, h.resultFile, h.deadline, h.named()),
	})
	cmd := session.command()
	env, _ := h.inherit.split(os.Environ())
	cmd.Env = append(env, "PARTITION_RESULT="+h.resultFile, "AGENT_EVENTS_DIR="+h.eventsDir, "PARTITION_TIER="+h.session.Tier)
	// The last value of a name counts, so these go over the inherited ones.
	cmd.Env = append(cmd.Env, h.git...)
	if h.mark != "" {
		marks := append(marksIn(os.Environ()), h.mark)
		cmd.Env = append(cmd.Env, markVariable+"="+strings.Join(marks, ","))
	}
	// Last: it goes over the inherited logins and the git settings above.
	cmd.Env = h.token.apply(cmd.Env)
	return session, cmd
}

// named is the user a pull request of the job names: with a token it has the
// session app as its author.
func (h harnessRun) named() string {
	if h.token == nil {
		return ""
	}
	return h.user
}

func (h harnessRun) command() *exec.Cmd {
	_, cmd := h.start()
	return cmd
}

// stop ends a running harness and returns what waiting for it gave. Its
// process group gets SIGTERM; then, or at once when the lease is lost, it and
// all it started get SIGKILL.
func (h harnessRun) stop(pid int, done <-chan error) error {
	select {
	case <-h.lost:
	default:
		_ = signalGroup(pid, syscall.SIGTERM)
		select {
		case err := <-done:
			return err
		case <-h.lost:
		case <-time.After(h.killAfter):
		}
	}
	killTree(pid)
	return <-done
}

// run runs the harness until it ends or ctx does. Then its process group gets
// SIGTERM, and SIGKILL after killAfter. Once the lease is lost it gets SIGKILL
// at once, as do the commands it runs in groups of their own: another session
// may have the job, and this one must push nothing.
func (h harnessRun) run(ctx context.Context) harnessEnd {
	session, cmd := h.start()
	return h.process(ctx, session, cmd, func(line []byte) { h.read(session, line) })
}

// process runs the command of a session as run says and hands each line of its
// output to read.
func (h harnessRun) process(ctx context.Context, session agentSession, cmd *exec.Cmd, read func([]byte)) harnessEnd {
	var end harnessEnd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = pipeDelay
	out := &lineWriter{line: read}
	stderr := &tailWriter{max: stderrTail}
	cmd.Stdout, cmd.Stderr = out, stderr
	if ctx.Err() != nil {
		end.err = context.Cause(ctx)
		return end
	}
	if err := cmd.Start(); err != nil {
		end.err = err
		return end
	}
	started := time.Now()
	pid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		err = h.stop(pid, done)
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
	}
	// The group at once; what left it is ended by its mark (leftovers.go).
	_ = signalGroup(pid, syscall.SIGKILL)
	ended := time.Now()
	end.err = err
	end.usage = session.usage(started, ended)
	if reset, ok := session.limit(err != nil, stderr.String()); ok {
		end.resetsAt = reset
	}
	return end
}

// read hands the events of a line of the output to the course and the worker.
func (h harnessRun) read(session agentSession, line []byte) {
	// Also out of what the course sends to the viewer.
	for _, e := range session.events(h.token.clean(line)) {
		h.course.take(e)
		if e.Type == eventStepStarted {
			h.onTool(e.Step.Name)
		}
	}
}

// lineWriter calls line for each line written; an overlong one is skipped.
type lineWriter struct {
	line func([]byte)
	buf  []byte
	skip bool
}

func (w *lineWriter) Write(p []byte) (int, error) {
	n := len(p)
	for {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			break
		}
		if !w.skip {
			w.line(append(w.buf, p[:i]...))
		}
		w.buf, w.skip, p = w.buf[:0], false, p[i+1:]
	}
	if len(w.buf)+len(p) > maxOutputLine {
		w.buf, w.skip = w.buf[:0], true
	} else if !w.skip {
		w.buf = append(w.buf, p...)
	}
	return n, nil
}

// tailWriter keeps the end of what is written.
type tailWriter struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (w *tailWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	if len(w.buf) > w.max {
		w.buf = w.buf[len(w.buf)-w.max:]
	}
	return len(p), nil
}

func (w *tailWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.buf)
}
