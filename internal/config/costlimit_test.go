package config

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestTheDailyCostLimit(t *testing.T) {
	loadMoved := func(section string) (*File, error) {
		return LoadMoved(writeFile(t, validFile+section), flow.Builtin())
	}
	f, err := loadMoved("")
	if err != nil || f.DailyCostLimit != nil {
		t.Fatalf("without the setting: %+v, %v", f, err)
	}
	f, err = loadMoved("daily_cost_limit: {usd: 25.5}\n")
	if err != nil || f.DailyCostLimit.USD != 25.5 || f.DailyCostLimit.Location != time.UTC {
		t.Errorf("default zone: %+v, %v", f, err)
	}
	f, err = loadMoved("daily_cost_limit: {usd: 40, time_zone: Europe/Berlin}\n")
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
		if _, err := loadMoved("daily_cost_limit: " + section + "\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", section, err, want)
		}
	}
}

func TestAMovedKeyIsRefused(t *testing.T) {
	// A key without a value is there too.
	for _, section := range []string{"daily_cost_limit: {usd: 40}\n", "daily_cost_limit:\n"} {
		path := writeFile(t, validFile+section)
		_, err := Load(path, flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), "daily_cost_limit") ||
			!strings.Contains(err.Error(), "partition config import "+path) {
			t.Errorf("%q: err = %v", section, err)
		}
		f, err := LoadMoved(path, flow.Builtin())
		if err != nil || !slices.Equal(f.MovedKeys(), []string{"daily_cost_limit", "repos"}) {
			t.Errorf("%q: moved %v", section, err)
		}
	}
}
