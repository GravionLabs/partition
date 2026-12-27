package worker

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/logs/logstest"
	"github.com/GravionLabs/partition/internal/protocol"
)

// scriptedKind is the kind of harness the tests register beside Claude Code.
const scriptedKind = "scripted"

func init() { codingAgents[scriptedKind] = scriptedAgent{} }

// scriptedAgent is a coding agent of the tests that is not Claude Code: a shell
// script that writes events in the agent-events form, one a line. Without a
// script of its own it runs the command of the harness.
type scriptedAgent struct {
	script string
	// started is what the last session was started with.
	started *sessionStart
}

func (a scriptedAgent) check(Harness) error { return nil }

func (scriptedAgent) efforts() []string { return []string{"some"} }

func (scriptedAgent) fixes(Harness, string) (bool, bool) { return false, false }

func (a scriptedAgent) start(s sessionStart) agentSession {
	if a.started != nil {
		*a.started = s
	}
	return &scriptedSession{sessionStart: s, script: a.script}
}

type scriptedSession struct {
	sessionStart
	script  string
	atLimit bool
}

func (s *scriptedSession) command() *exec.Cmd {
	cmd := exec.Command(s.harness.Command)
	if s.script != "" {
		cmd = exec.Command("/bin/sh", "-c", s.script)
	}
	cmd.Dir = s.dir
	cmd.Stdin = strings.NewReader(s.prompt)
	return cmd
}

func (s *scriptedSession) events(line []byte) []agentEvent {
	if string(line) == "at limit" {
		s.atLimit = true
		return nil
	}
	var e agentEvent
	if json.Unmarshal(line, &e) != nil {
		return nil
	}
	return []agentEvent{e}
}

func (s *scriptedSession) usage(time.Time, time.Time) *protocol.Usage {
	turns, ms := int64(7), int64(1)
	return &protocol.Usage{Turns: &turns, DurationMS: &ms}
}

func (s *scriptedSession) limit(failed bool, _ string) (time.Time, bool) {
	return time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), s.atLimit && failed
}

func TestTheWorkerRunsAnyCodingAgentOfTheInterface(t *testing.T) {
	viewer := logstest.New(t)
	f := newFixture(t)
	var started sessionStart
	f.worker.agents = map[string]codingAgent{"claude": scriptedAgent{started: &started, script: `
echo '{"Type":"partition.text","Text":"Looking."}'
echo '{"Type":"step.started","Step":{"Name":"shell"},"Call":"c1","Input":{"do":"it"}}'
echo '{"Type":"step.finished","Call":"c1","Output":"nothing is known of this"}'
echo '{"Type":"run.finished","Text":"The end."}'
echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789","summary":"Done."}' > "$PARTITION_RESULT"
`}}
	flush := viewerLog(t, f, viewer)
	f.run(job("the prompt"))
	flush()

	if started.prompt != "the prompt" || started.model != "tier-model" || !strings.Contains(started.dir, "partition-job-17") ||
		!strings.Contains(started.instructions, "PARTITION_RESULT") {
		t.Errorf("started = %+v", started)
	}
	result := f.result()
	if result.Outcome != protocol.OutcomeSucceeded || result.Usage == nil || *result.Usage.Turns != 7 {
		t.Errorf("result = %+v", result)
	}
	var steps []any
	for _, e := range f.dispatcher.events() {
		if e["type"] == "step.started" {
			steps = append(steps, e["step"].(map[string]any)["name"])
		}
	}
	if !slices.Equal(steps, []any{"shell"}) {
		t.Errorf("steps = %v", steps)
	}
	viewer.Want("session text", map[string]string{"text": "Looking."})
	viewer.Want("session tool call", map[string]string{"tool": "shell", "input": `{"do":"it"}`})
	// An event that does not say the output is safe does not get it sent.
	viewer.Want("session tool result", map[string]string{"output": notSent})
	viewer.Want("session end", map[string]string{"text": "The end."})
}

func TestTheLimitOfACodingAgentMarksTheAccount(t *testing.T) {
	f := newFixture(t)
	f.worker.agents = map[string]codingAgent{"claude": scriptedAgent{script: "echo 'at limit'; exit 1"}}
	f.run(job("p"))
	if r := f.result(); r.Outcome != protocol.OutcomeCancelled {
		t.Errorf("result = %+v", r)
	}
	accounts := f.worker.limits.accounts(f.worker.config.Harnesses, time.Now())
	if !accounts[0].AtLimit || accounts[0].ResetsAt.Year() != 2100 {
		t.Errorf("accounts = %+v", accounts)
	}
}

