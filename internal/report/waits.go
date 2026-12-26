// The waiting time by its reason (docs/report.md): the reasons the dispatcher
// recorded for the jobs, cut to the parts.

package report

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// UnknownReason is the reason of the time without a recorded one.
const UnknownReason = unknown

// waitLog is what was recorded of why jobs waited: the records of each job in
// their order, and the times the queue was not judged.
type waitLog struct {
	jobs map[int64][]store.JobWaiting
	gaps []store.WaitGap
}

func newWaitLog(waits []store.JobWaiting, gaps []store.WaitGap) waitLog {
	log := waitLog{jobs: map[int64][]store.JobWaiting{}, gaps: gaps}
	for _, w := range waits {
		log.jobs[w.Job] = append(log.jobs[w.Job], w)
	}
	return log
}

// reason is the one recorded for the job that held at t, unknown before its
// first record and while the queue was not judged.
func (l waitLog) reason(job int64, t time.Time) string {
	// The times of the parts are whole seconds after the acceptance, so a
	// change counts from the second it falls in.
	t = t.Add(time.Second - time.Nanosecond)
	for _, g := range l.gaps {
		if g.Since.Before(t) && g.Until.After(t) {
			return unknown
		}
	}
	out := unknown
	for _, w := range l.jobs[job] {
		if w.At.After(t) {
			break
		}
		out = w.Reason
	}
	return out
}

// changes are the times at which a reason of one of the jobs may change.
func (l waitLog) changes(jobs []store.JobRecord) []time.Time {
	var out []time.Time
	for _, j := range jobs {
		for _, w := range l.jobs[j.ID] {
			out = append(out, w.At)
		}
	}
	for _, g := range l.gaps {
		out = append(out, g.Since, g.Until)
	}
	return out
}

// firstWait splits the time from the acceptance to the first session by the
// reason of the job that waited; time without one is unknown.
func (l waitLog) firstWait(accepted time.Time, first time.Duration, jobs []store.JobRecord) map[string]Seconds {
	at := func(t time.Time) time.Duration {
		return min(max(t.Sub(accepted).Truncate(time.Second), 0), first)
	}
	// until is when the job stopped waiting.
	until := func(j store.JobRecord) time.Duration {
		switch {
		case j.LeasedAt != nil:
			return at(*j.LeasedAt)
		case j.FinalizedAt != nil:
			return at(*j.FinalizedAt)
		}
		return first
	}
	cuts := []time.Duration{0, first}
	for _, j := range jobs {
		cuts = append(cuts, at(j.CreatedAt), until(j))
	}
	for _, t := range l.changes(jobs) {
		cuts = append(cuts, at(t))
	}
	slices.Sort(cuts)
	out := map[string]Seconds{}
	for i := 1; i < len(cuts); i++ {
		from, to := cuts[i-1], cuts[i]
		if to <= from {
			continue
		}
		reason := unknown
		if n := slices.IndexFunc(jobs, func(j store.JobRecord) bool { return at(j.CreatedAt) <= from && until(j) >= to }); n >= 0 {
			reason = l.reason(jobs[n].ID, accepted.Add(from))
		}
		out[reason] += Seconds(to - from)
	}
	return out
}

// ReasonFigure is the waiting time of one reason over the items with parts.
type ReasonFigure struct {
	// Part is the wait: PartFirstWait or PartWorkerWait.
	Part   string  `json:"part"`
	Reason string  `json:"reason"`
	Mean   Seconds `json:"mean_seconds"`
	Median Seconds `json:"median_seconds"`
	// Share is that of the reason in the waiting time of its part, between 0
	// and 1.
	Share float64 `json:"share"`
}

// waitParts are the parts that are split by reason.
var waitParts = []string{PartFirstWait, PartWorkerWait}

// reasonsOf are the reasons of one of the waitParts.
func (p Parts) reasonsOf(part string) map[string]Seconds {
	if part == PartFirstWait {
		return p.FirstWaitReasons
	}
	return p.WorkerWaitReasons
}

// reasonFigures are the figures per reason, per part the reason with the most
// time first.
func reasonFigures(all []Parts) []ReasonFigure {
	out := []ReasonFigure{}
	for _, part := range waitParts {
		sums := map[string]time.Duration{}
		var total time.Duration
		for _, p := range all {
			for reason, d := range p.reasonsOf(part) {
				sums[reason] += time.Duration(d)
				total += time.Duration(d)
			}
		}
		var reasons []string
		for reason, sum := range sums {
			if sum > 0 {
				reasons = append(reasons, reason)
			}
		}
		slices.SortFunc(reasons, func(a, b string) int { return cmp.Or(cmp.Compare(sums[b], sums[a]), cmp.Compare(a, b)) })
		for _, reason := range reasons {
			values := make([]time.Duration, len(all))
			for i, p := range all {
				values[i] = time.Duration(p.reasonsOf(part)[reason])
			}
			out = append(out, ReasonFigure{
				Part: part, Reason: reason, Mean: Seconds(sums[reason] / time.Duration(len(all))),
				Median: *median(values), Share: float64(sums[reason]) / float64(total),
			})
		}
	}
	return out
}

