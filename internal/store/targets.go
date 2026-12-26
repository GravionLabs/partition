// The targets a person sets for four figures of the report (docs/report.md).
// They are settings of the instance (ADR 0010), one each, read by the report
// and by nothing that acts.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
)

// The settings of the targets. The value of each is a number, or null for none.
const (
	// SettingTargetLead is the most seconds the 85th percentile of the time
	// from accepted to merged may be.
	SettingTargetLead = "target_lead_p85_seconds"
	// SettingTargetHandoverRate is the largest share of items handed over.
	SettingTargetHandoverRate = "target_handover_rate"
	// SettingTargetConflicts is the most conflicts per merged item.
	SettingTargetConflicts = "target_conflicts_per_merged_item"
	// SettingTargetReleaseSuccess is the smallest success rate of the releases.
	SettingTargetReleaseSuccess = "target_release_success_rate"
)

// TargetSettings are the names of the four settings.
var TargetSettings = []string{
	SettingTargetLead, SettingTargetHandoverRate, SettingTargetConflicts, SettingTargetReleaseSuccess,
}

// Targets are the targets that are set; nil is one that is not.
type Targets struct {
	LeadP85Seconds     *float64
	HandoverRate       *float64
	ConflictsPerItem   *float64
	ReleaseSuccessRate *float64
}

func (t *Targets) field(name string) *(*float64) {
	switch name {
	case SettingTargetLead:
		return &t.LeadP85Seconds
	case SettingTargetHandoverRate:
		return &t.HandoverRate
	case SettingTargetConflicts:
		return &t.ConflictsPerItem
	case SettingTargetReleaseSuccess:
		return &t.ReleaseSuccessRate
	}
	return nil
}

// CheckTarget refuses a value that makes no sense as the target of a setting.
func CheckTarget(name string, value float64) error {
	bad := math.IsNaN(value) || math.IsInf(value, 0)
	switch name {
	case SettingTargetLead:
		if bad || value <= 0 {
			return fmt.Errorf("%s: a time must be positive", name)
		}
	case SettingTargetConflicts:
		if bad || value < 0 {
			return fmt.Errorf("%s: a number of conflicts is 0 or more", name)
		}
	case SettingTargetHandoverRate, SettingTargetReleaseSuccess:
		if bad || value < 0 || value > 1 {
			return fmt.Errorf("%s: a share is from 0 %% to 100 %%", name)
		}
	default:
		return fmt.Errorf("%s is not a target", name)
	}
	return nil
}

// Targets returns the targets that are set. A value it cannot use is an error.
func (s *Store) Targets(ctx context.Context) (Targets, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return Targets{}, err
	}
	var out Targets
	for _, set := range settings {
		field := out.field(set.Name)
		if field == nil || set.Scope != (SettingScope{}) {
			continue
		}
		var value *float64
		if err := json.Unmarshal(set.Value, &value); err != nil {
			return Targets{}, fmt.Errorf("store: %s: %w", set.Name, err)
		}
		if value != nil {
			if err := CheckTarget(set.Name, *value); err != nil {
				return Targets{}, fmt.Errorf("store: %w", err)
			}
		}
		*field = value
	}
	return out, nil
}
