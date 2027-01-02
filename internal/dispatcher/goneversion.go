package dispatcher

// An item stays on the version of its flow it was accepted with, also when a
// later release of partition has that version no longer
// (docs/flow.md#registry-and-versions). One that has ended is done with; one that is open is
// left alone, so that the release before can still finish it.

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// heldBack reports whether an item in the step is open on a version of its flow
// that is gone. Nobody works on it. An item in the step new was never accepted
// and is no open work.
func heldBack(flows *flow.Registry, kind store.Kind, name string, version int, step string) bool {
	return flows.Gone(name, version) && step != flow.StepNew && !slices.Contains(openSteps()[kind], step)
}

// heldBackText says why nobody works on such an item and what to do: the log
// at the start and each refusal use it.
func heldBackText(flows *flow.Registry, ref store.ItemRef, name string, version int) string {
	latest := 0
	if f, ok := flows.Latest(name); ok {
		latest = f.Version()
	}
	return fmt.Sprintf("%s is on flow %s v%d, which this release of partition no longer has, so it is not worked on; "+
		"close its issue, then open and release it again to start it anew on v%d, or finish it with the release before", ref, name, version, latest)
}

// stepGone handles the next event of an item on a version that is gone. It
// returns the event up to which the item is handled, nil for none, or the
// acceptance that made it a new item, which is still to be decided.
func (r *Reactor) stepGone(ctx context.Context, tx store.Tx, item *store.Item, ev *store.Event) (handled, accepted *store.Event, err error) {
	switch {
	case heldBack(r.flows, item.Ref.Kind, item.FlowName, item.FlowVersion, item.Step):
		handled, accepted, err = r.closeHeldBack(ctx, tx, item)
		if err != nil || accepted == nil {
			return handled, nil, err
		}
	case ev.Source == events.SourceGitHub && ev.Type == events.ItemAccepted && item.Ref.Kind == store.KindIssue:
		accepted = ev
	default:
		return ev, nil, r.store.MarkProcessed(ctx, tx, item.Ref, ev.Position)
	}
	return nil, accepted, r.renew(ctx, tx, item)
}

// renew makes an ended item one that was never accepted, on the latest version
// of its flow. Nothing of its state is taken over.
func (r *Reactor) renew(ctx context.Context, tx store.Tx, item *store.Item) error {
	latest, ok := r.flows.Latest(item.FlowName)
	if !ok {
		return fmt.Errorf("item %s: no flow %q is registered", item.Ref, item.FlowName)
	}
	r.log.Info("the item starts anew", "item", item.Ref.String(), "from", item.Step,
		"flow", item.FlowName, "gone_version", item.FlowVersion)
	*item = store.Item{
		Ref: item.Ref, FlowName: item.FlowName, FlowVersion: latest.Version(), Step: flow.StepNew,
		ProcessedPosition: item.ProcessedPosition,
	}
	return r.store.ForgetPolicyTx(ctx, tx, item.Ref)
}

// closeHeldBack moves an open item on a version that is gone to closed when its
// issue was closed, and returns the acceptance since then, if one stands.
// Without a close its events stay for the release before. All events it has are
// handled at once, so that the end of an old session is none of the new item.
func (r *Reactor) closeHeldBack(ctx context.Context, tx store.Tx, item *store.Item) (handled, accepted *store.Event, err error) {
	after, err := r.store.EventsAfterTx(ctx, tx, item.Ref, item.ProcessedPosition)
	if err != nil {
		return nil, nil, err
	}
	var closed *store.Event
	for i, ev := range after {
		switch {
		case ev.Source != events.SourceGitHub:
		case ev.Type == events.ItemClosed:
			closed, accepted = &after[i], nil
		case ev.Type == events.ItemWithdrawn:
			accepted = nil
		case ev.Type == events.ItemAccepted && closed != nil:
			accepted = &after[i]
		}
	}
	if closed == nil {
		return nil, nil, nil
	}
	if err := r.store.DropJobTx(ctx, tx, item.Ref); err != nil {
		return nil, nil, err
	}
	// The end of a session that still runs is the next event to look again.
	if open, err := r.store.HasOpenJobTx(ctx, tx, item.Ref); err != nil || open {
		return nil, nil, err
	}
	if err := r.moveToClosed(ctx, tx, item, closed); err != nil {
		return nil, nil, err
	}
	if err := r.store.PutItem(ctx, tx, *item); err != nil {
		return nil, nil, err
	}
	last := after[len(after)-1]
	if accepted != nil {
		accepted.Position, accepted.Time = last.Position, last.Time
		return nil, accepted, nil
	}
	return &last, nil, r.store.MarkProcessed(ctx, tx, item.Ref, last.Position)
}

// isHeldBack is heldBack of a stored item.
func (r *Reactor) isHeldBack(ctx context.Context, ref store.ItemRef) (bool, error) {
	item, err := r.store.GetItem(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return heldBack(r.flows, ref.Kind, item.FlowName, item.FlowVersion, item.Step), nil
}

// logHeldBack logs each item that is not worked on because its version is
// gone, of the repositories in the settings.
func (r *Reactor) logHeldBack(ctx context.Context) error {
	items, err := r.store.ItemsBelow(ctx, r.repositories.current().Repositories(), r.flows.Oldest())
	if err != nil {
		return err
	}
	for _, i := range items {
		if heldBack(r.flows, i.Ref.Kind, i.FlowName, i.FlowVersion, i.Step) {
			r.log.Warn(heldBackText(r.flows, i.Ref, i.FlowName, i.FlowVersion),
				"item", i.Ref.String(), "flow", i.FlowName, "version", i.FlowVersion, "step", i.Step)
		}
	}
	return nil
}
