package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheLimitsOfATriageAreSettings(t *testing.T) {
	f, err := LoadMoved(writeFile(t, validFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	policy := func(stored map[string]protocol.TaskLimits) flow.Policy {
		t.Helper()
		next, err := f.WithStored(Stored{Repos: []Repo{{Repo: "acme/widgets", User: "owner", Base: "main"}}, Tasks: stored})
		if err != nil {
			t.Fatal(err)
		}
		p, err := next.TaskPolicy("acme/widgets", flow.KindTriage)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	cost, seconds, tier := 0.5, 60, "light"
	got := policy(map[string]protocol.TaskLimits{flow.KindTriage: {Tier: &tier, MaxCostUSD: &cost, TimeLimitSeconds: &seconds}})
	if got.Tier != "light" || got.NoTools == nil || *got.NoTools != (protocol.NoTools{MaxCostUSD: 0.5, TimeLimitSeconds: 60}) {
		t.Errorf("set: %+v %+v", got, got.NoTools)
	}
	// Without the setting the defaults are back.
	if got := policy(nil); got.Tier != flow.DefaultTier || *got.NoTools != (protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}) {
		t.Errorf("default: %+v %+v", got, got.NoTools)
	}
	budget, zero, much := 2, 0, 1001.0
	for name, l := range map[string]protocol.TaskLimits{
		"budget": {Budget: &budget}, "time_limit_seconds": {TimeLimitSeconds: &zero}, "max_cost_usd": {MaxCostUSD: &much},
	} {
		if err := CheckTaskLimits(flow.KindTriage, l); err == nil || !strings.Contains(err.Error(), "tasks.triage."+name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := CheckTaskLimits(flow.KindAnswer, protocol.TaskLimits{MaxCostUSD: &cost}); err == nil {
		t.Error("another kind takes the cost of a session")
	}
	var keys []string
	for _, k := range TaskLimitFields(flow.KindTriage) {
		keys = append(keys, k.Key)
	}
	if strings.Join(keys, " ") != "tier max_cost_usd time_limit_seconds" {
		t.Errorf("fields %v", keys)
	}
}
