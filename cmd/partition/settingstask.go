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
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	settingsTaskUsage = "partition settings task <kind> [--tier <tier>] [--budget <n>] [--run-cost-usd <usd>] " +
		"[--week-cost-usd <usd>] [--max-cost-usd <usd>] [--time-limit-seconds <n>] [--default <key,...>] [--by <user>]"
	settingsBackupUsage = "partition settings backup [--at <HH:MM>] [--time-zone <zone>] [--warn-after <duration>] " +
		"[--default <key,...>] [--by <user>]"
)

// errNoSetting keeps a setting without a key out of a store that has none, so
// that an import is still possible.
var errNoSetting = errors.New("there is no such setting")

// keyChange is what a call of partition settings task or backup asks to change:
// the values of the keys it sets, and the keys that go back to their default.
type keyChange struct {
	set   map[string]any
	reset []string
}

func (c keyChange) empty() bool { return len(c.set)+len(c.reset) == 0 }

// apply is the value old with the change, and the number of keys it sets.
func (c keyChange) apply(old json.RawMessage) (json.RawMessage, int, error) {
	current := map[string]any{}
	if old != nil {
		if err := json.Unmarshal(old, &current); err != nil {
			return nil, 0, err
		}
		// JSON null is a setting without a key.
		if current == nil {
			current = map[string]any{}
		}
	}
	maps.Copy(current, c.set)
	for _, key := range c.reset {
		delete(current, key)
	}
	data, err := json.Marshal(current)
	return data, len(current), err
}

// sets is the value of the flag of a key, which parse reads.
func (c keyChange) sets(key string, parse func(string) (any, error)) func(string) error {
	return func(v string) error {
		value, err := parse(v)
		c.set[key] = value
		return err
	}
}

// parseKeyChange reads a command whose flags, one per key and named as the key
// with dashes, the caller defined with sets, and --default and --by; the error
// is one of usage and was printed.
func parseKeyChange(flags *flag.FlagSet, args, keys []string, change *keyChange,
	stderr io.Writer) (words []string, by string, err error) {
	flags.SetOutput(stderr)
	byFlag := flags.String("by", "", "the user who makes the change (required for one)")
	reset := flags.String("default", "", "keys to set back to their default, separated by commas: "+strings.Join(keys, ", "))
	if words, err = parseAnywhere(flags, args); err != nil {
		return nil, "", err
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name != "default" {
			return
		}
		if change.reset = labelList(*reset); len(change.reset) == 0 {
			err = errors.New("--default names no key")
		}
	})
	for _, key := range change.reset {
		if _, both := change.set[key]; both {
			err = fmt.Errorf("%s is set and set back to its default", key)
		} else if !slices.Contains(keys, key) {
			err = fmt.Errorf("--default: there is no key %q; the keys are %s", key, strings.Join(keys, ", "))
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
	}
	return words, *byFlag, err
}

func textValue(v string) (any, error) {
	if v == "" {
		return nil, errors.New("is empty; --default sets a key back")
	}
	return v, nil
}

