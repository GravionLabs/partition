package report

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// queue asks for a session of an item at a minute, which no worker takes yet.
func (w *world) queue(m int, item store.ItemRef, role string) {
	w.t.Helper()
	w.now = minute(m)
	w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := w.store.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: item, Session: protocol.Session{
			Role: role, Tier: "standard", Harness: "claude", Prompt: "p", Base: "main", Ref: "main",
		}})
		return err
	}))
}

// run takes the job that waits at a minute and ends its session at another.
func (w *world) run(from, to int) {
	w.t.Helper()
	w.now = minute(from)
	job, err := w.store.ClaimJob(w.ctx, w.worker, store.Capabilities{FreeSlots: 2})
	w.must(err)
	if job == nil {
		w.t.Fatal("no job")
	}
	w.end(to, job, protocol.OutcomeSucceeded, -1)
}

// wentAll runs item 1 through every part and item 2 through some of them, and
// merges two items that have none.
func wentAll(w *world) {
	// Item 1: first wait 10, implement 10, a review that waits 3 and runs 5,
	// 12 with a person, a fix that waits 2 and runs 8, then 10 to the merge.
	w.accept(0, ref(1))
	w.queue(0, ref(1), flow.RoleImplement)
	w.run(10, 20)
	w.queue(20, ref(1), flow.RoleReview)
	w.run(23, 28)
	w.step(28, ref(1), flow.StepHandover)
	w.step(40, ref(1), flow.StepFix)
	w.queue(40, ref(1), flow.RoleFix)
	w.run(42, 50)
	w.mergeByPartition(60, ref(1))
	// Item 2: first wait 2, implement 8, then 10 to the merge.
	w.accept(60, ref(2))
	w.queue(60, ref(2), flow.RoleImplement)
	w.run(62, 70)
	w.mergeByPartition(80, ref(2))
	// Item 3 is merged by a person, item 4 by partition without a session.
	w.accept(80, ref(3))
	w.session(81, 90, ref(3))
	w.step(90, ref(3), flow.StepMerged)
	w.accept(90, ref(4))
	w.mergeByPartition(95, ref(4))
}

