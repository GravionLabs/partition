package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// Resume gives a handed-over item back for a user: it appends item.resumed,
// and the flow of the item goes on when the reaction loop gets to it. It is
// refused, with the reason, when the item is not handed over or is withdrawn,
// when its flow cannot go on after a handover, when the repository is not
// granted to the user, and while a session of the item still runs: its result
// would be taken for that of the next session.
func Resume(ctx context.Context, s *store.Store, flows *flow.Registry, ref store.ItemRef, user string) error {
	if ref.Kind != store.KindIssue {
		return fmt.Errorf("%s is a %s; only the item of an issue is handed over and given back", ref, ref.Kind)
	}
	return s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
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
		if item.Step != flow.StepHandover {
			return fmt.Errorf("%s is not handed over; its step is %s", ref, item.Step)
		}
		if f, ok := flows.Get(item.FlowName, item.FlowVersion); !ok || !flow.Subscribed(f, flow.EventItemResumed) {
			return fmt.Errorf("a handover is final on flow %s v%d, which %s is on", item.FlowName, item.FlowVersion, ref)
		}
		all, err := s.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		for _, ev := range slices.Backward(all) {
			if ev.Source != events.SourceGitHub || (ev.Type != events.ItemAccepted && ev.Type != events.ItemWithdrawn) {
				continue
			}
			if ev.Type == events.ItemWithdrawn {
				return fmt.Errorf("%s is withdrawn: its issue is closed or no longer ready", ref)
			}
			break
		}
		open, err := s.HasOpenJobTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if open {
			return fmt.Errorf("a session of %s still runs; wait for its end", ref)
		}
		payload, err := json.Marshal(flow.Resumed{By: user})
		if err != nil {
			return err
		}
		// One resume per handover: the position moves once the loop took it.
		_, duplicate, err := s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: fmt.Sprintf("resume/%s/%d", ref, item.ProcessedPosition),
			Type: flow.EventItemResumed, Item: &ref, Payload: payload,
		})
		if err != nil {
			return err
		}
		if duplicate {
			return errors.New("it was given back already; the dispatcher has not taken it yet")
		}
		return nil
	})
}
