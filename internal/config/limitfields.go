// What a setting of limits can hold: every key with its kind and the default
// that holds without it, for the pages of the web app (GET /v1/limits).

package config

import (
	"maps"
	"slices"
	"strconv"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// PolicyNames are the policies of flows of the file, by name.
func (f *File) PolicyNames() []string { return slices.Sorted(maps.Keys(f.policies)) }

// FlowLimitFields are the keys of the policy that can be set, and those of the
// store its flow does not know, which have no effect. It returns the name of
// the flow too.
func (f *File) FlowLimitFields(policy string) (string, []protocol.ReadLimitKey) {
	r, ok := f.policies[policy]
	if !ok {
		return "", nil
	}
	number := func(key string, value, highest int) protocol.ReadLimitKey {
		return protocol.ReadLimitKey{Key: key, Kind: protocol.LimitNumber, Default: strconv.Itoa(value), Max: highest}
	}
	keys := []protocol.ReadLimitKey{
		number("budget", r.policy.Budget, maxBudget),
		number("conflict_budget", r.policy.ConflictBudget, maxBudget),
		number("checks_timeout_minutes", r.policy.ChecksTimeoutMinutes, maxTimeout),
		number("base_timeout_minutes", r.policy.BaseTimeoutMinutes, maxTimeout),
	}
	if _, known := r.fl.(flow.PolicyRepeatReview); known {
		keys = append(keys, protocol.ReadLimitKey{Key: "repeat_review", Kind: protocol.LimitChoice, Choice: flow.RepeatReviewChanges})
	}
	if _, known := r.fl.(flow.PolicyReproduction); known {
		keys = append(keys, protocol.ReadLimitKey{Key: "reproduction", Kind: protocol.LimitChoice, Choice: flow.ReproductionRequired})
	}
	if _, known := r.fl.(flow.PolicyPictures); known {
		keys = append(keys, protocol.ReadLimitKey{Key: "pictures", Kind: protocol.LimitList})
	}
	for _, role := range r.fl.Roles() {
		keys = append(keys, protocol.ReadLimitKey{Key: TierKey(role), Kind: protocol.LimitTier, Default: defaultTier(r.policy, role)})
	}
	return r.flow, append(keys, unusedKeys(LimitValues(f.limits[policy]), keys)...)
}

// defaultTier is the tier of the sessions of a role before the policy goes over
// to the strong one, as the default flow chooses it.
func defaultTier(p flow.Policy, role string) string {
	if t := p.Roles[role].Tier; t != "" {
		return t
	}
	if role == flow.RoleReview || role == flow.RoleRepair || role == flow.RoleCheckReport {
		return p.StrongTier
	}
	return p.Tier
}

// unusedKeys are the set keys that none of known names.
func unusedKeys(set map[string]string, known []protocol.ReadLimitKey) []protocol.ReadLimitKey {
	var out []protocol.ReadLimitKey
	for _, key := range slices.Sorted(maps.Keys(set)) {
		if !slices.ContainsFunc(known, func(k protocol.ReadLimitKey) bool { return k.Key == key }) {
			out = append(out, protocol.ReadLimitKey{Key: key, Kind: protocol.LimitText, Unused: true})
		}
	}
	return out
}

// TaskLimitFields are the keys of a kind of task that can be set.
func TaskLimitFields(kind string) []protocol.ReadLimitKey {
	p := flow.DefaultTaskPolicy("", "", kind)
	keys := []protocol.ReadLimitKey{{Key: "tier", Kind: protocol.LimitTier, Default: p.Tier}}
	if p.NoTools != nil {
		return append(keys,
			protocol.ReadLimitKey{Key: "max_cost_usd", Kind: protocol.LimitAmount, Default: strconv.FormatFloat(p.NoTools.MaxCostUSD, 'f', -1, 64)},
			protocol.ReadLimitKey{Key: "time_limit_seconds", Kind: protocol.LimitNumber, Default: strconv.Itoa(p.NoTools.TimeLimitSeconds), Max: flow.MaxTriageSeconds})
	}
	keys = append(keys, protocol.ReadLimitKey{Key: "budget", Kind: protocol.LimitNumber, Default: strconv.Itoa(p.Budget), Max: maxBudget})
	if slices.Contains(costLimitKinds, kind) {
		run, week := DefaultTaskCostLimits(kind)
		keys = append(keys,
			protocol.ReadLimitKey{Key: "run_cost_usd", Kind: protocol.LimitAmount, Default: strconv.FormatFloat(run, 'f', -1, 64)},
			protocol.ReadLimitKey{Key: "week_cost_usd", Kind: protocol.LimitAmount, Default: strconv.FormatFloat(week, 'f', -1, 64)})
	}
	return keys
}

// BackupTimeFields are the keys of the backup that can be set; without them
// there is no backup of the day and no warning.
func BackupTimeFields() []protocol.ReadLimitKey {
	return []protocol.ReadLimitKey{
		{Key: "at", Kind: protocol.LimitTime},
		{Key: "time_zone", Kind: protocol.LimitZone},
		{Key: "warn_after", Kind: protocol.LimitText},
	}
}