func TestThePartsOfAnItemAddUpToItsLeadTime(t *testing.T) {
	w := newWorld(t)
	wentAll(w)
	r := w.report(0, 120, "")

	want := Parts{
		FirstWait:   minutes(10),
		Sessions:    map[string]Seconds{"implement": minutes(10), "review": minutes(5), "fix": minutes(8)},
		WorkerWaits: map[string]Seconds{"review": minutes(3), "fix": minutes(2)},
		HandedOver:  minutes(12),
		NoJob:       minutes(10),

		FirstWaitReasons:  map[string]Seconds{unknown: minutes(10)},
		WorkerWaitReasons: map[string]Seconds{unknown: minutes(5)},
	}
	i := r.item(t, 1)
	if i.Parts == nil || !reflect.DeepEqual(*i.Parts, want) {
		t.Fatalf("parts %+v", i.Parts)
	}
	sum := i.Parts.FirstWait + i.Parts.HandedOver + i.Parts.NoJob
	for _, byRole := range []map[string]Seconds{i.Parts.Sessions, i.Parts.WorkerWaits} {
		for _, d := range byRole {
			sum += d
		}
	}
	if sum != *i.Lead {
		t.Errorf("parts add up to %s, lead %s", length(sum), length(*i.Lead))
	}
	for _, n := range []int{3, 4} {
		if p := r.item(t, n).Parts; p != nil {
			t.Errorf("item %d has parts: %+v", n, p)
		}
	}

	totals := r.Totals
	if totals.PartItems != 2 || *totals.SessionMinutes != 15.5 || !reflect.DeepEqual(totals.SessionMinutesByRole,
		map[string]float64{"implement": 9, "review": 2.5, "fix": 4}) {
		t.Errorf("items %d, minutes %v %v", totals.PartItems, *totals.SessionMinutes, totals.SessionMinutesByRole)
	}
	var got []string
	shares := 0.0
	for _, p := range totals.Parts {
		got = append(got, p.Part+" "+p.Role+" "+length(p.Mean)+" "+length(p.Median))
		shares += *p.Share
	}
	wantTotals := []string{
		"waited_for_first_session  6m00s 6m00s",
		"session implement 9m00s 9m00s", "session review 2m30s 2m30s", "session fix 4m00s 4m00s",
		"waited_for_worker implement 0m00s 0m00s", "waited_for_worker review 1m30s 1m30s",
		"waited_for_worker fix 1m00s 1m00s",
		"handed_over  6m00s 6m00s", "no_job  10m00s 10m00s",
	}
	if !reflect.DeepEqual(got, wantTotals) || math.Abs(shares-1) > 1e-9 || *totals.Parts[0].Share != 12.0/80 {
		t.Errorf("totals %q, shares %v", got, shares)
	}

	var b strings.Builder
	w.must(r.Markdown(&b))
	md := b.String()
	for _, line := range []string{
		"| Session minutes per merged item | 15.5 (implement 9.0, review 2.5, fix 4.0) |",
		"| Part, over 2 merged items | Mean | Median | Share |",
		"| Waiting for the first session | 6m00s | 6m00s | 15.0 % |",
		"| review sessions | 2m30s | 2m30s | 6.2 % |",
		"| Waiting for a worker: fix | 1m00s | 1m00s | 2.5 % |",
		"| Handed over to a person | 6m00s | 6m00s | 15.0 % |",
		"| Without a job or session (checks and merge) | 10m00s | 10m00s | 25.0 % |",
	} {
		if !strings.Contains(md, line) {
			t.Errorf("no %q in\n%s", line, md)
		}
	}
	if n := strings.Count(md, "| Part"); n != 1 {
		t.Errorf("%d tables of the parts", n)
	}
	data, err := json.Marshal(r)
	w.must(err)
	for _, field := range []string{
		`"parts":{"waited_for_first_session_seconds":600,"session_seconds":{"fix":480,"implement":600,"review":300},"waited_for_worker_seconds":{"fix":120,"review":180},"handed_over_seconds":720,"waited_for_first_session_reason_seconds":{"unknown":600},"waited_for_worker_reason_seconds":{"unknown":300},"no_job_seconds":600}`,
		`"items_with_parts":2`, `"session_minutes_per_merged_item":15.5`,
		`{"part":"session","role":"implement","mean_seconds":540,"median_seconds":540,"share":0.225}`,
		`"parts":null`,
	} {
		if !strings.Contains(string(data), field) {
			t.Errorf("no %s in %s", field, data)
		}
	}
}

func TestAnItemMergedBeforeThePeriodHasNoParts(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.session(1, 2, ref(1))
	w.mergeByPartition(3, ref(1))
	w.at(70, ref(1), store.SourceDispatcher, flow.EventMergeDone, `{}`)
	r := w.report(60, 120, "")
	if i := r.item(t, 1); i.Parts != nil || r.Totals.Parts != nil || r.Totals.SessionMinutes != nil || r.Totals.PartItems != 0 {
		t.Errorf("item %+v, totals %+v", i.Parts, r.Totals)
	}
}

