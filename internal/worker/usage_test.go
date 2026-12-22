package worker

import (
	"encoding/json"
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
		"usage":     `{"turns":4,"cost_usd":0.5,` + finalModels + `}`,
		"usagefail": `{"turns":4,"cost_usd":0.25,` + finalModels + `}`,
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
	want := `{"models":[{"model":"large","input_tokens":5,"cache_read_tokens":120,"cache_write_tokens":105},{"model":"small","input_tokens":7}]}`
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