// waitName names a wait of the waitParts in the tables of the reasons.
func waitName(part string) string {
	if part == PartFirstWait {
		return "For the first session"
	}
	return "For a worker, later"
}

// ReasonValues is one reason of a period in a comparison, or the difference of
// two; a figure that is not known is nil.
type ReasonValues struct {
	Part   string   `json:"part"`
	Reason string   `json:"reason"`
	Mean   *Seconds `json:"mean_seconds"`
	Median *Seconds `json:"median_seconds"`
	Share  *float64 `json:"share"`
}

func reasonValues(all []ReasonFigure) []ReasonValues {
	if all == nil {
		return nil
	}
	out := []ReasonValues{}
	for _, r := range all {
		out = append(out, ReasonValues{Part: r.Part, Reason: r.Reason, Mean: &r.Mean, Median: &r.Median, Share: &r.Share})
	}
	return out
}

// compareReasons gives both periods the same reasons and adds their
// differences. A reason a period with parts lacks had no time there.
func (c *Comparison) compareReasons() {
	sides := []*Side{&c.Before, &c.After}
	type key struct{ part, reason string }
	have := []map[key]ReasonValues{{}, {}}
	var keys []key
	for i, s := range sides {
		for _, r := range s.WaitReasons {
			k := key{r.Part, r.Reason}
			have[i][k] = r
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	slices.SortStableFunc(keys, func(a, b key) int {
		return cmp.Or(cmp.Compare(slices.Index(waitParts, a.part), slices.Index(waitParts, b.part)), cmp.Compare(a.reason, b.reason))
	})
	for _, k := range keys {
		var both [2]ReasonValues
		for i, s := range sides {
			r, ok := have[i][k]
			switch {
			case ok:
			case s.WaitReasons == nil:
				r = ReasonValues{Part: k.part, Reason: k.reason}
			default:
				r = ReasonValues{Part: k.part, Reason: k.reason, Mean: new(Seconds), Median: new(Seconds), Share: new(float64)}
			}
			both[i] = r
		}
		c.Difference.WaitReasons = append(c.Difference.WaitReasons, ReasonValues{
			Part: k.part, Reason: k.reason, Mean: less(both[1].Mean, both[0].Mean),
			Median: less(both[1].Median, both[0].Median), Share: less(both[1].Share, both[0].Share),
		})
	}
	// The sides are filled last, as a nil list says that a period has no parts.
	for i, s := range sides {
		if s.WaitReasons == nil {
			continue
		}
		list := []ReasonValues{}
		for _, k := range keys {
			r, ok := have[i][k]
			if !ok {
				r = ReasonValues{Part: k.part, Reason: k.reason, Mean: new(Seconds), Median: new(Seconds), Share: new(float64)}
			}
			list = append(list, r)
		}
		s.WaitReasons = list
	}
}

// reasonsMarkdown writes the one table of the reasons of both periods.
func (c Comparison) reasonsMarkdown(b *strings.Builder) {
	if len(c.Difference.WaitReasons) == 0 {
		return
	}
	b.WriteString("\n| Wait, by reason | Reason | Mean before | Mean after | Difference | Median before | Median after | Difference |" +
		" Share before | Share after | Difference |\n| :-- | :-- |" + strings.Repeat(" --: |", 9) + "\n")
	duration := func(s *Seconds) string { return length(*s) }
	share := func(f *float64) string { return shareOf(*f) }
	points := func(f *float64) string { return fmt.Sprintf("%.1f points", 100**f) }
	value := func(s Side, n int) ReasonValues {
		if s.WaitReasons == nil {
			return ReasonValues{}
		}
		return s.WaitReasons[n]
	}
	for n, d := range c.Difference.WaitReasons {
		before, after := value(c.Before, n), value(c.After, n)
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", waitName(d.Part), cell(d.Reason),
			known(before.Mean, duration), known(after.Mean, duration), signed(d.Mean, duration),
			known(before.Median, duration), known(after.Median, duration), signed(d.Median, duration),
			known(before.Share, share), known(after.Share, share), signed(d.Share, points))
	}
}
