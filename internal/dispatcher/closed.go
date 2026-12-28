package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// A handed-over item ends when its issue is closed. No flow decides that: a
// released version decides what it always did, so the dispatcher moves the item
// to flow.StepClosed, whatever its flow and version.

// writeUnmark is the kind of the tracker write that removes the label of a
// handover from an item that has ended. It writes no comment and is tried by
// time like a close, as an ended item may get no further event.
const writeUnmark = "unmark"

// writeMark is the kind of the tracker write that adds that label again,
// without a comment, to an item that no longer waits only for blockers
// (blockedwait.go). It is tried by time as well.
const writeMark = "mark"

// eventRestartWaiting notes that a closed issue was accepted again while the
// item was still handed over, maybe with a session in flight.
const eventRestartWaiting = "item.restart_waiting"

// timed says whether a failed write of the kind is tried again by time.
func timed(kind string) bool {
	return kind == writeClose || kind == writeDeleteBranch || kind == writeFullGate || kind == writeUnmark || kind == writeMark || kind == flow.ActionCloseRelease || kind == flow.ActionPublishReport || kind == flow.ActionFileFaults || kind == writeMirror
}

// closeHistory is what the log of an item says about the closes of its issue.
type closeHistory struct {
	// accepted, previous and closed are the positions of the last acceptance,
	// the one before it and the last close up to the event in hand, 0 for none.
	accepted, previous, closed int64
	acceptance                 store.Event
	// waiting is the position of the note of a restart for the last acceptance,
	// restarted says that the step changed after it.
	waiting   int64
	restarted bool
	// taken is the position of the last take-over, up to the event in hand or
	// not, 0 for none.
	taken int64
	// outcome says that the end of a session or a merge is not decided yet.
	outcome bool
	// labeled says that the last write about the label of a handover set it.
	labeled bool
}

