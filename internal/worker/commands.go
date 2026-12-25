package worker

import (
	"encoding/json"
	"time"
)

// shellTool is the name of the shell tool of the harness.
const shellTool = "Bash"

// commandCount measures how long the shell commands of a session ran, as the
// worker reads its stream-json output: from a call of the shell tool to its
// result. Time shared by calls that overlap counts once. Only the ids of the
// calls are kept, nothing of a command or its output.
type commandCount struct {
	// calls says of each call whether it still waits for its result.
	calls map[string]bool
	open  int
	// since is when the first of the open calls was read.
	since time.Time
	total time.Duration
}

// read takes calls and results from a line of the type, read at the time.
func (c *commandCount) read(lineType string, line []byte, at time.Time) {
	if lineType != "assistant" && lineType != "user" {
		return
	}
	var msg struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	var content []struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		Name      string `json:"name"`
		ToolUseID string `json:"tool_use_id"`
	}
	// The content of a message may be a text, which has neither.
	if json.Unmarshal(line, &msg) != nil || json.Unmarshal(msg.Message.Content, &content) != nil {
		return
	}
	for _, b := range content {
		switch {
		case lineType == "assistant" && b.Type == "tool_use" && b.Name == shellTool && b.ID != "":
			c.call(b.ID, at)
		case lineType == "user" && b.Type == "tool_result":
			c.result(b.ToolUseID, at)
		}
	}
}

func (c *commandCount) call(id string, at time.Time) {
	// A call that is read again is the same call.
	if _, seen := c.calls[id]; seen {
		return
	}
	if c.calls == nil {
		c.calls = map[string]bool{}
	}
	c.calls[id] = true
	if c.open == 0 {
		c.since = at
	}
	c.open++
}

func (c *commandCount) result(id string, at time.Time) {
	// The result of another tool, or one read before.
	if !c.calls[id] {
		return
	}
	c.calls[id] = false
	c.open--
	if c.open == 0 {
		c.total += at.Sub(c.since)
	}
}

// stop ends the calls that have no result when the session ends: they ran
// until then.
func (c *commandCount) stop(at time.Time) {
	for id, open := range c.calls {
		if open {
			c.result(id, at)
		}
	}
}
