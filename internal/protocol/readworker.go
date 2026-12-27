package protocol

import "time"

// The worker of the state (docs/read.md).

// ReadHarness is a harness of a worker with what the store may set for it.
type ReadHarness struct {
	Harness string   `json:"harness"`
	Models  []string `json:"models"`
	Tiers   []string `json:"tiers,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
}

// ReadWorker is a worker of the state.
type ReadWorker struct {
	User string `json:"user"`
	Name string `json:"name"`
	// UserDisabled marks a worker of a user who is switched off; a dispatcher
	// of an older release does not send it.
	UserDisabled bool `json:"user_disabled,omitempty"`
	// Version is empty when the worker named none: it is unknown.
	Version string `json:"version,omitempty"`
	// VersionDiffers is set when the versions of the worker and of the
	// dispatcher are both known and are not the same.
	VersionDiffers bool `json:"version_differs,omitempty"`
	// FollowsSettings says that the worker names the revision of the settings
	// it applies; one of an older release does not. The four fields after it
	// are only of a worker that does, and a dispatcher of an older release
	// sends none of the five.
	FollowsSettings  bool   `json:"follows_settings"`
	SettingsRevision *int64 `json:"settings_revision,omitempty"`
	// SettingsCurrent says whether the applied revision is the one that holds.
	SettingsCurrent *bool            `json:"settings_current,omitempty"`
	MaxSlots        int              `json:"max_slots,omitempty"`
	RefusedSettings []RefusedSetting `json:"refused_settings,omitempty"`
	// Harnesses are those whose model and effort the store may choose, as the
	// worker named them at its last registration.
	Harnesses []ReadHarness `json:"harnesses,omitempty"`
	Tags      []string      `json:"tags"`
	Slots     int           `json:"slots"`
	Used      int           `json:"used"`
	// Free is what the worker may still take, under its limit if it has one.
	Free int `json:"free"`
	// Limit is the number of its slots it may use, absent where its maximum
	// counts; LimitUntil is when that ends by itself.
	Limit      *int       `json:"limit,omitempty"`
	LimitUntil *time.Time `json:"limit_until,omitempty"`
	// SlotsBy says why that holds, one of the SlotsBy codes, and SlotsUntil
	// when it changes by itself. A dispatcher of an older release sends
	// neither.
	SlotsBy    string     `json:"slots_by,omitempty"`
	SlotsUntil *time.Time `json:"slots_until,omitempty"`
	// KeptWorktrees is the number of the kept worktrees on the machine of the
	// worker and KeptBytes their size, as of its last registration. Both are
	// absent when it did not report.
	KeptWorktrees *int   `json:"kept_worktrees,omitempty"`
	KeptBytes     *int64 `json:"kept_bytes,omitempty"`
	// Kept are the kept worktrees the last registration named; absent for a
	// worker that names none.
	Kept []ReadKept `json:"kept,omitempty"`
	// Preconditions are those of the last registration; absent for a worker
	// that reported none.
	Preconditions   []Precondition `json:"preconditions,omitempty"`
	LastSeen        *time.Time     `json:"last_seen,omitempty"`
	AccountsAtLimit []LimitAccount `json:"accounts_at_limit"`
}
