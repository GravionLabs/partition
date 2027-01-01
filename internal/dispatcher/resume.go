package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Resume gives a handed-over item back for a user, or ends the wait of one
// that waits: it appends item.resumed,
// and the flow of the item goes on when the reaction loop gets to it. It is
// refused, with the reason, when the item is not handed over or is withdrawn,
// when its flow cannot go on after a handover or its version is gone, when the repository is not
// granted to the user or the user is switched off, and while a session of the item still runs: its result
// would be taken for that of the next session.
func Resume(ctx context.Context, s *store.Store, flows *flow.Registry, ref store.ItemRef, user string) error {
	return resume(ctx, s, flows, ref, taker{by: user})
}

// resume is Resume, for who. The command line asks for the grant of the user
// only; the web app also for the item to be theirs, unless who has every item.
func resume(ctx context.Context, s *store.Store, flows *flow.Registry, ref store.ItemRef, who taker) error {
	return moveOn(ctx, s, flows, ref, who, nil)
}

// moveOn appends what a person does with a handed-over item: item.resumed, or
// with solve item.solve_requested. Both have the same conditions, except that
// only item.resumed is taken for an item that waits, and at most one of them is
// taken per handover.
func moveOn(ctx context.Context, s *store.Store, flows *flow.Registry, ref store.ItemRef, who taker, solve *flow.SolveRequested) error {
	event := flow.EventItemResumed
	if solve != nil {
		event = flow.EventSolveRequested
	}
	if ref.Kind != store.KindIssue {
		return fmt.Errorf("%s is a %s; only the item of an issue is handed over and given back", ref, ref.Kind)
	}
	return s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := s.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		if err := userOn(ctx, s, tx, who.by); err != nil {
			return err
		}
		if !who.every {
			granted, err := s.GrantedTx(ctx, tx, who.by, ref.Repo)
			if err != nil {
				return err
			}
			if !granted {
				return refused(protocol.RefusedNoRight, "%s is not granted to user %q", ref.Repo, who.by)
			}
		}
		item, err := s.GetItemTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if who.web && !who.every && item.Owner != "" && item.Owner != who.by {
			return refused(protocol.RefusedNoRight, "%s is an item of user %q, not of %q", ref, item.Owner, who.by)
		}
		if heldBack(flows, ref.Kind, item.FlowName, item.FlowVersion, item.Step) {
			return refused(protocol.RefusedFinal, "%s", heldBackText(flows, ref, item.FlowName, item.FlowVersion))
		}
		if item.Step != flow.StepHandover && (solve != nil || item.Step != flow.StepWait) {
			return refused(protocol.RefusedNotHandedOver, "%s is not handed over; its step is %s", ref, item.Step)
		}
		if f, ok := flows.Get(item.FlowName, item.FlowVersion); !ok || !flow.Subscribed(f, event) {
			return refused(protocol.RefusedFinal, "a handover is final on flow %s v%d, which %s is on", item.FlowName, item.FlowVersion, ref)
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
				return refused(protocol.RefusedWithdrawn, "%s is withdrawn: its issue is closed or no longer ready", ref)
			}
			break
		}
		open, err := s.HasOpenJobTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if open {
			return refused(protocol.RefusedSessionRuns, "a session of %s still runs; wait for its end", ref)
		}
		resumed := flow.Resumed{By: who.by}
		if who.web {
			resumed.Via = flow.ViaWeb
			owner := item.Owner
			if owner == "" {
				owner = who.repoUser
			}
			if owner != who.by {
				resumed.Owner = owner
			}
		}
		var body any = resumed
		if solve != nil {
			request := *solve
			request.By, request.Owner, request.Via = resumed.By, resumed.Owner, resumed.Via
			request.Reason, request.Code = handoverOf(all)
			body = request
		}
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		// One resume per handover: the position moves once the loop took it.
		_, duplicate, err := s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: fmt.Sprintf("resume/%s/%d", ref, item.ProcessedPosition),
			Type: event, Item: &ref, Payload: payload,
		})
		if err != nil {
			return err
		}
		if duplicate {
			return refused(protocol.RefusedGivenBack, "it was given back already; the dispatcher has not taken it yet")
		}
		return nil
	})
}

// handoverOf returns the reason and the code of the last handover of an item.
func handoverOf(all []store.Event) (reason, code string) {
	for _, ev := range slices.Backward(all) {
		if ev.Source != store.SourceDispatcher || ev.Type != events.TrackerWrite {
			continue
		}
		var p struct {
			Action flow.Action `json:"action"`
		}
		if json.Unmarshal(ev.Payload, &p) == nil && p.Action.Kind == flow.ActionHandover {
			return p.Action.Reason, p.Action.Code
		}
	}
	return "", ""
}
