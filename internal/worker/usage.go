package worker

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// maxModels is the most models a result names (schema/protocol).
const maxModels = 20

// syntheticModel marks a message the harness wrote itself, such as an error.
const syntheticModel = "<synthetic>"

// usageCount collects what a session used from its stream-json output. The
// result line has the final figures. Without one, as when the session was
// stopped, the messages seen so far give the input; their output tokens are
// those of a message that had only begun, so they are left out.
type usageCount struct {
	// effort is what the worker passed, the harness does not say it.
	effort   string
	final    *protocol.Usage
	messages map[string]messageUsage
	commands commandCount
}

type messageUsage struct {
	model string
	usage tokenUsage
}

type tokenUsage struct {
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
				ID    string      `json:"id"`
				Model string      `json:"model"`
				Usage *tokenUsage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &msg) != nil || msg.Message.ID == "" || msg.Message.Model == "" || msg.Message.Model == syntheticModel || msg.Message.Usage == nil {
			return
		}
		if u.messages == nil {
			u.messages = map[string]messageUsage{}
		}
		// A message comes in several lines, one per block, each with its usage.
		u.messages[msg.Message.ID] = messageUsage{msg.Message.Model, *msg.Message.Usage}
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

// report returns the usage of a session that ran for the duration, or nil
// when it did not start.
func (u *usageCount) report(duration time.Duration) *protocol.Usage {
	if duration <= 0 {
		return nil
	}
	out := protocol.Usage{}
	if u.final != nil {
		out = *u.final
	}
	if len(out.Models) == 0 {
		out.Models = u.seen()
	}
	if len(out.Models) > maxModels {
		out.Models = nil
	}
	ms := duration.Milliseconds()
	out.DurationMS = &ms
	// A stream without usage is not one whose commands were followed: they are
	// not known then, and not none.
	if len(u.messages) > 0 || u.final != nil && (u.final.Turns != nil || u.final.CostUSD != nil || len(u.final.Models) > 0) {
		calls := int64(len(u.commands.calls))
		// Never above the duration, also for a line read before the clock of
		// the duration started.
		commandMS := min(u.commands.total.Milliseconds(), ms)
		out.Commands, out.CommandMS = &calls, &commandMS
	}
	out.Effort = u.effort
	return &out
}

// seen sums the input of the messages per model. A value that one message of
// a model does not name is not known for the model.
func (u *usageCount) seen() []protocol.ModelUsage {
	models := map[string]*protocol.ModelUsage{}
	for _, m := range u.messages {
		sum, ok := models[m.model]
		if !ok {
			models[m.model] = &protocol.ModelUsage{
				Model: m.model, InputTokens: m.usage.Input, CacheReadTokens: m.usage.CacheRead, CacheWriteTokens: m.usage.CacheWrite,
			}
			continue
		}
		sum.InputTokens = add(sum.InputTokens, m.usage.Input)
		sum.CacheReadTokens = add(sum.CacheReadTokens, m.usage.CacheRead)
		sum.CacheWriteTokens = add(sum.CacheWriteTokens, m.usage.CacheWrite)
	}
	out := make([]protocol.ModelUsage, 0, len(models))
	for _, name := range slices.Sorted(maps.Keys(models)) {
		out = append(out, *models[name])
	}
	return out
}

func add(a, b *int64) *int64 {
	if a == nil || b == nil {
		return nil
	}
	sum := *a + *b
	return &sum
}
