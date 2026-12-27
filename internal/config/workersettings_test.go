package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheValuesOfAWorkerAreCheckedAsWorkerYAML(t *testing.T) {
	text := func(s string) *string { return &s }
	number := func(n int) *int { return &n }
	yes := true
	shares := func(s ...protocol.Share) *[]protocol.Share { return &s }
	a := protocol.Share{Repo: "acme/shop", Slots: 2}
	for name, tt := range map[string]struct {
		values           protocol.WorkerValues
		defaults, worker string
	}{
		"nothing":               {},
		"all":                   {values: protocol.WorkerValues{Slots: number(2), Shares: shares(a), Lend: &yes, TimeLimit: text("1h"), Grace: text("30s"), Repositories: text("src/{owner}/{repo}"), WorktreeDir: text(".worktrees")}, defaults: "shares"},
		"lend alone":            {values: protocol.WorkerValues{Lend: &yes}, worker: "lend needs shares"},
		"empty shares":          {values: protocol.WorkerValues{Shares: shares()}, defaults: "shares"},
		"lend and empty shares": {values: protocol.WorkerValues{Shares: shares(), Lend: &yes}, defaults: "shares", worker: "lend needs shares"},
		"no slots":              {values: protocol.WorkerValues{Slots: number(0)}, defaults: "at least 1", worker: "at least 1"},
		"too many slots":        {values: protocol.WorkerValues{Slots: number(1 << 40)}, defaults: "too large", worker: "too large"},
		"shares above slots":    {values: protocol.WorkerValues{Slots: number(1), Shares: shares(a)}, defaults: "shares", worker: "above slots"},
		"share of no one":       {values: protocol.WorkerValues{Shares: shares(protocol.Share{Repo: "acme", Slots: 1})}, defaults: "shares", worker: "not owner/repo"},
		"share of a folder":     {values: protocol.WorkerValues{Shares: shares(protocol.Share{Repo: "acme/..", Slots: 1})}, defaults: "shares", worker: "not owner/repo"},
		"share twice":           {values: protocol.WorkerValues{Shares: shares(a, protocol.Share{Repo: "Acme/Shop", Slots: 1})}, defaults: "shares", worker: "twice"},
		"empty share":           {values: protocol.WorkerValues{Shares: shares(protocol.Share{Repo: "acme/shop"})}, defaults: "shares", worker: "at least 1"},
		"time limit":            {values: protocol.WorkerValues{TimeLimit: text("soon")}, defaults: "time_limit", worker: "time_limit"},
		"grace of nothing":      {values: protocol.WorkerValues{Grace: text("0s")}, defaults: "grace", worker: "grace"},
	} {
		check(t, name+" as defaults", CheckWorkerValues(tt.values, true), tt.defaults)
		check(t, name+" of a worker", CheckWorkerValues(tt.values, false), tt.worker)
	}
}

func TestThePathsOfAWorkerAreBelowItsRoot(t *testing.T) {
	for _, path := range []string{"", "/srv/{owner}/{repo}", "~/{owner}/{repo}", "../{owner}/{repo}", "a/../{owner}/{repo}", "{owner}", "{repo}", "{owner}/{repo}\n"} {
		check(t, "repositories "+path, CheckWorkerValues(protocol.WorkerValues{Repositories: &path}, true), "repositories")
	}
	for _, path := range []string{"", "/tmp", "~/x", "..", "a/../b", "a\x00"} {
		check(t, "worktree_dir "+path, CheckWorkerValues(protocol.WorkerValues{WorktreeDir: &path}, false), "worktree_dir")
	}
	dots := "a..b/{owner}/{repo}"
	check(t, "dots in a name", CheckWorkerValues(protocol.WorkerValues{Repositories: &dots}, false), "")
}

// check requires no error for an empty want, else an error that holds it.
func check(t *testing.T, name string, err error, want string) {
	t.Helper()
	if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
		t.Errorf("%s: %v, want %q", name, err, want)
	}
}

func TestTheTiersOfAWorkerAreChecked(t *testing.T) {
	tiers := func(harness, tier string, v protocol.TierValues) protocol.WorkerValues {
		return protocol.WorkerValues{Tiers: map[string]map[string]protocol.TierValues{harness: {tier: v}}}
	}
	for name, v := range map[string]protocol.WorkerValues{
		"a model":   tiers("claude", "standard", protocol.TierValues{Model: "opus"}),
		"an effort": tiers("claude", "standard", protocol.TierValues{Effort: "high"}),
	} {
		for _, defaults := range []bool{false, true} {
			if err := CheckWorkerValues(v, defaults); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	for name, v := range map[string]protocol.WorkerValues{
		"no harness name":   tiers("", "standard", protocol.TierValues{Model: "opus"}),
		"no tier":           {Tiers: map[string]map[string]protocol.TierValues{"claude": {}}},
		"no tier name":      tiers("claude", "", protocol.TierValues{Model: "opus"}),
		"nothing set":       tiers("claude", "standard", protocol.TierValues{}),
		"a long tier name":  tiers("claude", strings.Repeat("a", MaxTierNameLength+1), protocol.TierValues{Model: "m"}),
		"a long model":      tiers("claude", "standard", protocol.TierValues{Model: strings.Repeat("a", MaxModelLength+1)}),
		"a control in it":   tiers("claude", "standard", protocol.TierValues{Model: "a\nb"}),
		"a control, effort": tiers("claude", "standard", protocol.TierValues{Effort: "a\x00"}),
	} {
		if err := CheckWorkerValues(v, false); err == nil {
			t.Errorf("%s passes", name)
		}
	}
}
