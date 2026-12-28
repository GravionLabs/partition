package worker

import (
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// Claude Code is a coding agent of the worker (harness.go). Its command line,
// its stream-json output, its usage and the messages of its account limit are
// in the files claude*.go and nowhere else.

const (
	// harnessClaude is the name of the harness of Claude Code.
	harnessClaude = "claude"
	// effortFlag is how Claude Code takes the effort of a session.
	effortFlag = "--effort"
	// modelFlag is how it takes the model.
	modelFlag = "--model"
	// shellTool is the name of the shell tool of Claude Code.
	shellTool = "Bash"
)

// claudeCode is Claude Code, run with claude -p.
type claudeCode struct{}

// check refuses an effort that is also among the arguments: two levels would
// leave open which one the session ran with, and so what it reports.
func (claudeCode) check(h Harness) error {
	for _, name := range slices.Sorted(maps.Keys(h.Tiers)) {
		tier := h.Tiers[name]
		if tier.Effort != "" && (namesEffort(h.Args) || namesEffort(tier.Args)) {
			return fmt.Errorf("harness %q, tier %q names effort, and --effort is also in args: keep one of the two", h.Harness, name)
		}
	}
	return nil
}

// efforts are the levels of claude --effort.
func (claudeCode) efforts() []string { return config.HarnessEfforts(harnessClaude) }

// tiers name the models by their short names, which follow the newest of a kind.
func (claudeCode) tiers() map[string]Tier {
	return map[string]Tier{
		"fast":     {Model: "haiku", Effort: "low"},
		"standard": {Model: "sonnet"},
		"strong":   {Model: "opus"},
	}
}

func (claudeCode) fixes(h Harness, tier string) (model, effort bool) {
	args := h.Tiers[tier].Args
	return namesFlag(h.Args, modelFlag) || namesFlag(args, modelFlag), namesEffort(h.Args) || namesEffort(args)
}

// namesEffort says whether the arguments hold the effort flag.
func namesEffort(args []string) bool { return namesFlag(args, effortFlag) }

// namesFlag says whether the arguments hold the flag, with its value as the
// next argument or in the same one.
func namesFlag(args []string, flag string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return a == flag || strings.HasPrefix(a, flag+"=")
	})
}

func (claudeCode) start(s sessionStart) agentSession {
	return &claudeSession{sessionStart: s, used: usageCount{effort: s.tier.Effort}}
}

// claudeSession is one run of claude -p.
type claudeSession struct {
	sessionStart
	used usageCount
	// tools are the names of the tools called, by the id of the call.
	tools map[string]string
	// resetsAt is set when the output says the account is at its limit.
	resetsAt time.Time
}

func (s *claudeSession) command() *exec.Cmd {
	args := []string{"-p", "--output-format", "stream-json", "--verbose",
		"--add-dir", s.temp, "--append-system-prompt", s.instructions}
	if s.model != "" {
		args = append(args, modelFlag, s.model)
	}
	if s.tier.Effort != "" {
		args = append(args, effortFlag, s.tier.Effort)
	}
	args = append(args, s.harness.Args...)
	args = append(args, s.tier.Args...)
	cmd := exec.Command(s.harness.Command, args...)
	cmd.Dir = s.dir
	// The prompt goes to stdin: it may be long and stays out of the process list.
	cmd.Stdin = strings.NewReader(s.prompt)
	return cmd
}

// claudeNoToolsArgs are the arguments of a session without tools. They are built
// here from nothing of the configuration: neither args of the harness nor of a
// tier reach such a session. Each option takes something away, except the
// schema, the model, the effort and the limit of the cost.
func claudeNoToolsArgs(model, effort, system, schema string, maxCostUSD float64) []string {
	args := []string{
		"-p", "--output-format", "stream-json", "--verbose",
		// No built-in tool and no MCP server.
		"--tools", "", "--strict-mcp-config",
		// No settings of the user or a project, no CLAUDE.md, skill, plugin,
		// hook or command, and no transcript left on the machine.
		"--setting-sources", "", "--safe-mode", "--disable-slash-commands", "--no-session-persistence",
		"--system-prompt", system, "--json-schema", schema,
		"--max-budget-usd", strconv.FormatFloat(maxCostUSD, 'f', -1, 64),
	}
	if model != "" {
		args = append(args, modelFlag, model)
	}
	if effort != "" {
		args = append(args, effortFlag, effort)
	}
	return args
}

