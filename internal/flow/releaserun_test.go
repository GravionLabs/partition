package flow_test

import (
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

// A release run that cannot be read, or is gone from the list, does not hold the
// release for good: after the time a run may take a person is asked.
func TestAReleaseRunThatCannotBeFollowedAsksAPerson(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "release/next")
	policy.Release = &flow.ReleaseSettings{ReleaseWorkflow: "release.yml", Faults: "propose"}
	// decideRelease decides at 9:00.
	now := time.Date(2030, 1, 2, 9, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		age  time.Duration
		seen bool
		read flow.ReleaseRunRead
		step string
		says string
	}{
		"a failed read in time":  {age: time.Minute, read: flow.ReleaseRunRead{Error: "HTTP 502"}, step: flow.StepReleasing, says: "HTTP 502"},
		"failed reads too long":  {age: 61 * time.Minute, read: flow.ReleaseRunRead{Error: "HTTP 403"}, step: flow.StepAsking, says: "HTTP 403"},
		"a seen run that is out": {age: 61 * time.Minute, seen: true, step: flow.StepAsking, says: "not listed"},
		"a seen run, in time":    {age: time.Minute, seen: true, step: flow.StepReleasing},
	} {
		t.Run(name, func(t *testing.T) {
			state := flow.ReleaseState{Commit: commitA, Merge: commitA, MergedAt: now.Add(-tc.age)}
			if tc.seen {
				state.Deploy = &flow.ReleaseRun{ID: 1, URL: "u", Started: now.Add(-tc.age)}
			}
			step, got := decideRelease(t, policy, flow.StepReleasing, state, flow.EventReleaseRunAnswered, tc.read)
			if step != tc.step || !strings.Contains(got.Waiting, tc.says) {
				t.Errorf("%s: %q", step, got.Waiting)
			}
		})
	}
}
