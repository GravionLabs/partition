package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// Take hands an item in work over to a user, so nobody works on it twice: in
// one transaction it ends the leases of the item, cancels its jobs and appends
// item.taken_over, which the flow of the item follows when the reaction loop
// gets to it. It is refused, with the reason, when the repository is not
// granted to the user, the item is another user's, is not in work, is taken
// over already, is on a flow that does not know the take-over, or a merge of it
// was asked for: that one is not stopped.
func Take(ctx context.Context, s *store.Store, flows *flow.Registry, ref store.ItemRef, user string) error {
	return take(ctx, s, flows, ref, user, nil)
}

// take is Take; fault, when set, runs before the commit. Tests use it to fail a
// take-over after its writes.
func take(ctx context.Context, s *store.Store, flows *flow.Registry, ref store.ItemRef, user string,
	fault func(ctx context.Context, tx store.Tx) error) error {
	if ref.Kind != store.KindIssue {
		return fmt.Errorf("%s is a %s; only the item of an issue is taken over", ref, ref.Kind)
	}
	return s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		// The lock is also that of a merge call: none is under way now.
		if err := s.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		granted, err := s.GrantedTx(ctx, tx, user, ref.Repo)
		if err != nil {
			return err
		}
		if !granted {
			return fmt.Errorf("%s is not granted to user %q", ref.Repo, user)
		}
		item, err := s.GetItemTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if item.Owner != "" && item.Owner != user {
			return fmt.Errorf("%s is an item of user %q, not of %q", ref, item.Owner, user)
		}
		all, err := s.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		if err := mayTake(ref, item, all); err != nil {
			return err
		}
		if f, ok := flows.Get(item.FlowName, item.FlowVersion); !ok || !flow.Subscribed(f, flow.EventItemTakenOver) {
			return fmt.Errorf("flow %s v%d, which %s is on, does not know the take-over", item.FlowName, item.FlowVersion, ref)
		}
		payload, err := json.Marshal(flow.TakenOver{By: user})
		if err != nil {
			return err
		}
		if _, _, err := s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: fmt.Sprintf("take/%s/%d", ref, item.ProcessedPosition),
			Type: flow.EventItemTakenOver, Item: &ref, Payload: payload,
		}); err != nil {
			return err
		}
		if err := s.CancelJobsTx(ctx, tx, ref); err != nil {
			return err
		}
		if fault != nil {
			return fault(ctx, tx)
		}
		return nil
	})
}

// mayTake says why the item with these events cannot be taken over, nil when
// it can.
func mayTake(ref store.ItemRef, item store.Item, all []store.Event) error {
	switch item.Step {
	case flow.StepMerged, flow.StepClosed:
		return fmt.Errorf("%s is not in work; its step is %s", ref, item.Step)
	case flow.StepNew:
		return fmt.Errorf("%s is not in work yet; its step is %s", ref, item.Step)
	}
	// What was appended and not decided yet.
	for _, ev := range all {
		if ev.Position <= item.ProcessedPosition {
			continue
		}
		switch {
		case ev.Source == store.SourceDispatcher && ev.Type == flow.EventItemTakenOver:
			return errTakenOver(ref)
		case (ev.Source == store.SourceDispatcher && ev.Type == flow.EventMergeDone) ||
			(ev.Source != store.SourceDispatcher && ev.Type == events.PullMerged):
			return fmt.Errorf("the pull request of %s is merged already", ref)
		}
	}
	if item.Step == flow.StepHandover {
		if err := goesOn(ref, item, all); err != nil {
			return err
		}
		reason, err := lastHandover(all)
		if err != nil {
			return err
		}
		if strings.HasPrefix(reason, flow.TakenOverReason) {
			return errTakenOver(ref)
		}
		return fmt.Errorf("%s is handed over already; its step is %s", ref, item.Step)
	}
	if mergeAsked(all) {
		return fmt.Errorf("a merge of %s was asked for, and it is not stopped; wait for its end", ref)
	}
	return nil
}

// goesOn says, for a handed-over item, that an event that was not decided yet
// starts it again: it was given back, or its issue was accepted again after it
// was taken back. It is not with a person then.
func goesOn(ref store.ItemRef, item store.Item, all []store.Event) error {
	why, back := "", false
	for _, ev := range all {
		undecided := ev.Position > item.ProcessedPosition
		switch {
		case undecided && ev.Source == store.SourceDispatcher && ev.Type == flow.EventItemResumed:
			why = "was given back"
		case ev.Source != events.SourceGitHub:
		case ev.Type == events.ItemWithdrawn || ev.Type == events.ItemClosed:
			back = true
		case ev.Type == events.ItemAccepted:
			if undecided && back {
				why = "was accepted again"
			}
			back = false
		}
	}
	if why == "" {
		return nil
	}
	return fmt.Errorf("%s %s, and the dispatcher has not taken that yet; ask for the take-over again once it is in work", ref, why)
}

func errTakenOver(ref store.ItemRef) error { return fmt.Errorf("%s is taken over already", ref) }

// lastHandover is the reason of the last handover that was asked for.
func lastHandover(all []store.Event) (string, error) {
	for _, ev := range slices.Backward(all) {
		if ev.Source != store.SourceDispatcher || ev.Type != EventTrackerWrite {
			continue
		}
		var w write
		if err := json.Unmarshal(ev.Payload, &w); err != nil {
			return "", fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if w.Action.Kind == flow.ActionHandover {
			return w.Action.Reason, nil
		}
	}
	return "", nil
}

// mergeAsked reports whether a merge was asked for, or held back by a pause,
// that has no outcome.
func mergeAsked(all []store.Event) bool {
	open := map[string]bool{}
	for _, ev := range all {
		if ev.Source != store.SourceDispatcher {
			continue
		}
		switch ev.Type {
		case EventMergeHeld:
			open[ev.Key] = true
		case EventMergeRequested:
			delete(open, strings.TrimPrefix(ev.Key, keyReleased))
			open[ev.Key] = true
		case flow.EventMergeDone, flow.EventMergeRefused, flow.EventMergeFailed:
			for _, prefix := range []string{keyMergeDone, keyMergeRefused, keyMergeFailed} {
				if key, ok := strings.CutPrefix(ev.Key, prefix); ok {
					delete(open, key)
				}
			}
		}
	}
	return len(open) > 0
}

// startsNothing takes out of a decision what would start a session, merge or
// claim: the item was taken over after the event it was made for.
func startsNothing(d *flow.Decision) {
	d.Jobs = nil
	d.Actions = slices.DeleteFunc(d.Actions, func(a flow.Action) bool {
		return a.Kind == flow.ActionMerge || a.Kind == flow.ActionClaim
	})
	d.Events = slices.DeleteFunc(d.Events, func(e flow.NewEvent) bool {
		return e.Type == flow.EventConflictSession || e.Type == flow.EventRepairSession
	})
}

// takenOverAfter reports whether the item was taken over after the position,
// whether the loop has decided that take-over or not.
func (r *Reactor) takenOverAfter(ctx context.Context, tx store.Tx, ref store.ItemRef, position int64) (bool, error) {
	after, err := r.store.EventsAfterTx(ctx, tx, ref, position)
	return slices.ContainsFunc(after, func(ev store.Event) bool {
		return ev.Source == store.SourceDispatcher && ev.Type == flow.EventItemTakenOver
	}), err
}
