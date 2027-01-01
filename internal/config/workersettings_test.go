package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheSettingsOfWorkersAreChecked(t *testing.T) {
	text := func(s string) *string { return &s }
	number := func(n int) *int { return &n }
	yes := true
	shares := func(s ...protocol.Share) *[]protocol.Share { return &s }
	a := protocol.Share{Repo: "acme/shop", Slots: 2}
	for name, tt := range map[string]struct {
		values protocol.WorkerValues
		want   string
	}{
		"nothing": {},
		"all":     {values: protocol.WorkerValues{Slots: number(2), Shares: shares(a), Lend: &yes, TimeLimit: text("1h"), Grace: text("30s")}},
		// The shares may be those of the defaults, or the slots.
		"lend alone":         {values: protocol.WorkerValues{Lend: &yes}},
		"shares alone":       {values: protocol.WorkerValues{Shares: shares(a)}},
		"empty shares":       {values: protocol.WorkerValues{Shares: shares()}},
		"no slots":           {values: protocol.WorkerValues{Slots: number(0)}, want: "at least 1"},
		"too many slots":     {values: protocol.WorkerValues{Slots: number(1 << 40)}, want: "too large"},
		"shares above slots": {values: protocol.WorkerValues{Slots: number(1), Shares: shares(a)}, want: "above slots"},
		"share of no one":    {values: protocol.WorkerValues{Shares: shares(protocol.Share{Repo: "acme", Slots: 1})}, want: "not owner/repo"},
		"share of a folder":  {values: protocol.WorkerValues{Shares: shares(protocol.Share{Repo: "acme/..", Slots: 1})}, want: "not owner/repo"},
		"share twice":        {values: protocol.WorkerValues{Shares: shares(a, protocol.Share{Repo: "Acme/Shop", Slots: 1})}, want: "twice"},
		"empty share":        {values: protocol.WorkerValues{Shares: shares(protocol.Share{Repo: "acme/shop"})}, want: "at least 1"},
		"time limit":         {values: protocol.WorkerValues{TimeLimit: text("soon")}, want: "time_limit"},
		"kept after":         {values: protocol.WorkerValues{RemoveKeptAfter: text("168h")}},
		"kept never":         {values: protocol.WorkerValues{RemoveKeptAfter: text(protocol.KeptOff)}},
		"kept after soon":    {values: protocol.WorkerValues{RemoveKeptAfter: text("soon")}, want: "remove_kept_after"},
		"kept after nothing": {values: protocol.WorkerValues{RemoveKeptAfter: text("0s")}, want: "remove_kept_after"},
		"grace of nothing":   {values: protocol.WorkerValues{Grace: text("0s")}, want: "grace"},
	} {
		check(t, name, CheckWorkerValues(tt.values), tt.want)
	}
}

// check requires no error for an empty want, else an error that holds it.
func check(t *testing.T, name string, err error, want string) {
	t.Helper()
	if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
		t.Errorf("%s: %v, want %q", name, err, want)
	}
}

func TestTheTiersOfAWorkerAreChecked(t *testing.T) {
	type tiers = map[string]map[string]protocol.TierValues
	claude := func(tier string, v protocol.TierValues) tiers { return tiers{"claude": {tier: v}} }
	for name, tt := range map[string]struct {
		tiers tiers
		want  string
	}{
		"a short model":       {tiers: claude("standard", protocol.TierValues{Model: "opus"})},
		"a long context":      {tiers: claude("standard", protocol.TierValues{Model: "claude-sonnet-4-5[1m]"})},
		"a model of a cloud":  {tiers: claude("standard", protocol.TierValues{Model: "eu.anthropic.claude-opus-4-1-20250805-v1:0"})},
		"an effort":           {tiers: claude("standard", protocol.TierValues{Effort: "xhigh"})},
		"no harness name":     {tiers: tiers{"": {"standard": {Model: "opus"}}}, want: "needs a name"},
		"an unknown harness":  {tiers: tiers{"cluade": {"standard": {Model: "opus"}}}, want: "known: claude"},
		"no tier":             {tiers: tiers{"claude": {}}, want: "at least one tier"},
		"no tier name":        {tiers: claude("", protocol.TierValues{Model: "opus"}), want: "needs a name"},
		"nothing set":         {tiers: claude("standard", protocol.TierValues{}), want: "a model or an effort"},
		"a long tier name":    {tiers: claude(strings.Repeat("a", MaxTierNameLength+1), protocol.TierValues{Model: "m"}), want: "needs a name"},
		"a long model":        {tiers: claude("standard", protocol.TierValues{Model: strings.Repeat("a", MaxModelLength+1)}), want: "not one plain name"},
		"a model with a line": {tiers: claude("standard", protocol.TierValues{Model: "a\nb"}), want: "not one plain name"},
		"two words":           {tiers: claude("standard", protocol.TierValues{Model: "opus --verbose"}), want: "not one plain name"},
		"an option":           {tiers: claude("standard", protocol.TierValues{Model: "--verbose"}), want: "not one plain name"},
		"a path":              {tiers: claude("standard", protocol.TierValues{Model: "/bin/sh"}), want: "not one plain name"},
		"an unknown effort":   {tiers: claude("standard", protocol.TierValues{Effort: "enormous"}), want: "known: low, medium, high, xhigh, max"},
	} {
		check(t, name, CheckWorkerValues(protocol.WorkerValues{Tiers: tt.tiers}), tt.want)
	}
}
