// The merges, the merge trains, the order of merges, the notes of a moved base
// and the issues of flaky checks declare what they need of the store and are
// given it here. So they know no database, and their tests run with a fake in
// memory. What has to be one transaction, or happens while an item is held, is a
// function that is passed in; every rule about a merge is in merge.go.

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

// merger is what merges for the reaction loop.
func (r *Reactor) merger() merger {
	return merger{store: r.store, host: r.host, flows: r.flows, gate: r.fullGate(),
		listed:       func(repo string) []string { return r.repositories().ProtectedPaths(repo) },
		requiredOnly: func(repo string) bool { return r.repositories().RequiredChecksOnly(repo) },
		trainRefused: r.trainDriver().refused, pause: r.pause, log: r.log}
}

// fullGate is the step of CI the merges of the reaction loop depend on.
func (r *Reactor) fullGate() fullGate {
	return fullGate{host: r.gate, now: r.now, log: r.log, mu: &r.mu, waits: r.gateWaits, missing: &r.statusMissing}
}

// itemReads reads through the hold of an item.
func (r *Reactor) itemReads(held store.Held) itemReads {
	return itemReads{
		since: func(ctx context.Context, ref store.ItemRef, position int64) (item store.Item, after []store.Event, err error) {
			err = held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
				if item, err = r.store.GetItemTx(ctx, tx, ref); err != nil {
					return err
				}
				after, err = r.store.EventsAfterTx(ctx, tx, ref, position)
				return err
			})
			return item, after, err
		},
		replay: func(ctx context.Context, ref store.ItemRef) (branch string, marked bool, err error) {
			err = held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
				replay, err := r.store.ReplayItemTx(ctx, tx, ref)
				if err != nil || replay == nil {
					return err
				}
				branch = replay.Branch()
				marked, err = r.store.SandboxTx(ctx, tx, ref.Repo)
				return err
			})
			return branch, marked, err
		},
	}
}

// holdItem holds an item while fn reads it through the hold.
type holdItem func(ctx context.Context, ref store.ItemRef, fn func(itemReads) error) error

func (r *Reactor) holdItem(ctx context.Context, ref store.ItemRef, fn func(itemReads) error) error {
	return r.store.HoldItem(ctx, ref, func(_ context.Context, held store.Held) error { return fn(r.itemReads(held)) })
}

// trainDriver drives the merge trains of the reaction loop.
func (r *Reactor) trainDriver() trainDriver {
	return trainDriver{store: r.store, trains: r.trains, host: r.host, now: r.now, log: r.log,
		mu: &r.trainMu, ciMu: &r.mu, ci: r.trainCI,
		record: func(ctx context.Context, ref store.ItemRef, typ, key string, payload json.RawMessage) error {
			return r.store.HoldItem(ctx, ref, func(ctx context.Context, held store.Held) error {
				return r.recordHeld(ctx, held, ref, typ, key, payload)
			})
		},
	}.mergingWith(r.merger, r.holdItem)
}

// mergingWith is the driver that asks and merges with the merger while the item
// is held. The reaction loop and the tests in memory both get it here, so the
// tests check the guards that merge. The merger is a function, as it needs the
// driver itself.
func (d trainDriver) mergingWith(merger func() merger, hold holdItem) trainDriver {
	d.withdrawn = func(ctx context.Context, ref store.ItemRef, position int64) (withdrawn bool, err error) {
		err = hold(ctx, ref, func(reads itemReads) error {
			withdrawn, err = merger().withdrawnSince(ctx, reads, ref, position)
			return err
		})
		return withdrawn, err
	}
	d.merge = func(ctx context.Context, ref store.ItemRef, m pendingMerge, moved func(context.Context) (bool, error)) (typ string, o flow.MergeOutcome, err error) {
		err = hold(ctx, ref, func(reads itemReads) error {
			merging := merger()
			m := merging.guarded(reads, ref, m)
			m.moved = moved
			typ, o = merging.merge(ctx, ref, m.mergeRequest)
			return nil
		})
		return typ, o, err
	}
	return d
}

// mergeOrder is the order of the merges of the reaction loop.
func (r *Reactor) mergeOrder() mergeOrder {
	return mergeOrder{store: r.store, host: r.host, flows: r.flows, gate: r.fullGate(), now: r.now, log: r.log, mu: &r.mu, waiting: r.mergeWaits}
}

// noteBaseMoves notes the moves of the bases for the items that wait.
func (r *Reactor) noteBaseMoves(ctx context.Context) error {
	return baseMoves{store: r.store, flows: r.flows}.run(ctx)
}

// reportFlaky writes the issues of flaky checks that are due.
func (r *Reactor) reportFlaky(ctx context.Context) error {
	if r.issues == nil {
		return nil
	}
	_, set := r.pin(ctx)
	return flakyReports{store: r.store, issues: r.issues, on: set.FlakyIssues, now: r.now, log: r.log,
		mu: &r.mu, retries: r.flakyRetries}.run(ctx)
}

// mergingTask reports whether the task is on a flow that merges.
func (r *Reactor) mergingTask(ctx context.Context, ref store.ItemRef) (bool, error) {
	item, err := r.store.GetItem(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return mergesItself(r.flows, item), nil
}

// closeMerged asks for the close of the issue of an item when its pull request
// is merged, whoever merged it. The transaction is that of the event, which
// before does not know yet.
func (r *Reactor) closeMerged(ctx context.Context, tx store.Tx, before store.Item, policy flow.Policy, ev *store.Event) error {
	pull, err := pullToClose(before, policy, ev)
	if err != nil || pull == 0 {
		return err
	}
	// The clean-up of a replay run closes its issues as not planned, so none
	// counts as delivered work.
	if replay, err := r.store.ReplayItemTx(ctx, tx, before.Ref); err != nil || replay != nil {
		return err
	}
	all, err := r.store.EventsAfterTx(ctx, tx, before.Ref, 0)
	if err != nil {
		return err
	}
	if closes, err := closesIssue(all, pull, ev.Position); err != nil || !closes {
		return err
	}
	return r.askWriteTx(ctx, tx, before.Ref, write{
		ID: fmt.Sprintf("write/%s/%d/%s", before.Ref, ev.Position, writeClose), Action: flow.Action{Kind: writeClose, Pull: pull},
	})
}

// requestBranchDeletion asks for the deletion of the branch of the pull
// request the event reports merged.
func (r *Reactor) requestBranchDeletion(ctx context.Context, tx store.Tx, ref store.ItemRef, ev *store.Event) error {
	w, ok, err := branchDeletion(ref, ev)
	if err != nil || !ok {
		return err
	}
	return r.askWriteTx(ctx, tx, ref, w)
}

func (r *Reactor) askWriteTx(ctx context.Context, tx store.Tx, ref store.ItemRef, w write) error {
	body, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, events.TrackerWrite, w.ID, body)
}
