// The limits of a flows entry are settings of the store (ADR 0018): budget,
// conflict_budget, checks_timeout_minutes, base_timeout_minutes,
// repeat_review, reproduction, pictures and roles.<role>.tier. The file is read
// with them only for their import.

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"go.yaml.in/yaml/v3"
)

// flowLimitKeys are the keys of a flows entry that are in the store, without
// roles.<role>.tier.
var flowLimitKeys = []string{
	"budget", "conflict_budget", "checks_timeout_minutes", "base_timeout_minutes",
	"repeat_review", "reproduction", "pictures",
}

// FlowLimitKeys are those keys.
func FlowLimitKeys() []string { return slices.Clone(flowLimitKeys) }

// TierKey is the key of the tier of a role in a flows entry.
func TierKey(role string) string { return "roles." + role + ".tier" }

// movedFlowKeys names the limits a file has in its section flows, also those
// without a value.
func movedFlowKeys(flows yaml.Node) ([]string, error) {
	var entries map[string]map[string]yaml.Node
	if err := flows.Decode(&entries); err != nil {
		return nil, fmt.Errorf("flows: %w", err)
	}
	var moved []string
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		entry, prefix := entries[name], "flows."+name+"."
		for _, key := range flowLimitKeys {
			if _, ok := entry[key]; ok {
				moved = append(moved, prefix+key)
			}
		}
		node, ok := entry["roles"]
		if !ok {
			continue
		}
		var roles map[string]map[string]yaml.Node
		if err := node.Decode(&roles); err != nil {
			return nil, fmt.Errorf("%sroles: %w", prefix, err)
		}
		for _, role := range slices.Sorted(maps.Keys(roles)) {
			if _, ok := roles[role]["tier"]; ok {
				moved = append(moved, prefix+TierKey(role))
			}
		}
	}
	return moved, nil
}

// limitsOf are the limits a flows entry of a file sets.
func limitsOf(spec FlowSpec) protocol.FlowLimits {
	l := protocol.FlowLimits{
		Budget: spec.Budget, ConflictBudget: spec.ConflictBudget,
		ChecksTimeoutMinutes: spec.ChecksTimeoutMinutes, BaseTimeoutMinutes: spec.BaseTimeoutMinutes,
		RepeatReview: spec.RepeatReview, Reproduction: spec.Reproduction, Pictures: spec.Pictures,
	}
	for name, role := range spec.Roles {
		if role.Tier != "" {
			if l.Roles == nil {
				l.Roles = map[string]protocol.FlowRole{}
			}
			l.Roles[name] = protocol.FlowRole{Tier: role.Tier}
		}
	}
	return l
}

// FlowLimits are the limits the file sets, by policy, for their import.
func (f *File) FlowLimits() map[string]protocol.FlowLimits {
	out := map[string]protocol.FlowLimits{}
	for name, spec := range f.Flows {
		if l := limitsOf(spec); len(LimitValues(l)) != 0 {
			out[name] = l
		}
	}
	return out
}

// LimitValues are the keys l sets with their values as text.
func LimitValues(l protocol.FlowLimits) map[string]string {
	out := map[string]string{}
	number := func(key string, v *int) {
		if v != nil {
			out[key] = strconv.Itoa(*v)
		}
	}
	text := func(key string, v *string) {
		if v != nil {
			out[key] = *v
		}
	}
	number("budget", l.Budget)
	number("conflict_budget", l.ConflictBudget)
	number("checks_timeout_minutes", l.ChecksTimeoutMinutes)
	number("base_timeout_minutes", l.BaseTimeoutMinutes)
	text("repeat_review", l.RepeatReview)
	text("reproduction", l.Reproduction)
	if l.Pictures != nil {
		out["pictures"] = strings.Join(l.Pictures, ",")
	}
	for name, role := range l.Roles {
		out[TierKey(name)] = role.Tier
	}
	return out
}

// limit is one key of the limits: apply checks it and puts it into a policy. A
// refused one leaves the policy as it is.
type limit struct {
	key   string
	apply func(p *flow.Policy) error
}

