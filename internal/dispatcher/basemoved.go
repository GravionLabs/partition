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

// baseMoveStore is what the notes of a moved base need of the store.
type baseMoveStore interface {
	appendStore
	// MergeAskers returns the issues in the step that asked for a merge, with
	// the position of the last event of the two types.
	MergeAskers(ctx context.Context, step, asked, noted string) ([]store.MergeAsker, error)
	// MergesSince returns the pull requests of the repository that were merged
	// after the position, the latest first.
	MergesSince(ctx context.Context, repo string, position int64, hostSource, hostType, ownType string) ([]store.MergedPull, error)
	GetItem(ctx context.Context, ref store.ItemRef) (store.Item, error)
	Pauses(ctx context.Context) (store.Pauses, error)
}

// baseMoves notes the moves of a base for the items that wait on it.
type baseMoves struct {
	store baseMoveStore
	flows *flow.Registry
}

// baseMovesRoutine notes the moves of the bases for the items that wait.
func (r *Reactor) baseMovesRoutine() routine {
	return routine{name: "base-moves", every: r.sweep, onEvent: true, run: baseMoves{store: r.store, flows: r.flows}.run}
}

// run appends item.base_moved for each issue in the merge step whose
// base got a merge since the item last asked for its merge or was last noted.
// All merges found at a time give one note. A merge is known from the code host
// or from the outcome of the dispatcher, whichever is first in the log. Items
// of a paused repository are noted once the pause has ended, and those of a
// flow that does not follow the base never. It asks GitHub nothing.
func (b baseMoves) run(ctx context.Context) error {
	waiting, err := b.store.MergeAskers(ctx, flow.StepMerge, EventMergeRequested, flow.EventBaseMoved)
	if err != nil || len(waiting) == 0 {
		return err
	}
	pauses, err := b.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, w := range waiting {
		if _, paused := pauses.Covering(w.Item.Repo); paused {
			continue
		}
		if err := b.note(ctx, w); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", w.Item, err))
		}
	}
	return failed
}

// note is run for one item.
func (b baseMoves) note(ctx context.Context, w store.MergeAsker) error {
	item, err := b.store.GetItem(ctx, w.Item)
	if err != nil {
		return err
	}
	if !followsBase(b.flows, item) {
		return nil
	}
	var policy flow.Policy
	if err := json.Unmarshal(item.Policy, &policy); err != nil {
		return fmt.Errorf("the stored policy: %w", err)
	}
	merges, err := b.store.MergesSince(ctx, w.Item.Repo, w.Since, events.SourceGitHub, events.PullMerged, flow.EventMergeDone)
	if err != nil {
		return err
	}
	moved, ok := moveOfBase(merges, policy.Base)
	if !ok {
		return nil
	}
	body, err := json.Marshal(moved)
	if err != nil {
		return err
	}
	_, _, err = b.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: fmt.Sprintf("base_moved/%s/%d", w.Item, moved.Merged),
		Type: flow.EventBaseMoved, Item: &w.Item, Payload: body,
	})
	return err
}

// followsBase reports whether an item is told that its base moved: its flow
// asks for it, and its version is not one that is gone.
func followsBase(flows *flow.Registry, item store.Item) bool {
	if heldBack(flows, item.Ref.Kind, item.FlowName, item.FlowVersion, item.Step) {
		return false
	}
	f, ok := flows.Get(item.FlowName, item.FlowVersion)
	return ok && flow.Subscribed(f, flow.EventBaseMoved)
}

// moveOfBase is the move that the merges, the latest first, are for an item on
// the base: the latest one into it, or into a branch no event names. It reports
// false when all went elsewhere.
func moveOfBase(merges []store.MergedPull, base string) (flow.BaseMoved, bool) {
	for _, m := range merges {
		if m.BaseRef == "" || m.BaseRef == base {
			return flow.BaseMoved{Merged: m.Pull, BaseRef: m.BaseRef}, true
		}
	}
	return flow.BaseMoved{}, false
}
