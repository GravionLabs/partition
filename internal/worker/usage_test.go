package worker

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// usageOf returns the usage of the result without its duration, which must
// be there.
func usageOf(t *testing.T, r protocol.ResultRequest) string {
	t.Helper()
	if r.Usage == nil || r.Usage.DurationMS == nil {
		t.Fatalf("no duration: %+v", r.Usage)
	}
	u := *r.Usage
	u.DurationMS = nil
	data, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const finalModels = `"models":[{"model":"large","input_tokens":5,"output_tokens":900,"cache_read_tokens":120,"cache_write_tokens":105,"cost_usd":0.4},{"model":"small","input_tokens":7,"output_tokens":8}]`

func TestUsageComesFromTheResultLine(t *testing.T) {
	for prompt, want := range map[string]string{
		"usage":     `{"turns":4,"cost_usd":0.5,` + finalModels + `,"commands":0,"command_ms":0,"start_tokens":112}`,
		"usagefail": `{"turns":4,"cost_usd":0.25,` + finalModels + `,"commands":0,"command_ms":0}`,
		// Nothing is known but how long it ran.
		"exit": `{}`,
	} {
		f := newFixture(t)
		f.run(job(prompt))
		if got := usageOf(t, f.result()); got != want {
			t.Errorf("%s: usage %s, want %s", prompt, got, want)
		}
	}
}

func TestAStoppedSessionReportsTheInputItRead(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Grace = Duration(50 * time.Millisecond)
	stop, _, done := start(t, f, "usagehang")
	stop()
	finish(t, done)
	r := f.result()
	if r.Outcome != protocol.OutcomeCancelled {
		t.Errorf("outcome %s", r.Outcome)
	}
	want := `{"models":[{"model":"large","input_tokens":5,"cache_read_tokens":120,"cache_write_tokens":105},{"model":"small","input_tokens":7}],"commands":0,"command_ms":0,"start_tokens":112}`
	if got := usageOf(t, r); got != want {
		t.Errorf("usage %s, want %s", got, want)
	}
}

func TestAnInvalidUsageDoesNotCostTheResult(t *testing.T) {
	f := newFixture(t)
	f.run(job("usagebad"))
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded || r.Summary != "Done." || r.Usage != nil {
		t.Errorf("result: %+v", r)
	}
}

func TestASessionThatDidNotStartHasNoUsage(t *testing.T) {
	f := newFixture(t)
	j := job("ok")
	j.Session.Harness = "other"
	f.run(j)
	if r := f.result(); r.Usage != nil {
		t.Errorf("usage: %+v", r.Usage)
	}
}

func TestASessionOfATierWithEffortPassesAndReportsIt(t *testing.T) {
	for prompt, outcome := range map[string]protocol.Outcome{
		"usage": protocol.OutcomeSucceeded,
		// Without a result line the harness says nothing about itself.
		"exit": protocol.OutcomeFailed,
	} {
		f := newFixture(t)
		f.worker.config.Harnesses[0].Tiers["standard"] = Tier{Model: "tier-model", Effort: "high"}
		f.run(job(prompt))
		r := f.result()
		if r.Outcome != outcome || r.Usage == nil || r.Usage.Effort != "high" {
			t.Errorf("%s: %s, usage %+v", prompt, r.Outcome, r.Usage)
		}
		if args := f.traced("args"); !strings.Contains(args, "\n--effort\nhigh\n") {
			t.Errorf("%s: arguments:\n%s", prompt, args)
		}
	}
}

func TestASessionOfATierWithoutEffortPassesAndReportsNone(t *testing.T) {
	f := newFixture(t)
	// The effort of another tier is not that of the session.
	f.worker.config.Harnesses[0].Tiers["strong"] = Tier{Effort: "high"}
	f.run(job("usage"))
	if r := f.result(); r.Usage == nil || r.Usage.Effort != "" {
		t.Errorf("usage: %+v", r.Usage)
	}
	if args := f.traced("args"); strings.Contains(args, "--effort") {
		t.Errorf("arguments:\n%s", args)
	}
}

// The start tokens are those of the first answer alone.
func TestTheStartTokensAreThoseOfTheFirstAnswer(t *testing.T) {
	answer := func(id, model, usage string) string {
		return `{"type":"assistant","message":{"id":"` + id + `","model":"` + model + `","usage":{` + usage + `}}}`
	}
	full := `"input_tokens":2,"cache_read_input_tokens":10,"cache_creation_input_tokens":100`
	later := `"input_tokens":900,"cache_read_input_tokens":900,"cache_creation_input_tokens":900`
	zero := `"input_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0`
	for name, c := range map[string]struct {
		lines []string
		want  any
	}{
		"later answers and lines": {[]string{answer("m1", "large", full), answer("m1", "large", later), answer("m2", "large", later)}, int64(112)},
		"counts of zero":          {[]string{answer("m1", "large", zero)}, int64(0)},
		"the harness wrote first": {[]string{answer("m0", syntheticModel, later), answer("m1", "large", full)}, int64(112)},
		"no input":                {[]string{answer("m1", "large", `"cache_read_input_tokens":10,"cache_creation_input_tokens":100`), answer("m2", "large", full)}, nil},
		"no cache read":           {[]string{answer("m1", "large", `"input_tokens":2,"cache_creation_input_tokens":100`), answer("m2", "large", full)}, nil},
		"no cache write":          {[]string{answer("m1", "large", `"input_tokens":2,"cache_read_input_tokens":10`), answer("m2", "large", full)}, nil},
		"no answer":               {[]string{`{"type":"result","num_turns":1}`}, nil},
	} {
		var u usageCount
		for _, line := range c.lines {
			var msg struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				t.Fatal(err)
			}
			u.read(msg.Type, []byte(line))
		}
		if got := deref(u.report(time.Second).StartTokens); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// recorded is a stream as the harness writes it, with when each line was read,
// in milliseconds. t1 and t2 overlap, t2 is of a subagent, t3 is another tool,
// t4 runs in the background and answers at once, t5 never answers.
var recorded = []struct {
	at   int
	line string
}{
	{1000, `{"type":"assistant","message":{"content":[{"type":"text","text":"a"},{"type":"tool_use","id":"t1","name":"Bash"}]}}`},
	{2000, `{"type":"assistant","parent_tool_use_id":"t9","message":{"content":[{"type":"tool_use","id":"t2","name":"Bash"}]}}`},
	{2500, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash"}]}}`},
	{4000, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1"}]}}`},
	{5000, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2"}]}}`},
	{5500, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2"}]}}`},
	{6000, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t3","name":"Read"}]}}`},
	{8000, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t3"}]}}`},
	{8000, `{"type":"user","message":{"content":"a text"}}`},
	{9000, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t4","name":"Bash","input":{"run_in_background":true}}]}}`},
	{9010, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t4"}]}}`},
	{10000, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t5","name":"Bash"}]}}`},
}

func TestTheCommandTimeOfARecordedStream(t *testing.T) {
	var u usageCount
	u.read("result", []byte(`{"type":"result","num_turns":1}`))
	start := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	for _, r := range recorded {
		var msg struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(r.line), &msg); err != nil {
			t.Fatal(err)
		}
		u.commands.read(msg.Type, []byte(r.line), start.Add(time.Duration(r.at)*time.Millisecond))
	}
	u.commands.stop(start.Add(12 * time.Second))
	got := u.report(20 * time.Second)
	// 1000 to 5000, 9000 to 9010 and 10000 to the end of the session.
	if got.Commands == nil || *got.Commands != 4 || got.CommandMS == nil || *got.CommandMS != 6010 {
		t.Errorf("commands %v, %v ms", deref(got.Commands), deref(got.CommandMS))
	}
	// Never above the duration.
	if got := u.report(time.Second); *got.CommandMS != 1000 {
		t.Errorf("command_ms %d above the duration", *got.CommandMS)
	}
}

func deref(n *int64) any {
	if n == nil {
		return nil
	}
	return *n
}

func TestASessionReportsTheTimeOfItsCommands(t *testing.T) {
	f := newFixture(t)
	f.run(job("commands"))
	u := f.result().Usage
	if u == nil || u.Commands == nil || *u.Commands != 1 || u.CommandMS == nil || *u.CommandMS < 200 || *u.CommandMS > *u.DurationMS {
		t.Fatalf("usage: %+v", u)
	}
}

func TestAStoppedSessionCountsTheCommandThatRan(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Grace = Duration(50 * time.Millisecond)
	stop, _, done := start(t, f, "commandhang")
	time.Sleep(200 * time.Millisecond)
	stop()
	finish(t, done)
	u := f.result().Usage
	if u == nil || u.Commands == nil || *u.Commands != 1 || u.CommandMS == nil || *u.CommandMS < 100 || *u.CommandMS > *u.DurationMS {
		t.Fatalf("usage: %+v", u)
	}
}

func TestAStreamWithoutUsageReportsNoCommands(t *testing.T) {
	// A tool was used, but the stream says nothing of the usage.
	f := newFixture(t)
	f.run(job("ok"))
	if u := f.result().Usage; u == nil || u.Commands != nil || u.CommandMS != nil {
		t.Errorf("usage: %+v", u)
	}
	// Nor does a result line without figures.
	var u usageCount
	u.read("result", []byte(`{"type":"result","is_error":true}`))
	u.commands.call("t1", time.Now())
	if got := u.report(time.Second); got.Commands != nil || got.CommandMS != nil {
		t.Errorf("usage: %+v", got)
	}
}
