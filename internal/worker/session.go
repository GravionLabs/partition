package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/restart"
)

const (
	// effortFlag is how Claude Code takes the effort of a session.
	effortFlag = "--effort"

	maxOutputLine = 8 << 20
	stderrTail    = 8 << 10
)

// shapes tells a session what to write for each result schema.
var shapes = map[string]string{
	protocol.ResultPullRequest: `{"number": <pull request number>, "head_commit": "<full commit id of its head>", ` +
		`"reproduction": {"test": "...", "command": "...", "failure": "..."} or {"no_test": "why"} (only when the task asks for it)}`,
	protocol.ResultVerdict: `{"verdict": "approve" or "changes", "commit": "<full id of the reviewed commit>", ` +
		`"findings": [{"text": "...", "path": "optional", "line": 1 (optional), "kind": "optional, only when the task asks for it"}], ` +
		`"evidence": [{"criterion": "...", "met": true or false, "test": "optional", "path": "optional", "symbol": "optional", "note": "optional"}] ` +
		`(only when the task asks for evidence)}`,
	protocol.ResultCommits: `{"branch": "<branch>", "head_commit": "<full id of its head commit>"}`,
	protocol.ResultReport: `{"entries": [{"kind": "fault" or "improvement", "subject": "at most 200 characters", ` +
		`"events": [<positions of events, at least one>], "figure": "at most 100 characters", "direction": "up" or "down", ` +
		`"size": "at most 100 characters", "text": "at most 1000 characters"}]} with at most 3 entries, none is a good result, ` +
		`and no other field than "summary"`,
	protocol.ResultProposals: `{"proposals": [{"cause": "at most 100 characters", "findings": ["<id of a finding>"], ` +
		`"measure": "gate", "agents", "lesson" or "issue-text", "wording": "at most 2000 characters", ` +
		`"helped": "at most 500 characters"}]}, none is a good result, and no other field than "summary"`,
	protocol.ResultRefinement: `{"verdict": "fine", "changed" or "questions", "text_sha256": "<hash of the title and text you read>", ` +
		`"title": "at most 256 characters", "body": "the complete body, at most 60000 characters", "blockers": ["#12" or "owner/repo#12"], ` +
		`"size": "S", "M" or "L", "same_files": ["#13"], "parts": [{"title": "...", "body": "...", "blockers": ["#12" or "part 1"]}] ` +
		`(optional, 2 to 10), "questions": [{"question": "at most 500 characters", "options": ["at most 500 characters"] (2 to 6), ` +
		`"recommendation": <number of the option, from 1>, "reason": "at most 500 characters"}] (at most 10)} ` +
		`and no other field than "summary"`,
	protocol.ResultRefineAnswers: `{"questions": [{"number": <number of the question>, "state": "answered" or "open", ` +
		`"text": "the decision in one sentence, or what is unclear; one line, at most 500 characters"}], ` +
		`"issues": [{"issue": <number>, "title": "at most 256 characters", "body": "the complete body, at most 60000 characters", ` +
		`"blockers": ["#12" or "owner/repo#12"], "size": "S", "M" or "L", "same_files": ["#13"], ` +
		`"parts": [{"title": "...", "body": "...", "blockers": ["#12" or "part 1"]}] (optional, 2 to 10)}], ` +
		`"new_questions": [{"issue": <number>, "question": "at most 500 characters", "options": ["at most 500 characters"] (2 to 6), ` +
		`"recommendation": <number of the option, from 1>, "reason": "at most 500 characters"}]} and no other field than "summary"`,
	protocol.ResultInvestigation: `{"report": {"summary": "at most 2000 characters", ` +
		`"sections": [{"title": "at most 100 characters", "text": "at most 1500 characters"}] (at most 6), ` +
		`"findings": [{"severity": "critical", "high", "medium" or "low", "security": true or false, "title": "at most 100 characters", ` +
		`"place": "at most 200 characters", "evidence": "at most 600 characters", "proposal": "at most 500 characters"}] (at most 20), ` +
		`"sources": ["at most 300 characters"] (at most 20), "untried": ["at most 200 characters"] (at most 10)}} ` +
		`and no other field than "summary"`,
	protocol.ResultProjectReview: `{"report": {"summary": "at most 2000 characters", ` +
		`"findings": [{"part": "state", "gap", "improvement" or "comparison", "severity": "critical", "high", "medium" or "low", ` +
		`"security": true or false, "title": "at most 100 characters", "evidence": "at most 600 characters", ` +
		`"proposal": "at most 500 characters", "size": "S", "M" or "L", "url": "of a comparison, its page", ` +
		`"path": "of every other part, at most 200 characters", "commit": "of every other part, the full commit id"}] (at most 20), ` +
		`"projects": [{"name": "at most 100 characters", "url": "..."}] (at most 10), ` +
		`"sources": ["at most 300 characters"] (at most 20), "untried": ["at most 200 characters"] (at most 10)}} ` +
		`and no other field than "summary"`,
	protocol.ResultReportCheck: `{"checks": [{"finding": <number of the finding>, "confirmed": true or false, ` +
		`"security": true or false, "note": "at most 200 characters"}]} with one entry per finding, and no other field than "summary"`,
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

func instructions(s protocol.Session, resultFile string, deadline time.Time) string {
	return fmt.Sprintf("You are a session of a partition worker: role %s, item %s of %s, base branch %s. "+
		"Before you end, write your result as one JSON object to the file %s (environment variable PARTITION_RESULT), "+
		"in this shape: %s. Add a field \"summary\" with at most three sentences and no secrets. "+
		"Without a valid result file the session counts as failed. %s",
		s.Role, s.Item, s.Repo, s.Base, resultFile, shapes[s.ResultSchema], stopNotice(s.Role, deadline))
}

// harnessRun is one run of the harness.
type harnessRun struct {
	harness    Harness
	session    protocol.Session
	dir        string // the worktree
	temp       string // holds the result file
	resultFile string
	eventsDir  string
	killAfter  time.Duration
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
	usage    usageCount
	// duration is zero when the harness did not start.
	duration time.Duration
}

func (h harnessRun) command() *exec.Cmd {
	tier := h.harness.Tiers[h.session.Tier]
	model := h.session.Model
	if model == "" {
		model = tier.Model
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose",
		"--add-dir", h.temp, "--append-system-prompt", instructions(h.session, h.resultFile, h.deadline)}
	if model != "" {
		args = append(args, "--model", model)
	}
	if tier.Effort != "" {
		args = append(args, effortFlag, tier.Effort)
	}
	args = append(args, h.harness.Args...)
	args = append(args, tier.Args...)
	cmd := exec.Command(h.harness.Command, args...)
	cmd.Dir = h.dir
	// The prompt goes to stdin: it may be long and stays out of the process list.
	cmd.Stdin = strings.NewReader(h.session.Prompt)
	env := make([]string, 0, len(os.Environ())+3)
	for _, v := range os.Environ() {
		// The database of the dispatcher is not the session's business, nor
		// is the service of the worker: a process it starts is none.
		if !strings.HasPrefix(v, "PARTITION_DATABASE_URL=") && !strings.HasPrefix(v, restart.EnvService+"=") {
			env = append(env, v)
		}
	}
	cmd.Env = append(env, "PARTITION_RESULT="+h.resultFile, "AGENT_EVENTS_DIR="+h.eventsDir, "PARTITION_TIER="+h.session.Tier)
	return cmd
}

// run runs the harness until it ends or ctx does. Then its process group gets
// SIGTERM, and SIGKILL after killAfter.
func (h harnessRun) run(ctx context.Context) harnessEnd {
	var end harnessEnd
	cmd := h.command()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = pipeDelay
	out := &lineWriter{line: func(line []byte) { h.read(line, &end) }}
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
	end.usage.effort = h.harness.Tiers[h.session.Tier].Effort
	pid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = signalGroup(pid, syscall.SIGTERM)
		select {
		case err = <-done:
		case <-time.After(h.killAfter):
			_ = signalGroup(pid, syscall.SIGKILL)
			err = <-done
		}
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
	}
	// Nothing the session started outlives it.
	_ = signalGroup(pid, syscall.SIGKILL)
	ended := time.Now()
	end.err, end.duration = err, ended.Sub(started)
	end.usage.commands.stop(ended)
	if err != nil && end.resetsAt.IsZero() {
		if reset, ok := parseLimit(stderr.String(), time.Now()); ok {
			end.resetsAt = reset
		}
	}
	return end
}

