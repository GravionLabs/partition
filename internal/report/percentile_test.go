package report

import (
	"testing"
	"time"
)

func TestThePercentilesOfTheTimes(t *testing.T) {
	minutes := func(all ...int) []time.Duration {
		var out []time.Duration
		for _, m := range all {
			out = append(out, time.Duration(m)*time.Minute)
		}
		return out
	}
	for name, test := range map[string]struct {
		all         []time.Duration
		median, p85 time.Duration
	}{
		"none":        {nil, -1, -1},
		"one":         {minutes(7), 7 * time.Minute, 7 * time.Minute},
		"two":         {minutes(20, 10), 15 * time.Minute, 18*time.Minute + 30*time.Second},
		"odd, repeat": {minutes(5, 5, 9), 5 * time.Minute, 7*time.Minute + 48*time.Second},
		// The place of 85 in 100 of 21 values is that of the 18th.
		"on a value": {minutes(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21),
			11 * time.Minute, 18 * time.Minute},
	} {
		if got := seconds(median(test.all)); got != test.median {
			t.Errorf("%s: median %s, want %s", name, got, test.median)
		}
		if got := seconds(p85(test.all)); got != test.p85 {
			t.Errorf("%s: 85th %s, want %s", name, got, test.p85)
		}
	}
}
