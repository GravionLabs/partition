package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// A session of Claude Code without tools (docs/worker.md). Its arguments are
// claudeNoToolsArgs.

// structuredOutputTool is how Claude Code takes the answer to --json-schema. It
// does nothing else, and it is the one tool such a session may list.
const structuredOutputTool = "StructuredOutput"

// claudeNoToolsEnviron switches off what no option of the command line does.
// Without the first, a path after an @ in the prompt puts that file of the
// machine into the context, also with no tool at all.
var claudeNoToolsEnviron = []string{
	"CLAUDE_CODE_DISABLE_ATTACHMENTS=1",
	"CLAUDE_CODE_DISABLE_CLAUDE_MDS=1",
	"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
}

// neutralAt takes the place of @ in the prompt: it names no file, also for a
// version of Claude Code that no longer knows the variable above.
const neutralAt = "\uff20"

func (claudeCode) startWithoutTools(s sessionStart, schema string, maxCostUSD float64) toollessSession {
	return &claudeToolless{
		claudeSession: claudeSession{sessionStart: s, used: usageCount{effort: s.tier.Effort}},
		schema:        schema, maxCostUSD: maxCostUSD,
	}
}

// claudeToolless is one run of claude -p without tools.
type claudeToolless struct {
	claudeSession
	schema     string
	maxCostUSD float64
	// started says that the output told the tools of the session.
	started bool
	refusal error
	output  json.RawMessage
}

func (s *claudeToolless) command() *exec.Cmd {
	cmd := exec.Command(s.harness.Command,
		claudeNoToolsArgs(s.model, s.tier.Effort, s.instructions, s.schema, s.maxCostUSD)...)
	cmd.Dir = s.dir
	cmd.Stdin = strings.NewReader(strings.ReplaceAll(s.prompt, "@", neutralAt))
	return cmd
}

func (s *claudeToolless) environ() []string { return claudeNoToolsEnviron }

func (s *claudeToolless) events(line []byte) []agentEvent {
	var msg struct {
		Type       string            `json:"type"`
		Subtype    string            `json:"subtype"`
		IsError    bool              `json:"is_error"`
		Tools      []string          `json:"tools"`
		MCPServers []json.RawMessage `json:"mcp_servers"`
		Output     json.RawMessage   `json:"structured_output"`
	}
	if json.Unmarshal(line, &msg) == nil {
		switch {
		case msg.Type == "system" && msg.Subtype == "init":
			s.started = true
			other := slices.DeleteFunc(msg.Tools, func(t string) bool { return t == structuredOutputTool })
			if len(other) > 0 || len(msg.MCPServers) > 0 {
				s.refusal = fmt.Errorf("the harness started with %d tools and %d MCP servers", len(other), len(msg.MCPServers))
			}
		case msg.Type == "result" && !msg.IsError:
			s.output = msg.Output
		}
	}
	return s.claudeSession.events(line)
}

func (s *claudeToolless) refused() error { return s.refusal }

func (s *claudeToolless) answer() ([]byte, error) {
	switch {
	case s.refusal != nil:
		return nil, s.refusal
	case !s.started:
		return nil, errors.New("the output does not say which tools the session had")
	case len(s.output) == 0 || string(s.output) == "null":
		return nil, errors.New("the output holds no structured result")
	}
	return s.output, nil
}
