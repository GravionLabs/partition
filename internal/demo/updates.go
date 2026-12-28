package demo

import (
	"context"
	"time"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
)

// updates leaves two updates of the workers: one that stopped at a worker, and
// the one started after it, which goes on and asks that worker. The worker has
// a session from before its turn, so the update waits for it as long as the
// demo runs.
func (d *loader) updates(ctx context.Context, w worker) error {
	for _, u := range []struct {
		before time.Duration
		step   store.UpdateStep
	}{
		{50 * time.Minute, store.UpdateStep{Turn: w.id, Stopped: "it did not report partition " + Version + " within 15 minutes"}},
		{3 * time.Minute, store.UpdateStep{Turn: w.id}},
	} {
		d.ago(u.before)
		if _, err := d.store.RequestUpdate(ctx, Version, User, store.ViaWeb); err != nil {
			return err
		}
		if u.step.Stopped != "" {
			d.pass(15 * time.Minute)
		}
		if _, _, err := d.store.AdvanceUpdate(ctx, func(store.InstanceUpdate) store.UpdateStep { return u.step }); err != nil {
			return err
		}
	}
	return nil
}

// FindRelease stands in for the releases of partition on GitHub: without a
// version it returns the newest one.
func FindRelease(_ context.Context, version string) (update.Release, error) {
	if version == "" {
		version = newestVersion
	}
	return update.Release{Version: version}, nil
}