// limitsFor are the keys l sets, as they apply to a policy of the flow fl,
// which is named in the errors. With a nil fl, a policy whose flow is not
// known, only the values are checked.
func limitsFor(l protocol.FlowLimits, fl flow.Flow, named string) []limit {
	var out []limit
	add := func(set bool, key string, apply func(p *flow.Policy) error) {
		if set {
			out = append(out, limit{key: key, apply: apply})
		}
	}
	number := func(key string, v *int, highest int, into func(p *flow.Policy) *int) {
		add(v != nil, key, func(p *flow.Policy) error {
			if *v < 1 || *v > highest {
				return fmt.Errorf("%d is not from 1 to %d", *v, highest)
			}
			*into(p) = *v
			return nil
		})
	}
	unknown := func(known bool) error {
		if fl != nil && !known {
			return fmt.Errorf("flow %s does not know it", named)
		}
		return nil
	}
	add(l.Reproduction != nil, "reproduction", func(p *flow.Policy) error {
		_, known := fl.(flow.PolicyReproduction)
		if err := unknown(known); err != nil {
			return err
		}
		if *l.Reproduction != flow.ReproductionRequired {
			return fmt.Errorf("%q is not %s; leave the key out to ask for nothing", *l.Reproduction, flow.ReproductionRequired)
		}
		p.Reproduction = *l.Reproduction
		return nil
	})
	add(l.RepeatReview != nil, "repeat_review", func(p *flow.Policy) error {
		_, known := fl.(flow.PolicyRepeatReview)
		if err := unknown(known); err != nil {
			return err
		}
		if *l.RepeatReview != flow.RepeatReviewChanges {
			return fmt.Errorf("%q is not %s; leave the key out for a full review", *l.RepeatReview, flow.RepeatReviewChanges)
		}
		p.RepeatReview = *l.RepeatReview
		return nil
	})
	add(l.Pictures != nil, "pictures", func(p *flow.Policy) error {
		_, known := fl.(flow.PolicyPictures)
		if err := unknown(known); err != nil {
			return err
		}
		// checkPaths names the key itself; the caller does too.
		if err := checkPaths("", l.Pictures, "ask for no pictures"); err != nil {
			return errors.New(strings.TrimPrefix(err.Error(), ": "))
		}
		p.Pictures = slices.Clone(l.Pictures)
		return nil
	})
	number("budget", l.Budget, maxBudget, func(p *flow.Policy) *int { return &p.Budget })
	number("conflict_budget", l.ConflictBudget, maxBudget, func(p *flow.Policy) *int { return &p.ConflictBudget })
	number("checks_timeout_minutes", l.ChecksTimeoutMinutes, maxTimeout, func(p *flow.Policy) *int { return &p.ChecksTimeoutMinutes })
	number("base_timeout_minutes", l.BaseTimeoutMinutes, maxTimeout, func(p *flow.Policy) *int { return &p.BaseTimeoutMinutes })
	for _, name := range slices.Sorted(maps.Keys(l.Roles)) {
		out = append(out, tierLimit(name, l.Roles[name].Tier, fl, named))
	}
	return out
}

// tierLimit is the key roles.<role>.tier.
func tierLimit(role, tier string, fl flow.Flow, named string) limit {
	return limit{key: TierKey(role), apply: func(p *flow.Policy) error {
		if fl != nil && !slices.Contains(fl.Roles(), role) {
			return fmt.Errorf("flow %s has no role %q; its roles are %v", named, role, fl.Roles())
		}
		if fl == nil && !issueRole(role) {
			return fmt.Errorf("no flow has a role %q", role)
		}
		if tier == "" || len(tier) > 200 || strings.ContainsFunc(tier, unicode.IsControl) {
			return fmt.Errorf("%q is not the name of a tier", tier)
		}
		roles := maps.Clone(p.Roles)
		if roles == nil {
			roles = map[string]flow.RoleOverride{}
		}
		override := roles[role]
		override.Tier = tier
		roles[role] = override
		p.Roles = roles
		return nil
	}}
}

// issueRole reports whether a version of a flow of issues has the role.
func issueRole(role string) bool {
	return slices.ContainsFunc(flow.Builtin().All(), func(fl flow.Flow) bool {
		return !flow.IsTask(fl) && slices.Contains(fl.Roles(), role)
	})
}

// applyLimits checks every key of l and puts it into p. The error names the key
// below prefix.
func applyLimits(prefix, named string, fl flow.Flow, l protocol.FlowLimits, p *flow.Policy) error {
	for _, k := range limitsFor(l, fl, named) {
		if err := k.apply(p); err != nil {
			// An error of one entry of a list starts with its index.
			sep := ": "
			if strings.HasPrefix(err.Error(), "[") {
				sep = ""
			}
			return fmt.Errorf("%s.%s%s%w", prefix, k.key, sep, err)
		}
	}
	return nil
}

// CheckFlowLimits checks limits of a policy as those of a file were checked:
// the values, and for a policy f names what its flow and version know. The
// error names the key.
func (f *File) CheckFlowLimits(policy string, l protocol.FlowLimits) error {
	if policy == "" || len(policy) > 190 || strings.ContainsFunc(policy, unicode.IsControl) {
		return fmt.Errorf("flows: %q is not the name of a policy", policy)
	}
	r := f.policies[policy]
	var scratch flow.Policy
	return applyLimits("flows."+policy, r.named, r.fl, l, &scratch)
}

// withLimits is the policy of a flows entry with the limits of the store. A key
// its flow does not know has no effect.
func (f *File) withLimits(name string, r resolved) flow.Policy {
	p := r.policy
	for _, k := range limitsFor(f.limits[name], r.fl, r.named) {
		// UnknownNames says which have no effect.
		_ = k.apply(&p)
	}
	return p
}

// idleLimits says which limits of the store have no effect with f.
func (f *File) idleLimits() []string {
	var warnings []string
	for _, name := range slices.Sorted(maps.Keys(f.limits)) {
		if len(LimitValues(f.limits[name])) == 0 {
			continue
		}
		r, named := f.policies[name]
		if !named {
			// A File without flows is one that no file was read for.
			if len(f.policies) != 0 {
				warnings = append(warnings, fmt.Sprintf("flows does not name %s, whose limits in the store have no effect", name))
			}
			continue
		}
		var scratch flow.Policy
		for _, k := range limitsFor(f.limits[name], r.fl, r.named) {
			if err := k.apply(&scratch); err != nil {
				warnings = append(warnings, fmt.Sprintf("flows.%s.%s of the store has no effect: %v", name, k.key, err))
			}
		}
	}
	return warnings
}

// ParseFlowLimits reads the value of the setting of a policy; null is no limit.
// An unknown field is refused.
func ParseFlowLimits(value json.RawMessage) (*protocol.FlowLimits, error) {
	var l *protocol.FlowLimits
	dec := json.NewDecoder(strings.NewReader(string(value)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return nil, err
	}
	return l, nil
}
