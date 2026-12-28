package dispatcher

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// Nobody reads the state: the loop of the dispatcher records why a job waits,
// and the reason is the one the state gives.
func TestTheExpiryLoopRecordsWhyAJobWaits(t *testing.T) {
	t.Parallel()
	opts := readOptions()
	opts.ExpireEvery = 10 * time.Millisecond
	e := newEnv(t, opts)
	e.worker("owner", "laptop", 1, repo)
	e.enqueue(1)

	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.server.RunExpiry(ctx)
	}()
	recorded := func() int {
		return e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventJobWaiting)
	}
	for deadline := time.Now().Add(10 * time.Second); recorded() == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if n := recorded(); n != 1 {
		t.Fatalf("%d records", n)
	}
	state, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, inWorkOf(e.server.repositories(), e.server.flows))
	if err != nil {
		t.Fatal(err)
	}
	want := readState(state, e.clock.Now()).WaitingJobs[0].Reason
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'reason' = $2`, store.EventJobWaiting, want); n != 1 {
		t.Errorf("no record of the reason of the state, %s", want)
	}
}

func TestTheReportSplitsTheWaitsOfTheItemsOfTheReader(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	// wait queues a job of an item, has its reason recorded, lets it wait two
	// minutes and runs it to a merge by partition.
	wait := func(user string, ref store.ItemRef, record func(job int64)) {
		w.accept(ref)
		w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
			_, err := w.store.EnqueueJob(ctx, tx, store.JobSpec{User: user, Item: ref, Session: protocol.Session{
				Role: flow.RoleImplement, Tier: "standard", Harness: "claude", Prompt: "p", Base: "main", Ref: "main",
			}})
			return err
		}))
		var id int64
		w.must(w.pool.QueryRow(w.ctx, `SELECT max(id) FROM river_job`).Scan(&id))
		record(id)
		w.clock.Advance(2 * time.Minute)
		job, err := w.store.ClaimJob(w.ctx, w.workers[user], store.Capabilities{FreeSlots: 2})
		w.must(err)
		if job == nil {
			t.Fatal("no job")
		}
		w.end(job, protocol.OutcomeSucceeded, -1, "")
		w.add(&ref, store.SourceDispatcher, flow.EventMergeDone, `{}`)
		w.step(ref, flow.StepMerged)
	}
	// Without a judgment of the queue, which would be long ago at the read.
	recorded := func(ref store.ItemRef, reason string) func(int64) {
		return func(job int64) {
			w.must(w.store.AppendWait(w.ctx, store.JobWaiting{
				Job: job, Repo: ref.Repo, Number: ref.Number, Reason: reason, At: w.clock.Now().Add(-time.Hour),
			}))
		}
	}
	mine, theirs := store.ItemRef{Repo: repo, Number: 1}, store.ItemRef{Repo: otherRepo, Number: 2}
	wait("owner", mine, recorded(mine, protocol.WaitQueued))
	wait("guest", theirs, recorded(theirs, protocol.WaitSlotLimit))

	got, body := w.report(w.readToken("owner", false), "")
	// The minute before its job was queued is unknown.
	if len(got.WaitReasons) != 2 || got.WaitReasons[0].Part != report.PartFirstWait ||
		got.WaitReasons[0].Reason != protocol.WaitQueued || got.WaitReasons[0].MeanSeconds != 120 ||
		got.WaitReasons[1].Reason != report.UnknownReason || got.MedianFirstWaitSeconds == nil {
		t.Errorf("owner: %s", body)
	}
	if strings.Contains(body, protocol.WaitSlotLimit) {
		t.Errorf("owner sees the waits of another user: %s", body)
	}
	if got, body = w.report(w.readToken("guest", false), ""); len(got.WaitReasons) != 2 ||
		got.WaitReasons[0].Reason != protocol.WaitSlotLimit {
		t.Errorf("guest: %s", body)
	}
}

func TestTheReportWithoutRecordsHasNoMedianWait(t *testing.T) {
	t.Parallel()
	out := readReport(report.Report{Totals: report.Totals{
		MedianWait:  new(report.Seconds),
		WaitReasons: []report.ReasonFigure{{Part: report.PartFirstWait, Reason: report.UnknownReason, Share: 1}},
	}}, protocol.ReadReport{})
	if out.MedianFirstWaitSeconds != nil || len(out.WaitReasons) != 1 {
		t.Errorf("%+v", out)
	}
}
