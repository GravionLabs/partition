package config

import (
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestTheDailyCostLimit(t *testing.T) {
	load := func(section string) (*File, error) {
		return Load(writeFile(t, validFile+section), flow.Builtin())
	}
	f, err := load("")
	if err != nil || f.DailyCostLimit != nil {
		t.Fatalf("without the setting: %+v, %v", f, err)
	}
	f, err = load("daily_cost_limit: {usd: 25.5}\n")
	if err != nil || f.DailyCostLimit.USD != 25.5 || f.DailyCostLimit.Location != time.UTC {
		t.Errorf("default zone: %+v, %v", f, err)
	}
	f, err = load("daily_cost_limit: {usd: 40, time_zone: Europe/Berlin}\n")
	if err != nil || f.DailyCostLimit.Location.String() != "Europe/Berlin" {
		t.Errorf("zone: %+v, %v", f, err)
	}
	for section, want := range map[string]string{
		"{}":                                "daily_cost_limit.usd",
		"{usd: 0}":                          "daily_cost_limit.usd",
		"{usd: -1}":                         "daily_cost_limit.usd",
		"{usd: .inf}":                       "daily_cost_limit.usd",
		"{usd: .nan}":                       "daily_cost_limit.usd",
		"{usd: 1, time_zone: Local}":        "daily_cost_limit.time_zone",
		"{usd: 1, time_zone: Mars/Olympus}": "daily_cost_limit.time_zone",
		"{usd: 1, hours: 2}":                "hours",
	} {
		if _, err := load("daily_cost_limit: " + section + "\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", section, err, want)
		}
	}
}
