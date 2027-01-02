// What the loop asks about an item of a replay run (docs/replay.md): its policy,
// whether it is one and the branch its merge may go into. The routine that
// writes the runs is in replay.go.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// RefusedReplayBase is the reason of a merge refused for a replay run: another
// base than the branch of the item, or a repository that is no sandbox any more.
const RefusedReplayBase = "replay_base"

// replayAsks is what the loop asks about the item of a replay run, in the
// transaction in which it decides.
type replayAsks struct {
	// has says whether the item is of a replay run.
	has func(ctx context.Context, tx store.Tx, ref store.ItemRef) (bool, error)
	// policy gives an item of a run that has none its flow and policy.
	policy func(ctx context.Context, tx store.Tx, item *store.Item) error
	// branch returns the only branch the merge of the item may go into, empty
	// for an item of no run; marked says that the repository is a sandbox.
	branch func(ctx context.Context, tx store.Tx, ref store.ItemRef) (branch string, marked bool, err error)
}

// replayItemStore is what the answers need of the store.
type replayItemStore interface {
	// ReplayItemTx returns the item of a run whose issue is ref, nil for none.
	ReplayItemTx(ctx context.Context, tx store.Tx, ref store.ItemRef) (*store.ReplayItem, error)
	// SandboxTx says whether the repository has the mark of a sandbox.
	SandboxTx(ctx context.Context, tx store.Tx, repo string) (bool, error)
}

// replayItems answers what the loop asks.
type replayItems struct {
	store replayItemStore
	flows *flow.Registry
}

func (r replayItems) asks() replayAsks {
	return replayAsks{has: r.has, policy: r.policy, branch: r.branch}
}

func (r replayItems) has(ctx context.Context, tx store.Tx, ref store.ItemRef) (bool, error) {
	replay, err := r.store.ReplayItemTx(ctx, tx, ref)
	return replay != nil, err
}

func (r replayItems) branch(ctx context.Context, tx store.Tx, ref store.ItemRef) (branch string, marked bool, err error) {
	replay, err := r.store.ReplayItemTx(ctx, tx, ref)
	if err != nil || replay == nil {
		return "", false, err
	}
	marked, err = r.store.SandboxTx(ctx, tx, ref.Repo)
	return replay.Branch(), marked, err
}

// policy gives an item of a replay run that has none its flow and policy.
func (r replayItems) policy(ctx context.Context, tx store.Tx, item *store.Item) error {
	if len(item.Policy) > 0 {
		return nil
	}
	replay, err := r.store.ReplayItemTx(ctx, tx, item.Ref)
	if err != nil || replay == nil {
		return err
	}
	var policy flow.Policy
	if err := json.Unmarshal(replay.Policy, &policy); err != nil {
		return fmt.Errorf("the policy of the replay run %s: %w", replay.Run, err)
	}
	item.Policy = replay.Policy
	if item.Owner == "" {
		item.Owner = policy.User
	}
	if item.Step == flow.StepNew {
		item.FlowName, item.FlowVersion = replay.FlowName, replay.FlowVersion
		// A run of an earlier release may name a version that is gone.
		if f, ok := r.flows.Get(item.FlowName, item.FlowVersion); ok {
			item.FlowVersion = f.Version()
		}
	}
	return nil
}
