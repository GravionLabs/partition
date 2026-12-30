package report

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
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

// What was open when the period began needs events from before it, which
// store.ReadActivity reads.
func TestTheSpansOpenAtTheStartOfAPeriodAreReadFromTheDatabase(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	users := map[string]string{repo: "owner"}
	open, over := store.ItemRef{Repo: repo, Number: 1}, store.ItemRef{Repo: repo, Number: 2}
	release := store.ItemRef{Repo: repo, Number: 1, Kind: store.KindRelease}
	base := func(m int, typ string) {
		w.log(minute(m), store.NewEvent{
			Source: events.SourceGitHub, Type: typ, Key: fmt.Sprintf("%s#0/%s/%d", repo, typ, m),
			Payload: json.RawMessage(`{"repo":"` + repo + `"}`),
		})
	}
	// A phase that is over before the period, then one that lasts into it.
	base(1, events.BaseRed)
	base(2, events.BaseGreen)
	base(3, events.BaseRed)
	base(4, events.BaseRed)
	w.accept(5, over)
	w.step(6, over, flow.StepHandover)
	w.step(7, over, flow.StepImplement)
	w.accept(5, open)
	w.step(8, open, flow.StepHandover)
	w.at(9, release, store.SourceDispatcher, flow.EventStepChanged, `{"to":"approval"}`)
	w.must(w.store.StartIdle(w.ctx, store.Idle{Since: minute(10)}))
	w.put(store.Item{Ref: open, FlowName: "default", FlowVersion: 1, Step: flow.StepHandover})
	w.put(store.Item{Ref: over, FlowName: "default", FlowVersion: 1, Step: flow.StepImplement})
	w.put(store.Item{Ref: release, FlowName: flow.NameRelease, FlowVersion: 1, Step: flow.StepApproval})
	w.now = minute(120)

	for name, c := range map[string]struct {
		reader store.Reader
		repo   string
		want   []string
	}{
		"its user": {store.Reader{User: "owner"}, "", []string{
			"base_red " + repo + "#0 3-...", "handover " + repo + "#1 8-...",
			"release_waiting " + repo + "#1 9-...", "idle #0 10-...",
		}},
		"another user sees the idle time only": {store.Reader{User: "guest"}, "", []string{"idle #0 10-..."}},
		"another repository":                   {store.Reader{All: true}, "GravionLabs/other", []string{"idle #0 10-..."}},
	} {
		evs, err := w.store.ReadActivity(w.ctx, store.ActivityQuery{
			Reader: c.reader, RepoUsers: users, Repo: c.repo, Since: minute(60), ReleaseWaits: flow.ReleaseWaitSteps(),
		})
		w.must(err)
		spans, err := buildSpans(evs, span{minute(60), minute(100)})
		w.must(err)
		var got []string
		for _, s := range spans {
			got = append(got, spanText(s))
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
