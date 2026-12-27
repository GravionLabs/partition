package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

const limitsFile = `flows:
  standard: {flow: default}
  sketch: {flow: draft}
routes:
  - {repo: acme/draft, policy: sketch}
  - {policy: standard}
`

var limitRepos = []Repo{{Repo: "acme/shop", Base: "main", User: "a"}, {Repo: "acme/draft", Base: "main", User: "a"}}

func number(n int) *int     { return &n }
func text(s string) *string { return &s }
func withLimits(t *testing.T, limits map[string]protocol.FlowLimits) *File {
	t.Helper()
	f, err := Load(writeFile(t, limitsFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if f, err = f.WithStored(Stored{Repos: limitRepos, Limits: limits}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTheLimitsOfTheStoreAreInThePolicyOfARoute(t *testing.T) {
	all := protocol.FlowLimits{
		Budget: number(7), ConflictBudget: number(2), ChecksTimeoutMinutes: number(30), BaseTimeoutMinutes: number(40),
		RepeatReview: text("changes"), Reproduction: text("required"), Pictures: []string{"web/"},
		Roles: map[string]protocol.FlowRole{"review": {Tier: "strong"}},
	}
	f := withLimits(t, map[string]protocol.FlowLimits{"standard": all})
	_, _, p, err := f.Route("acme/shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Budget != 7 || p.ConflictBudget != 2 || p.ChecksTimeoutMinutes != 30 || p.BaseTimeoutMinutes != 40 ||
		p.RepeatReview != "changes" || p.Reproduction != "required" || !slices.Equal(p.Pictures, []string{"web/"}) ||
		p.Roles["review"].Tier != "strong" {
		t.Errorf("policy %+v", p)
	}
	if warnings := f.UnknownNames(); len(warnings) != 0 {
		t.Errorf("warnings %q", warnings)
	}
	// The state without them has the defaults again: nothing stayed in f.
	g, err := f.WithStored(Stored{Repos: limitRepos})
	if err != nil {
		t.Fatal(err)
	}
	_, _, p, err = g.Route("acme/shop", nil)
	if err != nil || p.Budget != flow.DefaultPolicy("", "").Budget || p.Roles != nil || p.Pictures != nil {
		t.Errorf("without limits %+v, %v", p, err)
	}
}

func TestALimitAFlowDoesNotKnowHasNoEffect(t *testing.T) {
	f := withLimits(t, map[string]protocol.FlowLimits{
		"sketch": {Budget: number(2), Reproduction: text("required"), Roles: map[string]protocol.FlowRole{"review": {Tier: "x"}}},
		"gone":   {Budget: number(2)},
	})
	_, _, p, err := f.Route("acme/draft", nil)
	if err != nil || p.Budget != 2 || p.Reproduction != "" || p.Roles != nil {
		t.Errorf("policy %+v, %v", p, err)
	}
	warnings := strings.Join(f.UnknownNames(), "\n")
	for _, want := range []string{"does not name gone", "flows.sketch.reproduction", "flows.sketch.roles.review.tier"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("no %q in %q", want, warnings)
		}
	}
}

func TestCheckFlowLimits(t *testing.T) {
	f := withLimits(t, nil)
	tier := func(role, tier string) protocol.FlowLimits {
		return protocol.FlowLimits{Roles: map[string]protocol.FlowRole{role: {Tier: tier}}}
	}
	for _, tt := range []struct {
		policy string
		limits protocol.FlowLimits
		want   string
	}{
		{"standard", protocol.FlowLimits{Budget: number(0)}, "flows.standard.budget: 0 is not from 1 to 1000"},
		{"standard", protocol.FlowLimits{ConflictBudget: number(1001)}, "flows.standard.conflict_budget: 1001"},
		{"standard", protocol.FlowLimits{ChecksTimeoutMinutes: number(10081)}, "flows.standard.checks_timeout_minutes: 10081"},
		{"standard", protocol.FlowLimits{BaseTimeoutMinutes: number(-1)}, "flows.standard.base_timeout_minutes: -1"},
		{"standard", protocol.FlowLimits{RepeatReview: text("full")}, "flows.standard.repeat_review"},
		{"standard", protocol.FlowLimits{Reproduction: text("")}, "flows.standard.reproduction"},
		{"standard", protocol.FlowLimits{Pictures: []string{}}, "flows.standard.pictures: names no path"},
		{"standard", protocol.FlowLimits{Pictures: []string{"/web"}}, "flows.standard.pictures[0]"},
		{"standard", tier("nobody", "x"), "flows.standard.roles.nobody.tier"},
		{"standard", tier("review", ""), "flows.standard.roles.review.tier"},
		{"sketch", protocol.FlowLimits{Pictures: []string{"web/"}}, "flows.sketch.pictures: flow draft does not know it"},
		// A policy the file does not name has the checks of the values only.
		{"other", tier("nobody", "x"), "no flow has a role"},
		{"other", protocol.FlowLimits{Budget: number(0)}, "flows.other.budget"},
		{"", protocol.FlowLimits{}, "not the name of a policy"},
	} {
		if err := f.CheckFlowLimits(tt.policy, tt.limits); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s %+v: err = %v, want %q", tt.policy, tt.limits, err, tt.want)
		}
	}
	if err := f.CheckFlowLimits("other", protocol.FlowLimits{Pictures: []string{"web/"}}); err != nil {
		t.Error(err)
	}
}

// Every limit of a file is a moved key: refused at the start, read for the
// import.
func TestALimitInTheFileIsAMovedKey(t *testing.T) {
	path := writeFile(t, `flows:
  standard:
    flow: default
    budget: 2
    conflict_budget: 3
    checks_timeout_minutes: 4
    base_timeout_minutes: 5
    repeat_review: changes
    reproduction: required
    pictures: [web/]
    roles:
      review: {tier: strong, harness: codex}
routes: [{policy: standard}]
`)
	keys := []string{}
	for _, key := range append(FlowLimitKeys(), TierKey("review")) {
		keys = append(keys, "flows.standard."+key)
	}
	_, err := Load(path, flow.Builtin())
	if err == nil || !strings.Contains(err.Error(), strings.Join(keys, ", ")+": is kept in the store") ||
		!strings.Contains(err.Error(), "partition config import "+path) {
		t.Errorf("err = %v", err)
	}
	f, err := LoadMoved(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if got := LimitValues(f.FlowLimits()["standard"]); !slices.Equal(f.MovedKeys(), keys) || len(got) != 8 || got["budget"] != "2" || got["roles.review.tier"] != "strong" {
		t.Errorf("moved %q, limits %v", f.MovedKeys(), got)
	}
}