// taskSettingsCommand runs partition settings task, which shows and changes the
// limits of one kind of task (ADR 0018).
func taskSettingsCommand(args []string, stdout, stderr io.Writer) int {
	amount := func(v string) (any, error) {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, errors.New("is not an amount")
		}
		return n, nil
	}
	number := func(v string) (any, error) {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, errors.New("is not a number")
		}
		return n, nil
	}
	change := keyChange{set: map[string]any{}}
	flags := flag.NewFlagSet("settings task", flag.ContinueOnError)
	flags.Func("tier", "the tier of the sessions", change.sets("tier", textValue))
	flags.Func("budget", "the sessions of a task that count, 1 to 1000", change.sets("budget", number))
	flags.Func("run-cost-usd", "the known cost of one run past which a start needs --allow-cost", change.sets("run_cost_usd", amount))
	flags.Func("week-cost-usd", "the same for the runs of 7 days", change.sets("week_cost_usd", amount))
	flags.Func("max-cost-usd", "triage: the most its session may spend", change.sets("max_cost_usd", amount))
	flags.Func("time-limit-seconds", "triage: the longest its session may run", change.sets("time_limit_seconds", number))
	words, by, err := parseKeyChange(flags, args, config.TaskLimitKeys(), &change, stderr)
	if err != nil {
		return 2
	}
	if len(words) != 1 || change.empty() == (by != "") {
		fmt.Fprintln(stderr, "partition: usage: "+settingsTaskUsage)
		return 2
	}
	kind := words[0]
	// The checks of config check, of the keys that are set. What cannot be
	// written as JSON, such as infinity, fails them too.
	given := protocol.TaskLimits{}
	if v, ok := change.set["tier"].(string); ok {
		given.Tier = &v
	}
	if v, ok := change.set["budget"].(int); ok {
		given.Budget = &v
	}
	if v, ok := change.set["run_cost_usd"].(float64); ok {
		given.RunCostUSD = &v
	}
	if v, ok := change.set["week_cost_usd"].(float64); ok {
		given.WeekCostUSD = &v
	}
	if v, ok := change.set["max_cost_usd"].(float64); ok {
		given.MaxCostUSD = &v
	}
	if v, ok := change.set["time_limit_seconds"].(int); ok {
		given.TimeLimitSeconds = &v
	}
	if err := config.CheckTaskLimits(kind, given); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if change.empty() {
			return showTaskLimits(ctx, s, kind, stdout)
		}
		changed, err := changeKeys(ctx, s, protocol.TaskSetting(kind), change, by, nil)
		if err != nil {
			return err
		}
		if !changed {
			fmt.Fprintf(stdout, "Nothing changed: tasks.%s has these limits already.\n", clean(kind))
			return nil
		}
		fmt.Fprintf(stdout, "Changed the limits of tasks.%s. They apply to tasks started from now on.\n", clean(kind))
		return nil
	})
}

// changeKeys changes the keys of a setting of the instance; check, which may be
// nil, refuses the value that would be written.
func changeKeys(ctx context.Context, s *store.Store, name string, change keyChange, by string,
	check func(json.RawMessage) error) (changed bool, err error) {
	changed, err = s.UpdateSetting(ctx, store.SettingScope{}, name, by,
		func(_ context.Context, _ store.Tx, old json.RawMessage) (json.RawMessage, error) {
			next, keys, err := change.apply(old)
			if err != nil {
				return nil, fmt.Errorf("setting %s: %w", name, err)
			}
			if old == nil && keys == 0 {
				return nil, errNoSetting
			}
			if check != nil {
				if err := check(next); err != nil {
					return nil, err
				}
			}
			return next, nil
		})
	if errors.Is(err, errNoSetting) {
		return false, nil
	}
	return changed, err
}

// keysOfValue are the keys a value of a setting sets, with their values as text.
type keysOfValue func(json.RawMessage) (map[string]string, error)

// setText says who set a key.
func setText(b dispatcher.SetBy) string {
	return fmt.Sprintf("set by %s at %s", b.By, b.At.Format(time.RFC3339))
}

// printKeys prints every key of a setting of the instance with its value and who
// set it, or its default.
func printKeys(ctx context.Context, s *store.Store, name, prefix string, keys []string,
	defaults map[string]string, valuesOf keysOfValue, stdout io.Writer) error {
	values, setBy, err := dispatcher.KeySetters(ctx, s, name, valuesOf)
	if err != nil {
		return err
	}
	for _, key := range keys {
		if v, ok := values[key]; ok {
			fmt.Fprintf(stdout, "%s.%s: %s, %s\n", prefix, key, clean(v), clean(setText(setBy[key])))
		} else {
			fmt.Fprintf(stdout, "%s.%s: %s, default\n", prefix, key, defaults[key])
		}
	}
	return nil
}

func showTaskLimits(ctx context.Context, s *store.Store, kind string, stdout io.Writer) error {
	policy := flow.DefaultTaskPolicy("", "", kind)
	defaults := map[string]string{"tier": policy.Tier, "budget": strconv.Itoa(policy.Budget),
		"run_cost_usd": "no limit", "week_cost_usd": "no limit"}
	if slices.Contains(config.CostLimitKinds(), kind) {
		run, week := config.DefaultTaskCostLimits(kind)
		defaults["run_cost_usd"] = strconv.FormatFloat(run, 'f', -1, 64)
		defaults["week_cost_usd"] = strconv.FormatFloat(week, 'f', -1, 64)
	}
	if policy.NoTools != nil {
		defaults["max_cost_usd"] = strconv.FormatFloat(policy.NoTools.MaxCostUSD, 'f', -1, 64)
		defaults["time_limit_seconds"] = strconv.Itoa(policy.NoTools.TimeLimitSeconds)
	}
	return printKeys(ctx, s, protocol.TaskSetting(kind), "tasks."+clean(kind), config.TaskLimitKeysOf(kind), defaults,
		func(value json.RawMessage) (map[string]string, error) {
			l, err := config.ParseTaskLimits(value)
			if err != nil || l == nil {
				return map[string]string{}, err
			}
			return config.TaskLimitValues(*l), nil
		}, stdout)
}

