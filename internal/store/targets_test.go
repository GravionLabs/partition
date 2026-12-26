package store_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

func TestCheckTargetRefusesWhatMakesNoSense(t *testing.T) {
	for _, c := range []struct {
		name  string
		value float64
		ok    bool
	}{
		{store.SettingTargetLead, 3600, true},
		{store.SettingTargetLead, 0, false},
		{store.SettingTargetLead, -1, false},
		{store.SettingTargetLead, math.Inf(1), false},
		{store.SettingTargetHandoverRate, 0, true},
		{store.SettingTargetHandoverRate, 1, true},
		{store.SettingTargetHandoverRate, 1.01, false},
		{store.SettingTargetReleaseSuccess, -0.1, false},
		{store.SettingTargetReleaseSuccess, math.NaN(), false},
		{store.SettingTargetConflicts, 0, true},
		{store.SettingTargetConflicts, 2.5, true},
		{store.SettingTargetConflicts, -1, false},
		{"target_of_nothing", 1, false},
	} {
		if err := store.CheckTarget(c.name, c.value); (err == nil) != c.ok {
			t.Errorf("CheckTarget(%s, %v) = %v", c.name, c.value, err)
		}
	}
	// The names are those of the events of their changes.
	for _, name := range store.TargetSettings {
		if !json.Valid([]byte(`"`+name+`"`)) || store.CheckTarget(name, 0.5) != nil {
			t.Errorf("%s is not a target", name)
		}
	}
}
