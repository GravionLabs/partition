package report

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// judge records the reasons as of a minute. With no tags, slots and limits in
// the way the one worker of the world makes a job queued once it was seen.
func (w *world) judge(m int) {
	w.t.Helper()
	w.now = minute(m)
	w.must(w.store.RecordWaits(w.ctx, store.InWork{}, w.now))
}

// recorded appends a record of the job that was added last.
func (w *world) recorded(m int, item store.ItemRef, job int64, reason string) {
	w.t.Helper()
	w.now = minute(m)
	w.must(w.store.AppendWait(w.ctx, store.JobWaiting{
		Job: job, Repo: item.Repo, Number: item.Number, Kind: item.Kind, Reason: reason, At: w.now,
	}))
}

// lastJob is the id of the job that was added last.
func (w *world) lastJob() int64 {
	w.t.Helper()
	records, err := w.store.Records(w.ctx, minute(0), minute(1000), "", eventTypes, "x", nil, taskTypes, reviewQuery)
	w.must(err)
	var id int64
	for _, jobs := range records.Jobs {
		for _, j := range jobs {
			id = max(id, j.ID)
		}
	}
	return id
}

func sumOf(all map[string]Seconds) (out Seconds) {
	for _, d := range all {
		out += d
	}
	return out
}

// waited runs item 1 with a first wait of 10 minutes, without a record for the
// first 2, and a review that waits 6.
func waited(w *world) {
	w.accept(0, ref(1))
	w.queue(0, ref(1), flow.RoleImplement)
	first := w.lastJob()
	w.recorded(2, ref(1), first, protocol.WaitNoWorkerSeen)
	w.recorded(5, ref(1), first, protocol.WaitNoFreeSlot)
	w.run(10, 20)
	w.queue(20, ref(1), flow.RoleReview)
	review := w.lastJob()
	w.recorded(21, ref(1), review, protocol.WaitPaused)
	w.recorded(24, ref(1), review, protocol.WaitQueued)
	w.run(26, 30)
	w.mergeByPartition(40, ref(1))
}

func TestTheWaitsOfAnItemAreSplitByTheRecordedReason(t *testing.T) {
	w := newWorld(t)
	waited(w)
	r := w.report(0, 60, "")

	p := r.item(t, 1).Parts
	first := map[string]Seconds{unknown: minutes(2), protocol.WaitNoWorkerSeen: minutes(3), protocol.WaitNoFreeSlot: minutes(5)}
	later := map[string]Seconds{unknown: minutes(1), protocol.WaitPaused: minutes(3), protocol.WaitQueued: minutes(2)}
	if !reflect.DeepEqual(p.FirstWaitReasons, first) || !reflect.DeepEqual(p.WorkerWaitReasons, later) {
		t.Fatalf("first %v, later %v", p.FirstWaitReasons, p.WorkerWaitReasons)
	}
	if sumOf(p.FirstWaitReasons) != p.FirstWait || sumOf(p.WorkerWaitReasons) != p.WorkerWaits[flow.RoleReview] {
		t.Errorf("the reasons do not add up: %+v", p)
	}
	var got []string
	for _, f := range r.Totals.WaitReasons {
		got = append(got, f.Part+" "+f.Reason+" "+length(f.Mean)+" "+length(f.Median)+" "+shareOf(f.Share))
	}
	want := []string{
		"waited_for_first_session no_free_slot 5m00s 5m00s 50.0 %",
		"waited_for_first_session no_worker_seen 3m00s 3m00s 30.0 %",
		"waited_for_first_session unknown 2m00s 2m00s 20.0 %",
		"waited_for_worker paused 3m00s 3m00s 50.0 %",
		"waited_for_worker queued 2m00s 2m00s 33.3 %",
		"waited_for_worker unknown 1m00s 1m00s 16.7 %",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reasons %q", got)
	}
	var b strings.Builder
	w.must(r.Markdown(&b))
	for _, line := range []string{
		"| Wait, by reason | Reason | Mean | Median | Share |",
		"| For the first session | no_free_slot | 5m00s | 5m00s | 50.0 % |",
		"| For a worker, later | paused | 3m00s | 3m00s | 50.0 % |",
	} {
		if !strings.Contains(b.String(), line) {
			t.Errorf("no %q in\n%s", line, b.String())
		}
	}
	data, err := json.Marshal(r)
	w.must(err)
	if field := `{"part":"waited_for_first_session","reason":"no_free_slot","mean_seconds":300,"median_seconds":300,"share":0.5}`; !strings.Contains(string(data), field) {
		t.Errorf("no %s in %s", field, data)
	}
}

func TestTheTimeInWhichTheQueueWasNotJudgedIsUnknown(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.queue(0, ref(1), flow.RoleImplement)
	// Judged at 1 and 2, then not until 7, then not any more.
	w.judge(1)
	w.judge(2)
	w.judge(7)
	w.run(12, 20)
	w.mergeByPartition(30, ref(1))
	p := w.report(0, 60, "").item(t, 1).Parts

	// Unknown: before the first record, from 2 to 7, and from 7 on.
	known := p.FirstWait - p.FirstWaitReasons[unknown]
	if p.FirstWaitReasons[unknown] != minutes(11) || known != minutes(1) || sumOf(p.FirstWaitReasons) != p.FirstWait {
		t.Errorf("reasons %v", p.FirstWaitReasons)
	}
}

func TestTheReasonsOfTwoPeriodsBesideEachOther(t *testing.T) {
	w := newWorld(t)
	waited(w)
	// The second period has an item that waited for one reason only.
	w.accept(100, ref(2))
	w.queue(100, ref(2), flow.RoleImplement)
	w.recorded(100, ref(2), w.lastJob(), protocol.WaitSlotLimit)
	w.run(104, 110)
	w.mergeByPartition(120, ref(2))
	c := (func() Comparison {
		c, err := Compare(w.ctx, w.store, minute(0), minute(60), minute(60), minute(200), "")
		w.must(err)
		return c
	})()

	find := func(all []ReasonValues, reason string) ReasonValues {
		for _, r := range all {
			if r.Part == PartFirstWait && r.Reason == reason {
				return r
			}
		}
		t.Fatalf("no %s in %+v", reason, all)
		return ReasonValues{}
	}
	if len(c.Before.WaitReasons) != len(c.After.WaitReasons) || len(c.Difference.WaitReasons) != len(c.After.WaitReasons) {
		t.Fatalf("lengths %d %d %d", len(c.Before.WaitReasons), len(c.After.WaitReasons), len(c.Difference.WaitReasons))
	}
	if d := find(c.Difference.WaitReasons, protocol.WaitSlotLimit); *d.Mean != minutes(4) || *d.Share != 1 {
		t.Errorf("slot limit %s %v", length(*d.Mean), *d.Share)
	}
	if d := find(c.Difference.WaitReasons, protocol.WaitNoFreeSlot); *d.Median != -minutes(5) {
		t.Errorf("no free slot %s", length(*d.Median))
	}
	var b strings.Builder
	w.must(c.Markdown(&b))
	if line := "| For the first session | slot_limit | 0m00s | 4m00s | +4m00s |"; !strings.Contains(b.String(), line) {
		t.Errorf("no %q in\n%s", line, b.String())
	}
}
