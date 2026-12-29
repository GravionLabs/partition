package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestPrintStatusShowsTheCostLimit(t *testing.T) {
	t.Parallel()
	state := protocol.ReadState{CostLimit: &protocol.ReadCostLimit{
		Day: "2030-01-02", TimeZone: "UTC", LimitUSD: 40, SpentUSD: 41.2, State: protocol.CostReached,
		SessionsWithoutCost: 2, WithoutCost: []string{"o/r#1", "o/r#task-2"},
	}}
	print := func() string {
		var out bytes.Buffer
		if err := printStatus(&out, state); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	for _, want := range []string{
		"Cost of 2030-01-02 (UTC): $41.20 of $40.00, limit reached: no new job is given out\n",
		"Sessions without known cost, not counted: 2 (o/r#1, o/r#task-2)\n",
	} {
		if got := print(); !strings.Contains(got, want) {
			t.Errorf("status %q misses %q", got, want)
		}
	}
	state.CostLimit.State = protocol.CostNear
	if got := print(); !strings.Contains(got, "80 % of the limit or more") {
		t.Errorf("status %q", got)
	}
	state.CostLimit = nil
	if got := print(); strings.Contains(got, "Cost of") {
		t.Errorf("status without a limit %q", got)
	}
}