// claudeLine is what the worker reads of a line of stream-json.
type claudeLine struct {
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

// events takes the usage, the time of the commands and the limit of the account
// from a line, and returns its events.
func (s *claudeSession) events(line []byte) []agentEvent {
	var msg claudeLine
	if json.Unmarshal(line, &msg) != nil {
		return nil
	}
	s.used.read(msg.Type, line)
	switch msg.Type {
	case "rate_limit_event":
		if msg.RateLimit.Status == "rejected" {
			s.resetsAt = time.Now().Add(unknownReset)
			if msg.RateLimit.ResetsAt > 0 {
				s.resetsAt = time.Unix(msg.RateLimit.ResetsAt, 0).UTC()
			}
		}
	case "result":
		if msg.IsError && s.resetsAt.IsZero() {
			if reset, ok := parseLimit(msg.Result, time.Now()); ok {
				s.resetsAt = reset
			}
		}
	}
	events := msg.events()
	for i, e := range events {
		s.used.commands.take(e, time.Now())
		switch e.Type {
		case eventStepStarted:
			if s.tools == nil {
				s.tools = map[string]string{}
			}
			s.tools[e.Call] = e.Step.Name
		case eventStepFinished:
			events[i].Step.Name = s.tools[e.Call]
		}
	}
	return events
}

func (s *claudeSession) usage(started, ended time.Time) *protocol.Usage {
	s.used.commands.stop(ended)
	return s.used.report(ended.Sub(started))
}

func (s *claudeSession) limit(failed bool, errorOutput string) (time.Time, bool) {
	if failed && s.resetsAt.IsZero() {
		if reset, ok := parseLimit(errorOutput, time.Now()); ok {
			s.resetsAt = reset
		}
	}
	return s.resetsAt, !s.resetsAt.IsZero()
}

// claudeEvents translates a line of stream-json. A line that cannot be read
// gives no events.
func claudeEvents(line []byte) []agentEvent {
	var msg claudeLine
	if json.Unmarshal(line, &msg) != nil {
		return nil
	}
	return msg.events()
}

// events are those of the blocks of a message or of the result line.
func (msg claudeLine) events() []agentEvent {
	if msg.Type == "result" {
		outcome := protocol.OutcomeSucceeded
		if msg.IsError {
			outcome = protocol.OutcomeFailed
		}
		return []agentEvent{{Type: eventRunFinished, Outcome: outcome, Text: msg.Result}}
	}
	if msg.Type != "assistant" && msg.Type != "user" {
		return nil
	}
	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Content   json.RawMessage `json:"content"`
	}
	// A prompt is a string or a text of the user; neither is an event.
	if json.Unmarshal(msg.Message.Content, &blocks) != nil {
		return nil
	}
	var events []agentEvent
	for _, b := range blocks {
		switch {
		case msg.Type == "assistant" && b.Type == "text" && b.Text != "":
			events = append(events, agentEvent{Type: eventText, Text: b.Text})
		case msg.Type == "assistant" && b.Type == "tool_use" && b.Name != "":
			var input map[string]any
			// An input that is no object is left out.
			_ = json.Unmarshal(b.Input, &input)
			events = append(events, agentEvent{
				Type: eventStepStarted, Step: agentStep{Name: b.Name}, Call: b.ID, Shell: b.Name == shellTool,
				Input: sentInput(b.Name, input), Quiet: func() bool { return showsFiles(b.Name, input) },
			})
		case msg.Type == "user" && b.Type == "tool_result":
			events = append(events, agentEvent{
				Type: eventStepFinished, Call: b.ToolUseID, Failed: b.IsError, Output: resultText(b.Content),
			})
		}
	}
	return events
}
