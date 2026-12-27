package worker

import (
	"encoding/json"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// unnamedModel stands for the model in the usage when neither the job nor the
// tier named one: the events of codex exec do not say which one ran.
const unnamedModel = "unknown"

// codexSession is one run of codex exec.
type codexSession struct {
	sessionStart
	used usageCount
	// lastText is the last message of the assistant.
	lastText string
	// resetsAt is set when the output says the account is at its limit.
	resetsAt time.Time
}

// codexLine is what the worker reads of a line of codex exec --json.
type codexLine struct {
	Type    string    `json:"type"`
	Message string    `json:"message"`
	Item    codexItem `json:"item"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage *struct {
		Input      *int64 `json:"input_tokens"`
		Cached     *int64 `json:"cached_input_tokens"`
		CacheWrite *int64 `json:"cache_write_input_tokens"`
		Output     *int64 `json:"output_tokens"`
	} `json:"usage"`
}

// codexItem is an item of a thread: a message, a command or another tool.
type codexItem struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Text    string `json:"text"`
	Command string `json:"command"`
	Output  string `json:"aggregated_output"`
	Exit    *int   `json:"exit_code"`
	Status  string `json:"status"`
	Changes []struct {
		Path string `json:"path"`
	} `json:"changes"`
	Server string `json:"server"`
	Tool   string `json:"tool"`
	Query  string `json:"query"`
}

// events takes the usage, the time of the commands and the limit of the account
// from a line, and returns its events.
func (s *codexSession) events(line []byte) []agentEvent {
	var msg codexLine
	if json.Unmarshal(line, &msg) != nil {
		return nil
	}
	var events []agentEvent
	switch msg.Type {
	case "turn.started":
		s.used.followed = true
	case "item.started":
		if msg.Item.Type == "command_execution" || msg.Item.Type == "mcp_tool_call" {
			events = []agentEvent{msg.Item.started()}
		}
	case "item.completed":
		events = s.completed(msg.Item)
	case "turn.completed":
		s.spent(msg)
		events = []agentEvent{{Type: eventRunFinished, Outcome: protocol.OutcomeSucceeded, Text: s.lastText}}
	case "turn.failed":
		s.atLimit(msg.Error.Message)
		events = []agentEvent{{Type: eventRunFinished, Outcome: protocol.OutcomeFailed, Text: msg.Error.Message}}
	case "error":
		s.atLimit(msg.Message)
	}
	for _, e := range events {
		s.used.commands.take(e, time.Now())
	}
	return events
}

// completed are the events of a finished item. Only commands and MCP calls are
// also told when they start.
func (s *codexSession) completed(item codexItem) []agentEvent {
	finished := agentEvent{
		Type: eventStepFinished, Call: item.ID, Step: agentStep{Name: item.name()},
		Failed: item.Status == "failed" || item.Status == "declined" || item.Exit != nil && *item.Exit != 0,
		Output: item.Output,
	}
	switch item.Type {
	case "agent_message":
		s.lastText = item.Text
		return []agentEvent{{Type: eventText, Text: item.Text}}
	case "command_execution", "mcp_tool_call":
		return []agentEvent{finished}
	case "file_change", "web_search":
		return []agentEvent{item.started(), finished}
	}
	return nil
}

// name is the name of the step of an item.
func (i codexItem) name() string {
	switch i.Type {
	case "command_execution":
		return codexShellStep
	case "mcp_tool_call":
		return "mcp__" + i.Server + "__" + i.Tool
	}
	return i.Type
}

// started is the event of the call of an item. Of a changed file only the path
// goes into its input. An MCP call says nothing about its output, which may be
// a file, so that is not sent.
func (i codexItem) started() agentEvent {
	e := agentEvent{Type: eventStepStarted, Call: i.ID, Step: agentStep{Name: i.name()}}
	switch i.Type {
	case "command_execution":
		e.Shell, e.Input = true, map[string]any{"command": i.Command}
		e.Quiet = func() bool { return printsFiles(i.Command) }
	case "file_change":
		paths := make([]any, len(i.Changes))
		for n, c := range i.Changes {
			paths[n] = c.Path
		}
		e.Input = map[string]any{"paths": paths}
		e.Quiet = func() bool { return true }
	case "web_search":
		e.Input = map[string]any{"query": i.Query}
		e.Quiet = func() bool { return false }
	}
	return e
}

// spent takes the tokens of a finished turn. Codex counts the cached tokens
// among its input, the usage of partition does not. It names no cost.
func (s *codexSession) spent(msg codexLine) {
	u := msg.Usage
	if u == nil {
		return
	}
	model := s.model
	if model == "" {
		model = unnamedModel
	}
	input := u.Input
	if input != nil {
		rest := *input
		for _, cached := range []*int64{u.Cached, u.CacheWrite} {
			if cached != nil {
				rest -= *cached
			}
		}
		rest = max(rest, 0)
		input = &rest
	}
	s.used.final = &protocol.Usage{Models: []protocol.ModelUsage{{
		Model: model, InputTokens: input, OutputTokens: u.Output,
		CacheReadTokens: u.Cached, CacheWriteTokens: u.CacheWrite,
	}}}
}

func (s *codexSession) atLimit(message string) {
	if reset, ok := parseCodexLimit(message, time.Now()); ok && s.resetsAt.IsZero() {
		s.resetsAt = reset
	}
}

func (s *codexSession) usage(started, ended time.Time) *protocol.Usage {
	s.used.commands.stop(ended)
	return s.used.report(ended.Sub(started))
}
