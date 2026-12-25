package worker

import (
	"encoding/json"
	"slices"
	"strings"
)

// read sends what a line of stream-json holds. A line that cannot be read is
// dropped.
func (c *course) read(line []byte) {
	for _, e := range claudeEvents(line) {
		c.take(e)
	}
}

// resultText is the text of the content of a tool result: a string, or blocks
// of which only the texts count.
func resultText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// fileTools read or write one file: of their input only the path is sent.
var fileTools = []string{"Read", "Write", "Edit", "MultiEdit", "NotebookRead", "NotebookEdit"}

// taskOutputTools fetch what a command in the background or a subagent wrote.
// Their call does not say which command that was, so nothing of it is sent.
var taskOutputTools = []string{"TaskOutput", "BashOutput", "AgentOutputTool"}

// showsFiles reports whether the output of a call may be the content of a file.
func showsFiles(tool string, input map[string]any) bool {
	switch {
	case slices.Contains(fileTools, tool), slices.Contains(taskOutputTools, tool), tool == "ReadMcpResourceTool":
		return true
	case tool == "Grep":
		return input["output_mode"] == "content"
	case tool == "Bash":
		command, _ := input["command"].(string)
		return printsFiles(command)
	case strings.HasPrefix(tool, "mcp__"):
		name := strings.ToLower(tool)
		return strings.Contains(name, "file") || strings.Contains(name, "read")
	}
	return false
}

// sentInput is the input of a tool call that may be sent: of a tool that reads
// or writes a file only the paths.
func sentInput(tool string, input map[string]any) map[string]any {
	if !slices.Contains(fileTools, tool) {
		return input
	}
	paths := map[string]any{}
	for _, key := range pathKeys {
		if path, ok := input[key].(string); ok {
			paths[key] = path
		}
	}
	return paths
}
