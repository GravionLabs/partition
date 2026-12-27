// The limits of a kind of task and the times of the backup are settings of the
// store (ADR 0018): tasks.<kind>.tier, budget, run_cost_usd and week_cost_usd,
// and backup.at, backup.time_zone and backup.warn_after. The file is read with
// them only for their import.

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"go.yaml.in/yaml/v3"
)

var (
	taskLimitKeys = []string{"tier", "budget", "run_cost_usd", "week_cost_usd", "max_cost_usd", "time_limit_seconds"}
	backupKeys    = []string{"at", "time_zone", "warn_after"}
	// costLimitKinds are the kinds of task that have limits of their known cost.
	costLimitKinds = []string{flow.KindObserve, flow.KindLearn, flow.KindProjectReview, flow.KindBreakdown, flow.KindOnboard}
)

// TaskLimitKeys are the keys of a tasks entry that are in the store.
func TaskLimitKeys() []string { return slices.Clone(taskLimitKeys) }

// TaskLimitKeysOf are those a kind of task has: a triage has one session and
// the limits of a session without tools, no other kind has these.
func TaskLimitKeysOf(kind string) []string {
	return slices.DeleteFunc(TaskLimitKeys(), func(key string) bool {
		if kind == flow.KindTriage {
			return key == "budget" || key == "run_cost_usd" || key == "week_cost_usd"
		}
		return key == "max_cost_usd" || key == "time_limit_seconds"
	})
}

// BackupTimeKeys are the keys of backup that are in the store.
func BackupTimeKeys() []string { return slices.Clone(backupKeys) }

// CostLimitKinds are the kinds of task with cost limits.
func CostLimitKinds() []string { return slices.Clone(costLimitKinds) }

// TaskKinds are the kinds of task of the flows of the binary.
func TaskKinds() []string {
	var kinds []string
	for _, fl := range flow.Builtin().All() {
		if t, ok := fl.(flow.TaskFlow); ok && !slices.Contains(kinds, t.TaskKind()) {
			kinds = append(kinds, t.TaskKind())
		}
	}
	return kinds
}

// DefaultTaskCostLimits are the limits of the known cost of one task of a kind
// and of those of 7 days without a setting; zero for a kind without them.
func DefaultTaskCostLimits(kind string) (run, week float64) {
	switch kind {
	case flow.KindObserve:
		return flow.DefaultObserveRunCostUSD, flow.DefaultObserveWeekCostUSD
	case flow.KindLearn:
		return flow.DefaultLearnRunCostUSD, flow.DefaultLearnWeekCostUSD
	case flow.KindOnboard:
		return flow.DefaultOnboardRunCostUSD, flow.DefaultOnboardWeekCostUSD
	case flow.KindProjectReview:
		return flow.DefaultProjectReviewRunCostUSD, flow.DefaultProjectReviewWeekCostUSD
	case flow.KindBreakdown:
		return flow.DefaultBreakdownRunCostUSD, flow.DefaultBreakdownWeekCostUSD
	}
	return 0, 0
}

// checkTaskLimits checks every key of l for a kind that exists. The error names
// the key below tasks.<kind>.
func checkTaskLimits(kind string, l protocol.TaskLimits) error {
	key := "tasks." + kind
	if t := l.Tier; t != nil && (*t == "" || len(*t) > 200 || strings.ContainsFunc(*t, unicode.IsControl)) {
		return fmt.Errorf("%s.tier: %q is not the name of a tier", key, *t)
	}
	if b := l.Budget; b != nil && (*b < 1 || *b > maxBudget) {
		return fmt.Errorf("%s.budget: %d is not from 1 to %d", key, *b, maxBudget)
	}
	if l.Budget != nil && kind == flow.KindTriage {
		return fmt.Errorf("%s.budget: an issue gets one session, so this kind has no budget", key)
	}
	for _, name := range []string{"max_cost_usd", "time_limit_seconds"} {
		if _, set := TaskLimitValues(l)[name]; set && kind != flow.KindTriage {
			return fmt.Errorf("%s.%s: only the kind %s has this limit", key, name, flow.KindTriage)
		}
	}
	if v := l.MaxCostUSD; v != nil && !(*v > 0 && *v <= flow.MaxTriageCostUSD) {
		return fmt.Errorf("%s.max_cost_usd: is a positive amount of at most %d", key, flow.MaxTriageCostUSD)
	}
	if v := l.TimeLimitSeconds; v != nil && (*v < 1 || *v > flow.MaxTriageSeconds) {
		return fmt.Errorf("%s.time_limit_seconds: %d is not from 1 to %d", key, *v, flow.MaxTriageSeconds)
	}
	for _, limit := range []struct {
		name  string
		value *float64
	}{{"run_cost_usd", l.RunCostUSD}, {"week_cost_usd", l.WeekCostUSD}} {
		switch v := limit.value; {
		case v == nil:
		case !slices.Contains(costLimitKinds, kind):
			return fmt.Errorf("%s.%s: only the kinds %s, %s, %s, %s and %s have this limit", key, limit.name,
				flow.KindObserve, flow.KindLearn, flow.KindProjectReview, flow.KindBreakdown, flow.KindOnboard)
		case !(*v > 0) || math.IsInf(*v, 1):
			return fmt.Errorf("%s.%s: is a positive amount", key, limit.name)
		}
	}
	return nil
}

