package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const settingsFlowUsage = "partition settings flow <policy> [--budget <n>] [--conflict-budget <n>] [--checks-timeout-minutes <n>] " +
	"[--base-timeout-minutes <n>] [--repeat-review changes] [--reproduction required] [--pictures <a,b>] " +
	"[--tier <role>=<tier>]... [--default <key,...>] [--config <partition.yaml>] [--by <user>]"

var errNoLimits = errors.New("there is no limit of the flow")

// flowChange is what a call of partition settings flow asks to change.
type flowChange struct {
	set protocol.FlowLimits
	// reset are the keys that go back to their default.
	reset []string
}

// apply is l with the change.
func (c flowChange) apply(l protocol.FlowLimits) protocol.FlowLimits {
	set := func(into **int, v *int) {
		if v != nil {
			*into = v
		}
	}
	set(&l.Budget, c.set.Budget)
	set(&l.ConflictBudget, c.set.ConflictBudget)
	set(&l.ChecksTimeoutMinutes, c.set.ChecksTimeoutMinutes)
	set(&l.BaseTimeoutMinutes, c.set.BaseTimeoutMinutes)
	if c.set.RepeatReview != nil {
		l.RepeatReview = c.set.RepeatReview
	}
	if c.set.Reproduction != nil {
		l.Reproduction = c.set.Reproduction
	}
	if c.set.Pictures != nil {
		l.Pictures = c.set.Pictures
	}
	roles := maps.Clone(l.Roles)
	if roles == nil {
		roles = map[string]protocol.FlowRole{}
	}
	maps.Copy(roles, c.set.Roles)
	for _, key := range c.reset {
		switch key {
		case "budget":
			l.Budget = nil
		case "conflict_budget":
			l.ConflictBudget = nil
		case "checks_timeout_minutes":
			l.ChecksTimeoutMinutes = nil
		case "base_timeout_minutes":
			l.BaseTimeoutMinutes = nil
		case "repeat_review":
			l.RepeatReview = nil
		case "reproduction":
			l.Reproduction = nil
		case "pictures":
			l.Pictures = nil
		default:
			delete(roles, tierRole(key))
		}
	}
	l.Roles = roles
	return l
}

// tierRole is the role of a key roles.<role>.tier, empty for another key.
func tierRole(key string) string {
	rest, ok := strings.CutPrefix(key, "roles.")
	role, isTier := strings.CutSuffix(rest, ".tier")
	if !ok || !isTier {
		return ""
	}
	return role
}

// parseFlowChange reads the flags; the error is one of usage.
func parseFlowChange(args []string, stderr io.Writer) (words []string, change flowChange, by, configPath string, err error) {
	flags := flag.NewFlagSet("settings flow", flag.ContinueOnError)
	flags.SetOutput(stderr)
	byFlag := flags.String("by", "", "the user who makes the change (required for one)")
	configFlag := flags.String("config", "", "partition.yaml, to refuse a key the flow of the policy does not know")
	budget := flags.Int("budget", 0, "worker sessions per item, 1 to 1000")
	conflicts := flags.Int("conflict-budget", 0, "sessions per item that solve conflicts, 1 to 1000")
	checks := flags.Int("checks-timeout-minutes", 0, "the wait for the checks of an approved head, 1 to 10080")
	base := flags.Int("base-timeout-minutes", 0, "the wait for a red base, 1 to 10080")
	repeat := flags.String("repeat-review", "", "changes: the review after a fix looks at what changed since")
	reproduction := flags.String("reproduction", "", "required: a session shows that its test fails without the fix")
	pictures := flags.String("pictures", "", "the paths whose change needs pictures, separated by commas")
	flags.Func("tier", "the tier of a role, as <role>=<tier>; may be given several times", func(v string) error {
		role, tier, ok := strings.Cut(v, "=")
		if !ok || role == "" || tier == "" {
			return errors.New("is not <role>=<tier>")
		}
		if change.set.Roles == nil {
			change.set.Roles = map[string]protocol.FlowRole{}
		}
		change.set.Roles[role] = protocol.FlowRole{Tier: tier}
		return nil
	})
	reset := flags.String("default", "", "keys to set back to their default, separated by commas, such as budget,roles.review.tier")
	if words, err = parseAnywhere(flags, args); err != nil {
		return nil, change, "", "", err
	}
	numbers := map[string]struct {
		into  **int
		value *int
	}{
		"budget":                 {&change.set.Budget, budget},
		"conflict-budget":        {&change.set.ConflictBudget, conflicts},
		"checks-timeout-minutes": {&change.set.ChecksTimeoutMinutes, checks},
		"base-timeout-minutes":   {&change.set.BaseTimeoutMinutes, base},
	}
	flags.Visit(func(f *flag.Flag) {
		if n, ok := numbers[f.Name]; ok {
			*n.into = n.value
		}
		switch f.Name {
		case "repeat-review":
			change.set.RepeatReview = repeat
		case "reproduction":
			change.set.Reproduction = reproduction
		case "pictures":
			change.set.Pictures = labelList(*pictures)
		case "default":
			change.reset = labelList(*reset)
			if len(change.reset) == 0 {
				err = errors.New("--default names no key")
			}
		}
	})
	set := config.LimitValues(change.set)
	for _, key := range change.reset {
		if _, both := set[key]; both {
			err = fmt.Errorf("%s is set and set back to its default", key)
		} else if !slices.Contains(config.FlowLimitKeys(), key) && tierRole(key) == "" {
			err = fmt.Errorf("--default: there is no key %q; the keys are %s and roles.<role>.tier",
				key, strings.Join(config.FlowLimitKeys(), ", "))
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
	}
	return words, change, *byFlag, *configFlag, err
}

// flowSettingsCommand runs partition settings flow, which shows and changes the
// limits of one policy of flows (ADR 0018).
func flowSettingsCommand(args []string, stdout, stderr io.Writer) int {
	words, change, by, configPath, err := parseFlowChange(args, stderr)
	if err != nil {
		return 2
	}
	changes := len(config.LimitValues(change.set))+len(change.reset) != 0
	if len(words) != 1 || changes != (by != "") || (configPath != "" && !changes) {
		fmt.Fprintln(stderr, "partition: usage: "+settingsFlowUsage)
		return 2
	}
	policy := words[0]
	// The checks of config check: without a file those of the values only.
	file := &config.File{}
	if configPath != "" {
		if file, err = config.Load(configPath, flow.Builtin()); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	if err := file.CheckFlowLimits(policy, change.set); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if !changes {
			return showFlowLimits(ctx, s, policy, stdout)
		}
		return changeFlowLimits(ctx, s, policy, change, by, stdout)
	})
}

