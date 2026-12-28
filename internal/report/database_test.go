package report

import (
	"context"
	"encoding/json"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// database is the ledger of a world in a database. The store reads the same
// clock the world sets, so most methods take no time from their caller.
type database struct{ w *world }

func (d *database) tx(f func(ctx context.Context, tx store.Tx) error) error {
	return d.w.store.InTx(d.w.ctx, f)
}

func (d *database) appendEvent(_ time.Time, ev store.NewEvent) (int64, error) {
	position, _, err := d.w.store.AppendEvent(d.w.ctx, ev)
	return position, err
}

func (d *database) putItem(item store.Item) error {
	return d.tx(func(ctx context.Context, tx store.Tx) error { return d.w.store.PutItem(ctx, tx, item) })
}

func (d *database) enqueue(_ time.Time, spec store.JobSpec) error {
	return d.tx(func(ctx context.Context, tx store.Tx) error {
		_, err := d.w.store.EnqueueJob(ctx, tx, spec)
		return err
	})
}

func (d *database) claim(time.Time) (*store.ClaimedJob, error) {
	return d.w.store.ClaimJob(d.w.ctx, d.w.worker, store.Capabilities{FreeSlots: 2})
}

func (d *database) heartbeat(_ time.Time, ref store.LeaseRef) error {
	_, err := d.w.store.Heartbeat(d.w.ctx, d.w.worker, ref)
	return err
}

func (d *database) complete(_ time.Time, ref store.LeaseRef, c store.Completion) error {
	return d.w.store.Complete(d.w.ctx, d.w.worker, ref, c)
}

func (d *database) expire(at time.Time) error {
	_, err := d.w.store.ExpireLeases(d.w.ctx, at)
	return err
}

func (d *database) dropJob(_ time.Time, item store.ItemRef) error {
	return d.tx(func(ctx context.Context, tx store.Tx) error { return d.w.store.DropJobTx(ctx, tx, item) })
}

func (d *database) appendWait(wait store.JobWaiting) error {
	return d.w.store.AppendWait(d.w.ctx, wait)
}

func (d *database) lastJob() (int64, error) {
	records, err := d.w.store.Records(d.w.ctx, minute(0), minute(1000), "", eventTypes, "x", nil, taskTypes, reviewQuery)
	var id int64
	for _, jobs := range records.Jobs {
		for _, j := range jobs {
			id = max(id, j.ID)
		}
	}
	return id, err
}

func (d *database) read(since, until time.Time, repo string) (Report, error) {
	return Read(d.w.ctx, d.w.store, since, until, repo)
}

func (d *database) compared(since, until, otherSince, otherUntil time.Time) (Comparison, error) {
	return Compare(d.w.ctx, d.w.store, since, until, otherSince, otherUntil, "")
}

func (d *database) effectOf(q EffectQuery) (Effect, error) { return ReadEffect(d.w.ctx, d.w.store, q) }

func (d *database) complexity(r *Report) error { return r.ReadComplexity(d.w.ctx, d.w.store) }

func (d *database) comparedComplexity(c *Comparison) error {
	return c.ReadComplexity(d.w.ctx, d.w.store)
}

func (d *database) totals(reader store.Reader, since, until time.Time, repo string) (Totals, error) {
	return ReadTotals(d.w.ctx, d.w.store, reader, nil, since, until, repo)
}

func (d *database) trendsOf(reader store.Reader, since, until, now time.Time, location *time.Location,
	repo string) (Trends, error) {
	return ReadTrends(d.w.ctx, d.w.store, reader, nil, since, until, now, location, repo)
}

func (d *database) startReplay(run store.ReplayRun, items []store.ReplayItem) error {
	if _, err := d.w.store.SetSetting(d.w.ctx, store.SettingScope{Repo: run.Repo}, protocol.SettingRepository,
		json.RawMessage(`{"sandbox": true}`), "owner", nil); err != nil {
		return err
	}
	if err := d.w.store.StartReplay(d.w.ctx, run, items); err != nil {
		return err
	}
	for _, i := range items {
		if err := d.w.store.SetReplayIssue(d.w.ctx, run.Name, i.N, i.Issue); err != nil {
			return err
		}
	}
	return nil
}

func (d *database) stopReplay(name, reason string) error {
	return d.w.store.StopReplay(d.w.ctx, name, reason)
}

func (d *database) finishReplay(name string) error {
	return d.w.store.FinishReplay(d.w.ctx, name, []string{flow.StepMerged, flow.StepHandover})
}

func (d *database) replaysAt(now time.Time, name, other, by string) (ReplayComparison, error) {
	return CompareReplays(d.w.ctx, d.w.store, name, other, by, now)
}