// backupSettingsCommand runs partition settings backup, which shows and changes
// when the backup of the day runs and when the last one is too old.
func backupSettingsCommand(args []string, stdout, stderr io.Writer) int {
	change := keyChange{set: map[string]any{}}
	flags := flag.NewFlagSet("settings backup", flag.ContinueOnError)
	flags.Func("at", "the time of day of the backup, HH:MM", change.sets("at", textValue))
	flags.Func("time-zone", "the IANA time zone of --at", change.sets("time_zone", textValue))
	flags.Func("warn-after", "the age of the last good backup above which the state warns, such as 26h", change.sets("warn_after", textValue))
	words, by, err := parseKeyChange(flags, args, config.BackupTimeKeys(), &change, stderr)
	if err != nil {
		return 2
	}
	if len(words) != 0 || change.empty() == (by != "") {
		fmt.Fprintln(stderr, "partition: usage: "+settingsBackupUsage)
		return 2
	}
	// The checks are those of the whole setting: a time needs a zone.
	check := func(value json.RawMessage) error {
		times, err := config.ParseBackupTimes(value)
		if err != nil || times == nil {
			return err
		}
		return config.CheckBackupTimes(*times)
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if change.empty() {
			if err := printKeys(ctx, s, protocol.SettingBackup, "backup", config.BackupTimeKeys(),
				map[string]string{"at": "no backup of the day", "time_zone": "none", "warn_after": "no warning"},
				func(value json.RawMessage) (map[string]string, error) {
					t, err := config.ParseBackupTimes(value)
					if err != nil || t == nil {
						return map[string]string{}, err
					}
					return config.BackupTimeValues(*t), nil
				}, stdout); err != nil {
				return err
			}
			return sayBackupCommand(ctx, s, stdout)
		}
		changed, err := changeKeys(ctx, s, protocol.SettingBackup, change, by, check)
		if err != nil {
			return err
		}
		if !changed {
			fmt.Fprintln(stdout, "Nothing changed: the backup has these settings already.")
		} else {
			fmt.Fprintln(stdout, "Changed the settings of the backup. They apply from the next backup on.")
		}
		return sayBackupCommand(ctx, s, stdout)
	})
}

// sayBackupCommand says when no backup runs, because partition.yaml of the
// dispatcher has no backup.command.
func sayBackupCommand(ctx context.Context, s *store.Store, stdout io.Writer) error {
	configured, err := dispatcher.BackupCommandConfigured(ctx, s)
	switch {
	case err != nil:
		return err
	case configured == nil:
		fmt.Fprintln(stdout, "No dispatcher has said yet whether it has a backup.command; without it no backup runs.")
	case !*configured:
		fmt.Fprintln(stdout, "No backup runs: the partition.yaml of the dispatcher has no backup.command.")
	}
	return nil
}

// addInstanceLimits adds the settings of the limits of the kinds of task and of
// the times of the backup that a file holds for the store.
func addInstanceLimits(file *config.File, moved *[]store.Setting, values *[]string) error {
	add := func(name, key string, v any) error {
		value, err := json.Marshal(v)
		if err != nil {
			return err
		}
		*moved = append(*moved, store.Setting{Name: name, Value: value})
		*values = append(*values, key+": "+string(value))
		return nil
	}
	limits := file.TaskLimits()
	for _, kind := range slices.Sorted(maps.Keys(limits)) {
		if err := add(protocol.TaskSetting(kind), "tasks."+kind, limits[kind]); err != nil {
			return err
		}
	}
	if times := file.BackupTimes(); len(config.BackupTimeValues(times)) != 0 {
		return add(protocol.SettingBackup, "backup", times)
	}
	return nil
}
