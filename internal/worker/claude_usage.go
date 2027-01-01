package worker

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// syntheticModel marks a message the harness wrote itself, such as an error.
const syntheticModel = "<synthetic>"

// claudeUsage is the usage of a message as Claude Code writes it.
type claudeUsage struct {
	Input      *int64 `json:"input_tokens"`
	CacheRead  *int64 `json:"cache_read_input_tokens"`
	CacheWrite *int64 `json:"cache_creation_input_tokens"`
}

// read takes the usage from a line of the type.
func (u *usageCount) read(lineType string, line []byte) {
	switch lineType {
	case "assistant":
		var msg struct {
			Message struct {
				ID    string       `json:"id"`
				Model string       `json:"model"`
				Usage *claudeUsage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &msg) != nil || msg.Message.ID == "" || msg.Message.Model == "" || msg.Message.Model == syntheticModel || msg.Message.Usage == nil {
			return
		}
		if u.messages == nil {
			u.messages = map[string]messageUsage{}
		}
		if !u.answered {
			u.answered, u.start = true, tokenUsage(*msg.Message.Usage)
		}
		// A message comes in several lines, one per block, each with its usage.
		u.messages[msg.Message.ID] = messageUsage{msg.Message.Model, tokenUsage(*msg.Message.Usage)}
	case "result":
		var msg struct {
			Turns  *int64   `json:"num_turns"`
			Cost   *float64 `json:"total_cost_usd"`
			Models map[string]struct {
				Input      *int64   `json:"inputTokens"`
				Output     *int64   `json:"outputTokens"`
				CacheRead  *int64   `json:"cacheReadInputTokens"`
				CacheWrite *int64   `json:"cacheCreationInputTokens"`
				Cost       *float64 `json:"costUSD"`
			} `json:"modelUsage"`
		}
		if json.Unmarshal(line, &msg) != nil {
			return
		}
		final := &protocol.Usage{Turns: msg.Turns, CostUSD: msg.Cost}
		for _, name := range slices.Sorted(maps.Keys(msg.Models)) {
			m := msg.Models[name]
			final.Models = append(final.Models, protocol.ModelUsage{
				Model: name, InputTokens: m.Input, OutputTokens: m.Output,
				CacheReadTokens: m.CacheRead, CacheWriteTokens: m.CacheWrite, CostUSD: m.Cost,
			})
		}
		u.final = final
	}
}

// read takes the calls of the shell tool and their results from a line of the
// type, read at the time.
func (c *commandCount) read(_ string, line []byte, at time.Time) {
	for _, e := range claudeEvents(line) {
		c.take(e, at)
	}
}