func changeFlowLimits(ctx context.Context, s *store.Store, policy string, change flowChange, by string, stdout io.Writer) error {
	changed, err := s.UpdateSetting(ctx, store.SettingScope{}, protocol.FlowSetting(policy), by,
		func(_ context.Context, _ store.Tx, old json.RawMessage) (json.RawMessage, error) {
			var current protocol.FlowLimits
			if old != nil {
				if err := json.Unmarshal(old, &current); err != nil {
					return nil, fmt.Errorf("setting %s: %w", protocol.FlowSetting(policy), err)
				}
			}
			next := change.apply(current)
			// A store without the setting stays without it: an import is
			// still possible then.
			if old == nil && len(config.LimitValues(next)) == 0 {
				return nil, errNoLimits
			}
			return json.Marshal(next)
		})
	switch {
	case errors.Is(err, errNoLimits) || err == nil && !changed:
		fmt.Fprintf(stdout, "Nothing changed: flows.%s has these limits already.\n", clean(policy))
	case err != nil:
		return err
	default:
		fmt.Fprintf(stdout, "Changed the limits of flows.%s. They apply to items accepted from now on.\n", clean(policy))
	}
	return nil
}

// limitDefaults are the defaults of the binary, as text.
func limitDefaults() map[string]string {
	return map[string]string{
		"budget":                 strconv.Itoa(flow.DefaultPolicy("", "").Budget),
		"conflict_budget":        strconv.Itoa(flow.DefaultConflictBudget),
		"checks_timeout_minutes": strconv.Itoa(flow.DefaultChecksTimeoutMinutes),
		"base_timeout_minutes":   strconv.Itoa(flow.DefaultBaseTimeoutMinutes),
		"repeat_review":          "a full review",
		"reproduction":           "not asked for",
		"pictures":               "none",
	}
}

// printDefaults prints the keys of a policy the store holds no setting of.
func printDefaults(w io.Writer, prefix string) {
	defaults := limitDefaults()
	for _, key := range config.FlowLimitKeys() {
		fmt.Fprintf(w, "%s.%s: %s, default\n", prefix, key, defaults[key])
	}
	fmt.Fprintf(w, "%s.roles.<role>.tier: as the flow has it, default\n", prefix)
}

// showFlowLimits prints every key of a policy with its value and who set it.
func showFlowLimits(ctx context.Context, s *store.Store, policy string, stdout io.Writer) error {
	history, err := s.InstanceSettingHistory(ctx, protocol.FlowSetting(policy))
	if err != nil {
		return err
	}
	values := map[string]string{}
	setBy := map[string]string{}
	for _, c := range history {
		var l protocol.FlowLimits
		if err := json.Unmarshal(c.Value, &l); err != nil {
			return fmt.Errorf("setting %s: %w", protocol.FlowSetting(policy), err)
		}
		// Who changed a key last is who set it, not who changed another one.
		next := config.LimitValues(l)
		for key, v := range next {
			if old, had := values[key]; !had || old != v {
				setBy[key] = fmt.Sprintf("set by %s at %s", c.By, c.At.Format(time.RFC3339))
			}
		}
		values = next
	}
	defaults := limitDefaults()
	keys := config.FlowLimitKeys()
	for _, key := range slices.Sorted(maps.Keys(values)) {
		if tierRole(key) != "" {
			keys = append(keys, key)
		}
	}
	prefix := "flows." + clean(policy)
	for _, key := range keys {
		if v, ok := values[key]; ok {
			fmt.Fprintf(stdout, "%s.%s: %s, %s\n", prefix, clean(key), clean(v), clean(setBy[key]))
		} else {
			fmt.Fprintf(stdout, "%s.%s: %s, default\n", prefix, key, defaults[key])
		}
	}
	fmt.Fprintf(stdout, "%s.roles.<role>.tier of every other role: as the flow has it, default\n", prefix)
	return nil
}
