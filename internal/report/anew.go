package report

import (
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// onlyTakenBack says that all an item did since a time was to be withdrawn or
// closed, as the issue of a merged item is: that alone is no activity.
func onlyTakenBack(evs []store.Event, since time.Time) bool {
	found := false
	for _, ev := range evs {
		if ev.Time.Before(since) {
			continue
		}
		if ev.Type != events.ItemWithdrawn && ev.Type != events.ItemClosed {
			return false
		}
		found = true
	}
	return found
}

// forgetAcceptance drops what an acceptance that no longer stands said of an
// item, so that the next one starts its time anew: one that was withdrawn
// before a merge, or one whose merge was taken back.
func (item *Item) forgetAcceptance(withdrawn, reverted bool) {
	if withdrawn {
		item.AcceptedAt, item.requestedAt, item.byTrain = nil, nil, false
	}
	if reverted {
		item.AcceptedAt, item.MergedAt = nil, nil
	}
}
