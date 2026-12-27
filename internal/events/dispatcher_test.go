package events_test

import (
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

// TestTheTypesOfTheReactionsKeepTheirValues: event logs hold these values, so
// a type may move and be renamed, but not change.
func TestTheTypesOfTheReactionsKeepTheirValues(t *testing.T) {
	t.Parallel()
	for got, want := range map[string]string{
		events.TrackerWrite:             "tracker.write",
		events.TrackerWriteDone:         "tracker.write_done",
		events.TrackerWriteFailed:       "tracker.write_failed",
		events.MergeWaits:               "item.merge_waits",
		events.ProposalWritten:          "proposal.written",
		events.ProposalState:            "proposal.state",
		events.SyncStopped:              "release.sync_stopped",
		events.SyncCommentDropped:       "release.sync_comment_dropped",
		events.DependencyReported:       "dependency.reported",
		events.DependencyAlertsRead:     "dependency.alerts_read",
		events.DependencyAlertsReported: "dependency.alerts_reported",
		events.CodeScanningRead:         "code_scanning.read",
		events.CodeScanningDue:          "code_scanning.due",
		events.CodeScanningReported:     "code_scanning.reported",
		events.SecretScanningRead:       "secret_scanning.read",
		events.SecretScanningOpen:       "secret_scanning.open",
		events.FlakyReported:            "check.flaky_reported",
	} {
		if got != want {
			t.Errorf("the type is %q, want %q", got, want)
		}
	}
}