// read takes the tool uses, the limit message, the usage and the time of the
// commands from a line of stream-json.
func (h harnessRun) read(line []byte, end *harnessEnd) {
	var msg struct {
		Type    string `json:"type"`
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		RateLimit struct {
			Status   string `json:"status"`
			ResetsAt int64  `json:"resetsAt"`
		} `json:"rate_limit_info"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	end.usage.read(msg.Type, line)
	end.usage.commands.read(msg.Type, line, time.Now())
	h.course.read(line)
	switch msg.Type {
	case "assistant":
		var content []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		}
		if json.Unmarshal(msg.Message.Content, &content) != nil {
			return
		}
		for _, c := range content {
			if c.Type == "tool_use" && c.Name != "" {
				h.onTool(c.Name)
			}
		}
	case "rate_limit_event":
		if msg.RateLimit.Status == "rejected" {
			end.resetsAt = time.Now().Add(unknownReset)
			if msg.RateLimit.ResetsAt > 0 {
				end.resetsAt = time.Unix(msg.RateLimit.ResetsAt, 0).UTC()
			}
		}
	case "result":
		if msg.IsError && end.resetsAt.IsZero() {
			if reset, ok := parseLimit(msg.Result, time.Now()); ok {
				end.resetsAt = reset
			}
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
