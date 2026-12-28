package dispatcher

import (
	"context"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func (r *Reactor) merge(ctx context.Context, ref store.ItemRef, m mergeRequest) (string, flow.MergeOutcome) {
	return r.merger().merge(ctx, ref, m)
}
func (r *Reactor) readPull(ctx context.Context, ref store.ItemRef, q readRequest) flow.PullRead {
	return r.merger().readPull(ctx, ref, q)
}
func (r *Reactor) waitsFor(ctx context.Context, key, repo string, pull int, facts events.PullState, first []store.ConflictedItem) *store.ConflictedItem {
	return r.mergeOrder().waitsFor(ctx, key, repo, pull, facts, first)
}
func (r *Reactor) loadTrains(ctx context.Context) ([]*trainData, error) {
	return r.trainDriver().load(ctx)
}
