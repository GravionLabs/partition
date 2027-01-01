package worker

// The removals the dispatcher names (docs/worker.md#kept-branches): those a
// person asked for, and the kept worktrees that are safe to remove once they
// are old enough. They run beside the count, by the rules of partition worker
// kept remove.

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Why a removal is refused, or what stayed of one. No sentence names a path.
const (
	keptRunning  = "Its session or the cleanup after it has not ended."
	keptFailed   = "The removal failed; the log of the worker holds the cause."
	keptUnread   = "The clones of the worker could not be read."
	keptGone     = "It was no longer there."
	keptBranches = "A kept branch stays: it moved or is checked out."
)

// orderKept takes the orders of an answer of the dispatcher and has them
// carried out when they changed.
func (w *Worker) orderKept(orders protocol.KeptOrders) {
	k := w.kept
	k.mu.Lock()
	defer k.mu.Unlock()
	if slices.Equal(k.orders.RemoveKept, orders.RemoveKept) && slices.Equal(k.orders.SafeKept, orders.SafeKept) {
		return
	}
	k.orders = orders
	if len(orders.RemoveKept)+len(orders.SafeKept) > 0 {
		signalOn(k.again)
	}
}

// removeOrdered carries the orders out and tells the dispatcher. One it could
// not tell is taken again with the next answer.
func (w *Worker) removeOrdered(ctx context.Context) {
	w.kept.mu.Lock()
	orders := w.kept.orders
	w.kept.mu.Unlock()
	age := w.inForce().removeKept
	if len(orders.RemoveKept) == 0 && (age <= 0 || len(orders.SafeKept) == 0) {
		return
	}
	r := &repositories{git: w.repos.git, timeout: w.repos.timeout, log: w.log}
	all, listErr := r.listKept(ctx, w.config, false)
	if listErr != nil {
		w.log.Warn("kept worktrees not all read for their removal", "error", listErr)
	}
	named := map[string][]Kept{}
	for _, k := range all {
		if k.Listed() {
			named[k.Name] = append(named[k.Name], k)
		}
	}
	var results []protocol.KeptResult
	tell := func(lease protocol.KeptLease, outcome, reason string) {
		results = append(results, protocol.KeptResult{KeptLease: lease, Outcome: outcome, Reason: reason})
	}
	for _, lease := range orders.RemoveKept {
		found := named[lease.Job+"-"+lease.Lease]
		switch {
		case len(found) > 0:
			tell(w.removeOne(ctx, lease, found))
		case listErr != nil:
			tell(lease, protocol.KeptOutcomeRefused, keptUnread)
		default:
			tell(lease, protocol.KeptOutcomeRemoved, keptGone)
		}
	}
	for _, lease := range orders.SafeKept {
		if age <= 0 || slices.Contains(orders.RemoveKept, lease) {
			continue
		}
		found := named[lease.Job+"-"+lease.Lease]
		// Without a commit there is no age to go by, and one whose session
		// runs is left for later without a word.
		old := !slices.ContainsFunc(found, func(k Kept) bool {
			last := k.LastCommit()
			return last.IsZero() || time.Since(last) < age || w.keptBusy(k)
		})
		if len(found) > 0 && old {
			tell(w.removeOne(ctx, lease, found))
		}
	}
	if len(results) == 0 || ctx.Err() != nil {
		return
	}
	var resp protocol.KeptRemovedResponse
	req := &protocol.KeptRemovedRequest{Header: header, Results: results[:min(len(results), protocol.MaxKeptReported)]}
	if err := w.client.call(ctx, protocol.PathKeptRemoved, req, &resp); err != nil {
		w.log.Warn("removals of kept worktrees not reported, tried again", "error", err)
		w.kept.mu.Lock()
		w.kept.orders = protocol.KeptOrders{}
		w.kept.mu.Unlock()
	}
}

// keptBusy reports whether a session may still use k, one of this process too.
func (w *Worker) keptBusy(k Kept) bool {
	return k.InUse || k.pending || k.entry != nil && w.repos.running(k.entry.path)
}

// removeOne removes what is kept under the name of lease.
func (w *Worker) removeOne(ctx context.Context, lease protocol.KeptLease, found []Kept) (protocol.KeptLease, string, string) {
	left := ""
	for _, k := range found {
		if w.keptBusy(k) {
			return lease, protocol.KeptOutcomeRefused, keptRunning
		}
		// Loss refuses a directory that is no worktree any more.
		_, err := k.Loss(ctx)
		var done KeptRemoved
		if err == nil {
			done, err = k.Remove(ctx)
		}
		switch {
		case errors.Is(err, ErrKeptInUse):
			return lease, protocol.KeptOutcomeRefused, keptRunning
		case err != nil:
			w.log.Warn("kept worktree not removed", "name", k.Name, "repo", k.Repo, "error", err)
			return lease, protocol.KeptOutcomeRefused, keptFailed
		}
		w.log.Info("kept worktree removed", "name", k.Name, "repo", k.Repo, "branches", done.Branches)
		if len(done.Left) > 0 {
			left = keptBranches
		}
	}
	return lease, protocol.KeptOutcomeRemoved, left
}