// CheckTaskLimits checks the limits of a kind of task as those of a file are
// checked. The error names the key.
func CheckTaskLimits(kind string, l protocol.TaskLimits) error {
	if !slices.Contains(TaskKinds(), kind) {
		return fmt.Errorf("tasks.%s: there is no kind of task %q; the kinds are %v", kind, kind, TaskKinds())
	}
	return checkTaskLimits(kind, l)
}

// TaskLimitValues are the keys l sets with their values as text.
func TaskLimitValues(l protocol.TaskLimits) map[string]string {
	out := map[string]string{}
	if l.Tier != nil {
		out["tier"] = *l.Tier
	}
	if l.Budget != nil {
		out["budget"] = strconv.Itoa(*l.Budget)
	}
	amount := func(key string, v *float64) {
		if v != nil {
			out[key] = strconv.FormatFloat(*v, 'f', -1, 64)
		}
	}
	amount("run_cost_usd", l.RunCostUSD)
	amount("week_cost_usd", l.WeekCostUSD)
	amount("max_cost_usd", l.MaxCostUSD)
	if l.TimeLimitSeconds != nil {
		out["time_limit_seconds"] = strconv.Itoa(*l.TimeLimitSeconds)
	}
	return out
}

// BackupTimeValues are the keys t sets with their values.
func BackupTimeValues(t protocol.BackupTimes) map[string]string {
	out := map[string]string{}
	for key, v := range map[string]string{"at": t.At, "time_zone": t.TimeZone, "warn_after": t.WarnAfter} {
		if v != "" {
			out[key] = v
		}
	}
	return out
}

// CheckBackupTimes checks the times of the backup. The error names the key.
func CheckBackupTimes(t protocol.BackupTimes) error {
	if t.At != "" {
		if _, err := clock(t.At, false); err != nil {
			return fmt.Errorf("backup.at: %w", err)
		}
		if t.TimeZone == "" {
			return errors.New("backup.time_zone: is required with backup.at")
		}
	}
	// Local would make the time depend on the machine.
	if t.TimeZone == "Local" {
		return errors.New("backup.time_zone: name a time zone such as Europe/Berlin, not Local")
	}
	if _, err := time.LoadLocation(t.TimeZone); err != nil {
		return fmt.Errorf("backup.time_zone: %w", err)
	}
	if t.WarnAfter != "" {
		d, err := time.ParseDuration(t.WarnAfter)
		if err != nil {
			return fmt.Errorf("backup.warn_after: a duration is a string such as 26h: %w", err)
		}
		if d <= 0 {
			return fmt.Errorf("backup.warn_after: duration %q is not positive", t.WarnAfter)
		}
	}
	return nil
}

// LastBackupDue is the last time of t.At that is not after now, zero without
// one. A time the change to summer time skips is the one an hour later.
func LastBackupDue(t protocol.BackupTimes, now time.Time) time.Time {
	if t.At == "" {
		return time.Time{}
	}
	daily := Rhythm{At: t.At, TimeZone: t.TimeZone}
	if due := daily.on(now, 0); !due.After(now) {
		return due
	}
	return daily.on(now, -1)
}

// ParseTaskLimits reads the value of the setting of a kind; null is no limit.
// An unknown field is refused.
func ParseTaskLimits(value json.RawMessage) (*protocol.TaskLimits, error) {
	return parseStrict[protocol.TaskLimits](value)
}

// ParseBackupTimes reads the value of the setting of the backup; null is none.
// An unknown field is refused.
func ParseBackupTimes(value json.RawMessage) (*protocol.BackupTimes, error) {
	return parseStrict[protocol.BackupTimes](value)
}

func parseStrict[T any](value json.RawMessage) (*T, error) {
	var v *T
	dec := json.NewDecoder(strings.NewReader(string(value)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// TaskLimits are the limits the file sets, by kind, for their import.
func (f *File) TaskLimits() map[string]protocol.TaskLimits {
	out := map[string]protocol.TaskLimits{}
	for kind, spec := range f.Tasks {
		l := protocol.TaskLimits{Budget: spec.Budget, RunCostUSD: spec.RunCostUSD, WeekCostUSD: spec.WeekCostUSD}
		if spec.Tier != "" {
			l.Tier = &spec.Tier
		}
		if len(TaskLimitValues(l)) != 0 {
			out[kind] = l
		}
	}
	return out
}

// BackupTimes are the times the file sets, for their import.
func (f *File) BackupTimes() protocol.BackupTimes {
	b := f.Backup
	if b == nil {
		return protocol.BackupTimes{}
	}
	t := protocol.BackupTimes{At: b.At, TimeZone: b.TimeZone}
	if b.WarnAfter != 0 {
		t.WarnAfter = shortDuration(time.Duration(b.WarnAfter))
	}
	return t
}

// shortDuration is d as a person writes it: 26h, not 26h0m0s.
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// movedTaskKeys names the keys of the section tasks that are in the store, also
// those without a value.
func movedTaskKeys(tasks yaml.Node) ([]string, error) {
	var entries map[string]map[string]yaml.Node
	if err := tasks.Decode(&entries); err != nil {
		return nil, fmt.Errorf("tasks: %w", err)
	}
	var moved []string
	for _, kind := range slices.Sorted(maps.Keys(entries)) {
		for _, key := range taskLimitKeys {
			if _, ok := entries[kind][key]; ok {
				moved = append(moved, "tasks."+kind+"."+key)
			}
		}
	}
	return moved, nil
}
