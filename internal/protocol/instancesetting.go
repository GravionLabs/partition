package protocol

import "strings"

// SettingTaskPrefix starts the name of the setting of the instance that holds
// the limits of one kind of task: task:<kind>.
const SettingTaskPrefix = "task:"

// SettingBackup is the setting of the instance that says when the backup of the
// day runs and when the last one is too old.
const SettingBackup = "backup"

// TaskSetting is the name of the setting of a kind of task.
func TaskSetting(kind string) string { return SettingTaskPrefix + kind }

// TaskSettingKind is the kind of task a setting is of; false for another
// setting.
func TaskSettingKind(name string) (string, bool) {
	kind, ok := strings.CutPrefix(name, SettingTaskPrefix)
	return kind, ok && kind != ""
}

// TaskLimits is the value of the setting of a kind of task: the keys of a tasks
// entry that are in the store. A key that is left out has the default of the
// binary.
type TaskLimits struct {
	Tier        *string  `json:"tier,omitempty"`
	Budget      *int     `json:"budget,omitempty"`
	RunCostUSD  *float64 `json:"run_cost_usd,omitempty"`
	WeekCostUSD *float64 `json:"week_cost_usd,omitempty"`
	// MaxCostUSD and TimeLimitSeconds are the limits of a session without
	// tools; only the kind triage has them.
	MaxCostUSD       *float64 `json:"max_cost_usd,omitempty"`
	TimeLimitSeconds *int     `json:"time_limit_seconds,omitempty"`
}

// BackupTimes is the value of SettingBackup: the keys of backup that are in the
// store. Empty is a key that is left out.
type BackupTimes struct {
	// At is the time of day, HH:MM of TimeZone, at which the dispatcher runs
	// backup.command once a day.
	At string `json:"at,omitempty"`
	// TimeZone is the IANA name of the zone of At.
	TimeZone string `json:"time_zone,omitempty"`
	// WarnAfter is the age of the last good backup above which the state warns,
	// as a duration such as 26h.
	WarnAfter string `json:"warn_after,omitempty"`
}
