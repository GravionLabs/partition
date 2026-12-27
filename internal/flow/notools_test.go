package flow

import (
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestAJobWithoutToolsNeedsItsLimits(t *testing.T) {
	for name, c := range map[string]struct {
		limits protocol.NoTools
		ok     bool
	}{
		"both":    {protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}, true},
		"no cost": {protocol.NoTools{TimeLimitSeconds: 300}, false},
		"no time": {protocol.NoTools{MaxCostUSD: 0.25}, false},
	} {
		job := Job{Role: "triage", Prompt: "p", Ref: "main", Base: "main", Tier: "cheap", Harness: "claude",
			ResultSchema: protocol.ResultReportCheck, User: "owner", NoTools: &c.limits}
		err := Check(Item{Step: StepNew}, Policy{}, Decision{Step: StepNew, Jobs: []Job{job}})
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
