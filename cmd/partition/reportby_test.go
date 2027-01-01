package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestReportRefusesAWrongGrouping(t *testing.T) {
	t.Parallel()
	period := []string{"--since", "2026-12-22"}
	replays := []string{"--replay", "a", "--compare-replay", "b"}
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{append(period, "--by", "slots"), []string{`there is no "slots"`, "flow, model", "repeat_review", "roles.review.tier", "lean_sessions"}},
		{append(replays, "--by", "slots"), []string{`there is no "slots"`, "lean_sessions"}},
		{append(period, "--compare", "2026-12-01", "--by", "budget"), []string{"one period already has the values beside each other"}},
		{append(replays, "--by", "lean_sessions"), []string{"one period already has the values beside each other"}},
	} {
		var stdout, stderr bytes.Buffer
		if code := reportCommand(tc.args, &stdout, &stderr); code != 2 {
			t.Errorf("%v: exit code %d", tc.args, code)
		}
		for _, want := range tc.want {
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("%v: no %q in %s", tc.args, want, stderr.String())
			}
		}
	}
}