func TestWorkerYAMLAcceptsOnlyARegisteredKindOfHarness(t *testing.T) {
	t.Parallel()
	document := smallestDocument(t)
	harness := document["harnesses"].([]any)[0].(map[string]any)
	harness["harness"] = scriptedKind
	c, err := loadDocument(t, document)
	if err != nil || c.Harnesses[0].Harness != scriptedKind || c.Harnesses[0].Command != scriptedKind {
		t.Fatalf("%v: %+v", err, c.Harnesses)
	}
	harness["harness"] = "other"
	_, err = loadDocument(t, document)
	want := `harness "other" is not a registered kind, known: claude, codex, scripted`
	if err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("error = %v, want %q", err, want)
	}
}

// A harness of another kind that worker.yaml names runs a job, with nothing of
// the worker replaced.
func TestTheWorkerRunsTheHarnessThatWorkerYAMLNames(t *testing.T) {
	f := newFixture(t)
	command := filepath.Join(t.TempDir(), "agent")
	script(t, command, `#!/bin/sh
echo '{"Type":"step.started","Step":{"Name":"shell"},"Call":"c1"}'
echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789","summary":"Done."}' > "$PARTITION_RESULT"
`)
	document := smallestDocument(t)
	harness := document["harnesses"].([]any)[0].(map[string]any)
	harness["harness"], harness["command"] = scriptedKind, command
	c, err := loadDocument(t, document)
	if err != nil {
		t.Fatal(err)
	}
	f.worker.config.Harnesses = c.Harnesses
	j := job("p")
	j.Session.Harness = scriptedKind
	f.run(j)
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded || r.Usage == nil || *r.Usage.Turns != 7 {
		t.Errorf("result = %+v", r)
	}
}

// viewerLog sends the log of the worker to the viewer; flush sends the rest.
func viewerLog(t *testing.T, f *fixture, viewer *logstest.Viewer) (flush func()) {
	t.Helper()
	shipper, err := logs.New(logs.Options{
		URL: viewer.URL(), Key: logstest.Key, Fingerprint: viewer.Fingerprint(), Service: "worker",
		Terminal: slog.NewTextHandler(f, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(shipper.Close)
	f.worker.log = shipper.Logger()
	return shipper.Close
}

// claudeWords are the flags of Claude Code and the events and fields of its
// output.
var claudeWords = []string{
	"-p", "--output-format", "stream-json", "--verbose", "--add-dir", "--append-system-prompt", "--model", "--effort",
	"assistant", "tool_use", "tool_result", "tool_use_id", "rate_limit_event", "rate_limit_info", "modelUsage",
	"total_cost_usd", "num_turns", "is_error", "<synthetic>",
}

// codexWords are the command line of Codex and the events and fields of its
// output that Claude Code does not share.
var codexWords = []string{
	"exec", "--sandbox", "--ignore-user-config", "--ignore-rules", "thread.started", "turn.completed", "turn.failed",
	"item.started", "item.completed", "command_execution", "agent_message", "file_change", "aggregated_output",
	"cached_input_tokens",
}

// Only the files of an implementation, claude*.go and codex*.go, name a flag or
// an event of its coding agent.
func TestOnlyAnImplementationNamesItsAgent(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		var words []string
		if !strings.HasPrefix(path, "claude") {
			words = claudeWords
		}
		if !strings.HasPrefix(path, "codex") {
			words = append(slices.Clone(words), codexWords...)
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		read++
		ast.Inspect(file, func(n ast.Node) bool {
			literal, ok := n.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			// A struct tag names a field within the literal.
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			for _, word := range words {
				// -p is also a flag of git; Codex and Claude Code share --model
				// and --add-dir; exec is also a word of the shell and of docker.
				if word == "-p" && path == "course.go" ||
					(word == "--model" || word == "--add-dir") && strings.HasPrefix(path, "codex") ||
					word == "exec" && !strings.HasPrefix(path, "claude") {
					continue
				}
				if value == word || strings.HasPrefix(value, word+"=") || strings.HasPrefix(value, `json:"`+word+`"`) {
					t.Errorf("%s names %s of a coding agent", path, word)
				}
			}
			return true
		})
	}
	if read < 10 {
		t.Fatalf("only %d files read", read)
	}
}
