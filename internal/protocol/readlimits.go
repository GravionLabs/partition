// The answer of GET /v1/limits (docs/read.md, "Limits"): for each policy of
// flows, kind of task and the backup, every key that can be set, its default
// and who set it.

package protocol

import (
	"encoding/json"
	"fmt"
	"time"
)

// PathLimits is where a signed-in person with a role reads the limits, with GET.
const PathLimits = "/v1/limits"

// The kinds of the value of a key.
const (
	LimitNumber = "number" // a whole number, from 1 to Max
	LimitAmount = "amount" // a positive amount in USD
	LimitTier   = "tier"
	LimitChoice = "choice" // Choice, or left out
	LimitList   = "list"   // paths
	LimitTime   = "time"   // HH:MM
	LimitZone   = "zone"   // an IANA time zone
	LimitText   = "text"
)

// ReadLimits is the answer of GET /v1/limits.
type ReadLimits struct {
	Version int `json:"version"`
	// MayChange: the person is an admin.
	MayChange bool               `json:"may_change"`
	Policies  []ReadLimitSubject `json:"policies"`
	Tasks     []ReadLimitSubject `json:"tasks"`
	Backup    ReadLimitSubject   `json:"backup"`
	// BackupCommand says whether the dispatcher has a backup.command; absent
	// before one said so.
	BackupCommand *bool `json:"backup_command,omitempty"`
}

// ReadLimitSubject is one setting of the limits.
type ReadLimitSubject struct {
	// Name is that of the setting, as POST /v1/settings takes it.
	Name  string `json:"name"`
	Title string `json:"title"`
	// Flow is that of a policy.
	Flow     string `json:"flow,omitempty"`
	Revision int64  `json:"revision"`
	// Value is what the store holds, null without the setting.
	Value json.RawMessage `json:"value"`
	Keys  []ReadLimitKey  `json:"keys"`
}

// ReadLimitKey is one key of a setting.
type ReadLimitKey struct {
	// Key is as partition settings names it, such as roles.review.tier.
	Key  string `json:"key"`
	Kind string `json:"kind"`
	// Default is what holds while the key is not set; empty for nothing.
	Default string `json:"default"`
	Max     int    `json:"max,omitempty"`
	Choice  string `json:"choice,omitempty"`
	// Unused: the flow of the policy does not know the key.
	Unused bool `json:"unused,omitempty"`
	// By and At name who set the key; absent for a default.
	By string     `json:"by,omitempty"`
	At *time.Time `json:"at,omitempty"`
}

// ValidateReadLimits checks the limits of the web app against their schema.
func ValidateReadLimits(data []byte) error {
	if _, err := check("read-limits.schema.json", data); err != nil {
		return fmt.Errorf("read limits: %w", err)
	}
	return nil
}
