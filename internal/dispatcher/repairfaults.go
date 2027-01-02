// The faults a repair session reported that are not of its change (ADR 0006):
// the session writes nothing about them, the dispatcher does.

package dispatcher

import (
	"context"
	"fmt"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// EventRepairFaultRecorded records what became of a fault of a repair session,
// once per fault; its payload is a faultRecord.
const EventRepairFaultRecorded = "item.fault_recorded"

const (
	// maxRepairIssues is how many issues one repair session may lead to. The
	// comments on open issues do not count.
	maxRepairIssues = 3
	// maxLeft is the length to which the titles of the other faults are cut.
	maxLeft = 6000
)

// fileFaults writes the faults of a repair session as issues or comments, and
// names those over the limit in a comment on the item.
func (r *Reactor) fileFaults(ctx context.Context, held store.Held, ref store.ItemRef, w write) error {
	if r.releaseHost == nil {
		return errNoCodeHost
	}
	list, err := r.repairFaults(ctx, held, ref, w)
	if err != nil {
		return err
	}
	written, err := r.writeFaultList(ctx, held, list)
	if err != nil {
		return err
	}
	text := leftFaults(list, written)
	if text == "" {
		return nil
	}
	return r.releaseHost.CommentFault(ctx, ref.Repo, ref.Number, list.mark, text)
}

// repairFaults are the faults of a repair session as the dispatcher writes them.
func (r *Reactor) repairFaults(ctx context.Context, held store.Held, ref store.ItemRef, w write) (faultList, error) {
	said := fmt.Sprintf("A repair session of #%d", ref.Number)
	list := faultList{
		ref: ref, mark: events.FaultMark{Item: ref.Number, Write: w.position}, event: EventRepairFaultRecorded,
		found: said + " found this, which is not a fault of its change, and the partition dispatcher wrote it. " +
			"It is not released: a person reads it and marks it ready, or closes it.",
		seen: said + " saw this fault, which is not one of its change.", criterion: "The test or check above passes.",
	}
	var known []int
	for _, f := range w.Action.Faults {
		fault := repairFault(f)
		if fault.named == ref.Number {
			// The issue of the item is about its change, not about this.
			fault.named = 0
		}
		if fault.named > 0 {
			known = append(known, fault.named)
		}
		list.faults = append(list.faults, fault)
	}
	var log []store.Event
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		if list.replay, err = r.replay.has(ctx, tx, ref); err != nil {
			return err
		}
		log, err = r.store.EventsAfterTx(ctx, tx, ref, w.position)
		return err
	})
	if err != nil {
		return list, err
	}
	if list.records, err = faultRecords(log, list); err != nil {
		return list, err
	}
	if list.issues, err = r.releaseHost.FaultIssues(ctx, ref.Repo, list.mark, w.at.Add(-runSearchMargin), known); err != nil {
		return list, err
	}
	list.place = func(_ context.Context, fault reportedFault, before []flow.WrittenFault) (placedFault, error) {
		if list.replay {
			// The clean-up of the run may be over before this write.
			return placedFault{result: flow.FaultLeft}, nil
		}
		return placeRepairFault(fault, before, list.issues), nil
	}
	if !list.replay && w.Action.Name == flow.ClaimBase {
		// The first fault is that of the red base: its issue is the repair.
		list.recorded = func(ctx context.Context, tx store.Tx, fault int, written flow.WrittenFault) error {
			if fault != 1 {
				return nil
			}
			return repairNames{store: r.store, log: r.log}.ofSession(ctx, tx, ref, written.Issue, w.position)
		}
	}
	return list, nil
}

// placeRepairFault says what becomes of a fault: a comment on the open issue it
// names, else a new issue, as long as the session has one left.
func placeRepairFault(fault reportedFault, before []flow.WrittenFault, found []events.FaultIssue) placedFault {
	if isOpen(found, fault.named) {
		return placedFault{result: flow.FaultCommented, issue: fault.named}
	}
	created := 0
	for _, w := range before {
		if w.Result == flow.FaultCreated {
			created++
		}
	}
	if created >= maxRepairIssues {
		return placedFault{result: flow.FaultLeft}
	}
	return placedFault{result: flow.FaultCreated}
}

// repairFault is a fault of a repair session with its sections.
func repairFault(f protocol.RepairFault) reportedFault {
	return reportedFault{title: f.Title, named: f.Issue, sections: []faultSection{
		{"Test or check", f.Check, faultText}, {"Run", f.Run, faultText}, {"Error", f.Error, faultSteps},
	}}
}

// leftFaults is the comment on the item that names the faults without an issue,
// empty when each has one.
func leftFaults(list faultList, written []flow.WrittenFault) string {
	var left, issues []string
	for _, w := range written {
		if w.Result == flow.FaultLeft {
			left = append(left, "- "+w.Title)
		} else {
			issues = append(issues, fmt.Sprintf("#%d", w.Issue))
		}
	}
	if len(left) == 0 {
		return ""
	}
	var b strings.Builder
	why := fmt.Sprintf("opens at most %d issues for one session. It wrote to %s;", maxRepairIssues, strings.Join(issues, ", "))
	if list.replay {
		why = "opens no issue for a fault found in a replay run:"
	}
	fmt.Fprintf(&b, "%s\nA repair session of this issue reported %d faults that are not of its change. The partition dispatcher "+
		"%s the faults below have no issue.%s\n", list.mark, len(written), why, inert)
	fence(&b, cut(strings.Join(left, "\n"), maxLeft))
	return b.String()
}
