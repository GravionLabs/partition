// The base of a repository moves while items wait for the checks of their
// approved heads. Each of them is noted, so its flow has the pull request read
// again and a conflict is solved without waiting for the checks.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// noteBaseMoves appends item.base_moved for each issue in the merge step whose
// base got a merge since the item last asked for its merge or was last noted.
// All merges found at a time give one note. A merge is known from the code host
// or from the outcome of the dispatcher, whichever is first in the log. Items
// of a paused repository are noted once the pause has ended, and those of a
// flow that does not follow the base never. It asks GitHub nothing.
func (r *Reactor) noteBaseMoves(ctx context.Context) error {
	waiting, err := r.store.MergeAskers(ctx, flow.StepMerge, EventMergeRequested, flow.EventBaseMoved)
	if err != nil || len(waiting) == 0 {
		return err
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, w := range waiting {
		if _, paused := pauses.Covering(w.Item.Repo); paused {
			continue
		}
		if err := r.noteBaseMove(ctx, w); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", w.Item, err))
		}
	}
	return failed
}

// noteBaseMove is noteBaseMoves for one item.
func (r *Reactor) noteBaseMove(ctx context.Context, w store.MergeAsker) error {
	item, err := r.store.GetItem(ctx, w.Item)
	if err != nil {
		return err
	}
	if heldBack(r.flows, item.Ref.Kind, item.FlowName, item.FlowVersion, item.Step) {
		return nil
	}
	if f, ok := r.flows.Get(item.FlowName, item.FlowVersion); !ok || !flow.Subscribed(f, flow.EventBaseMoved) {
		return nil
	}
	var policy flow.Policy
	if err := json.Unmarshal(item.Policy, &policy); err != nil {
		return fmt.Errorf("the stored policy: %w", err)
	}
	merges, err := r.store.MergesSince(ctx, w.Item.Repo, w.Since, events.SourceGitHub, events.PullMerged, flow.EventMergeDone)
	if err != nil {
		return err
	}
	for _, m := range merges {
		if m.BaseRef != "" && m.BaseRef != policy.Base {
			continue
		}
		body, err := json.Marshal(flow.BaseMoved{Merged: m.Pull, BaseRef: m.BaseRef})
		if err != nil {
			return err
		}
		return r.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			return r.appendTx(ctx, tx, w.Item, flow.EventBaseMoved,
				fmt.Sprintf("base_moved/%s/%d", w.Item, m.Pull), body)
		})
	}
	return nil
}