func TestPartsAddUpAsWholeSecondsAndCountAJobNobodyTook(t *testing.T) {
	accepted := day
	at := func(ms int) time.Time { return accepted.Add(time.Duration(ms) * time.Millisecond) }
	ptr := func(t time.Time) *time.Time { return &t }
	merged := at(20_400)
	jobs := []store.JobRecord{
		{Role: "implement", CreatedAt: at(0), LeasedAt: ptr(at(2_600)), ReleasedAt: ptr(at(5_700))},
		// Dropped without a worker.
		{Role: "review", CreatedAt: at(7_300), FinalizedAt: ptr(at(9_900))},
		// Still running at the merge.
		{Role: "fix", CreatedAt: at(12_000), LeasedAt: ptr(at(13_000))},
	}
	first, _ := split(accepted, merged, starts(jobs))
	// With a person from 11 s to 16 s: the job that waits from 12 s counts as
	// that time, the session from 13 s as a session.
	alive := []span{{at(0), at(11_000)}, {at(16_000), merged}}
	got := *parts(accepted, merged, *first, jobs, alive, waitLog{})
	s := func(n float64) Seconds { return Seconds(n * float64(time.Second)) }
	want := Parts{
		FirstWait:   s(2),
		Sessions:    map[string]Seconds{"implement": s(3), "fix": s(7.4)},
		WorkerWaits: map[string]Seconds{"review": s(2)},
		HandedOver:  s(2),
		NoJob:       s(4),

		FirstWaitReasons:  map[string]Seconds{unknown: s(2)},
		WorkerWaitReasons: map[string]Seconds{unknown: s(2)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parts %+v", got)
	}
}

func TestTheCancelledJobOfAnItemWaitedUntilItWasDropped(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.session(1, 2, ref(1))
	w.queue(3, ref(1), flow.RoleReview)
	w.now = minute(7)
	w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
		return w.store.DropJobTx(ctx, tx, ref(1))
	}))
	w.mergeByPartition(10, ref(1))
	p := w.report(0, 60, "").item(t, 1).Parts
	if p == nil || p.WorkerWaits["review"] != minutes(4) || p.NoJob != minutes(4) {
		t.Errorf("parts %+v", p)
	}
}

func TestThePartsOfTwoPeriodsBesideEachOther(t *testing.T) {
	w := newWorld(t)
	// The first hour merges item 1 with a review, the second item 2 without.
	w.accept(0, ref(1))
	w.session(2, 6, ref(1))
	w.queue(6, ref(1), flow.RoleReview)
	w.run(6, 8)
	w.mergeByPartition(10, ref(1))
	w.accept(60, ref(2))
	w.session(61, 71, ref(2))
	w.mergeByPartition(80, ref(2))

	c := w.compare(0, 60, 60, 120)
	d := c.Difference
	if *d.SessionMinutes != 4 || *d.SessionMinutesByRole["review"] != -2 || *d.SessionMinutesByRole["fix"] != 0 ||
		len(d.Parts) != len(c.Before.Parts) || len(d.Parts) != len(c.After.Parts) {
		t.Fatalf("difference %+v", d)
	}
	md := w.markdown(c)
	for _, want := range []string{
		"| All roles | 6.0 | 10.0 | +4.0 |",
		"| review | 2.0 | 0.0 | -2.0 |",
		"| review sessions | 2m00s | 0m00s | -2m00s | 2m00s | 0m00s | -2m00s | 20.0 % | 0.0 % | -20.0 points |",
		"| implement sessions | 4m00s | 10m00s | +6m00s | 4m00s | 10m00s | +6m00s | 40.0 % | 50.0 % | +10.0 points |",
		"| Without a job or session (checks and merge) | 2m00s | 9m00s | +7m00s |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in\n%s", want, md)
		}
	}
	if n := strings.Count(md, "| Part |"); n != 1 {
		t.Errorf("%d tables of the parts", n)
	}

	// Nothing is merged in the second period: unknown, never 0.
	c = w.compare(0, 60, 90, 120)
	if c.After.Parts != nil || c.After.SessionMinutes != nil || c.Difference.SessionMinutes != nil ||
		c.Difference.SessionMinutesByRole["review"] != nil || c.Difference.Parts[0].Mean != nil ||
		c.Difference.Parts[0].Share != nil {
		t.Errorf("after %+v, difference %+v", c.After.Figures, c.Difference)
	}
	md = w.markdown(c)
	for _, want := range []string{
		"| All roles | 6.0 | unknown | unknown |",
		"| Waiting for the first session | 2m00s | unknown | unknown | 2m00s | unknown | unknown | 20.0 % | unknown | unknown |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in\n%s", want, md)
		}
	}
	data, err := json.Marshal(c)
	w.must(err)
	if !strings.Contains(string(data), `"session_minutes_per_merged_item":null`) {
		t.Errorf("json %s", data)
	}
}