func (r *Reactor) closeHistory(ctx context.Context, tx store.Tx, ref store.ItemRef, upTo int64) (closeHistory, error) {
	var h closeHistory
	all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
	if err != nil {
		return h, err
	}
	for _, ev := range all {
		switch {
		case ev.Source == events.SourceGitHub && ev.Type == events.ItemAccepted && ev.Position <= upTo:
			h.previous, h.accepted, h.acceptance = h.accepted, ev.Position, ev
			h.waiting, h.restarted = 0, false
		case ev.Source == events.SourceGitHub && ev.Type == events.ItemClosed && ev.Position <= upTo:
			h.closed = ev.Position
		case ev.Source != store.SourceDispatcher:
		case ev.Type == flow.EventItemTakenOver:
			h.taken = ev.Position
		case ev.Type == eventRestartWaiting && strings.HasSuffix(ev.Key, "/"+strconv.FormatInt(h.accepted, 10)):
			h.waiting = ev.Position
		case ev.Type == flow.EventStepChanged:
			h.restarted = h.restarted || (h.waiting != 0 && ev.Position > h.waiting)
		case ev.Type == events.TrackerWrite:
			var w write
			if err := json.Unmarshal(ev.Payload, &w); err != nil {
				return h, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			switch w.Action.Kind {
			case flow.ActionHandover, writeMark:
				h.labeled = true
			case flow.ActionResume, writeUnmark:
				h.labeled = false
			}
		case ev.Position > upTo:
			h.outcome = h.outcome || slices.Contains([]string{
				store.EventJobResult, store.EventJobLeaseLost, store.EventJobDropped,
				flow.EventMergeDone, flow.EventMergeRefused, flow.EventMergeFailed,
			}, ev.Type)
		}
	}
	return h, nil
}

// noteRestart records, at an acceptance of a handed-over item, that its issue
// was closed since the acceptance before.
func (r *Reactor) noteRestart(ctx context.Context, tx store.Tx, ref store.ItemRef, position int64) error {
	h, err := r.closeHistory(ctx, tx, ref, position)
	if err != nil || h.closed <= h.previous {
		return err
	}
	return r.appendTx(ctx, tx, ref, eventRestartWaiting, fmt.Sprintf("restart/%s/%d", ref, position), json.RawMessage(`{}`))
}

// restart starts a closed item anew with an acceptance of its issue. A flow
// that does not go on from there starts it from the beginning.
func (r *Reactor) restart(ctx context.Context, tx store.Tx, f flow.Flow, policy flow.Policy, item *store.Item, ev *store.Event) error {
	if err := r.decide(ctx, tx, f, policy, item, ev); err != nil || item.Step != flow.StepClosed {
		return err
	}
	item.Step, item.State, item.SessionsUsed = flow.StepNew, nil, 0
	return r.decide(ctx, tx, f, policy, item, ev)
}

// settleClosed follows the decision of an event: a handed-over item whose issue
// is closed moves to closed once no session and no merge is in flight, one that
// was reopened and accepted meanwhile starts anew, and a merged item loses the
// label when its issue is closed. Nothing but the latter two changes is written
// for an item in another step.
func (r *Reactor) settleClosed(ctx context.Context, tx store.Tx, f flow.Flow, policy flow.Policy, item *store.Item, ev *store.Event) error {
	if item.Step != flow.StepHandover && item.Step != flow.StepMerged {
		return nil
	}
	h, err := r.closeHistory(ctx, tx, item.Ref, ev.Position)
	if err != nil || h.closed == 0 {
		return err
	}
	if item.Step == flow.StepMerged {
		if !h.labeled {
			return nil
		}
		return r.unmark(ctx, tx, item.Ref, ev.Position)
	}
	over := h.closed > h.accepted
	// A take-over ends a waiting restart: what was accepted before it is the
	// person's now.
	if !over && (h.waiting == 0 || h.restarted || h.taken > h.accepted) {
		return nil
	}
	if over {
		// A session no worker has taken is not in flight.
		if err := r.store.DropJobTx(ctx, tx, item.Ref); err != nil {
			return err
		}
	}
	open, err := r.store.HasOpenJobTx(ctx, tx, item.Ref)
	if err != nil || open || h.outcome {
		return err
	}
	_, merges, holds, _, _, _, _, err := r.pending(ctx, tx, item.Ref)
	if err != nil || len(merges) > 0 || len(holds) > 0 {
		return err
	}
	if err := r.moveToClosed(ctx, tx, item, ev); err != nil {
		return err
	}
	if over {
		return nil
	}
	accepted := h.acceptance
	accepted.Time = ev.Time
	return r.restart(ctx, tx, f, policy, item, &accepted)
}

// moveToClosed ends an item whose issue the event closed, and removes the label
// of its handover.
func (r *Reactor) moveToClosed(ctx context.Context, tx store.Tx, item *store.Item, ev *store.Event) error {
	payload, err := json.Marshal(map[string]any{"from": item.Step, "to": flow.StepClosed, "at": ev.Time})
	if err != nil {
		return err
	}
	if err := r.appendTx(ctx, tx, item.Ref, flow.EventStepChanged, fmt.Sprintf("closed/%s/%d", item.Ref, ev.Position), payload); err != nil {
		return err
	}
	if item.Step == flow.StepHandover {
		if err := r.unmark(ctx, tx, item.Ref, ev.Position); err != nil {
			return err
		}
	}
	r.log.Info("step changed", "item", item.Ref.String(), "from", item.Step, "to", flow.StepClosed)
	item.Step = flow.StepClosed
	return nil
}

// unmark asks for the removal of the label of a handover.
func (r *Reactor) unmark(ctx context.Context, tx store.Tx, ref store.ItemRef, position int64) error {
	w := write{ID: fmt.Sprintf("write/closed/%s/%d", ref, position), Action: flow.Action{Kind: writeUnmark}}
	body, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, events.TrackerWrite, w.ID, body)
}
