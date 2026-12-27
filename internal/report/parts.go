package report

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// Names of the parts of the time from accepted to merged.
const (
	PartFirstWait  = "waited_for_first_session"
	PartSession    = "session"
	PartWorkerWait = "waited_for_worker"
	PartHandedOver = "handed_over"
	PartNoJob      = "no_job"
)

// Parts split the time from accepted to merged of an item by where it went.
// No two of them overlap, and they add up to the lead time.
type Parts struct {
	// FirstWait is the time until the first session started.
	FirstWait Seconds `json:"waited_for_first_session_seconds"`
	// Sessions are the times with a session, by role.
	Sessions map[string]Seconds `json:"session_seconds"`
	// WorkerWaits are the times, after the first session started, in which a
	// job of a role waited for a worker.
	WorkerWaits map[string]Seconds `json:"waited_for_worker_seconds"`
	// HandedOver is the time the item was with a person, after the first
	// session started and without a session.
	HandedOver Seconds `json:"handed_over_seconds"`
	// FirstWaitReasons split FirstWait, and WorkerWaitReasons the WorkerWaits of
	// all roles together, by the reason recorded for the job that waited, a
	// protocol.Wait code; time without one is unknown.
	FirstWaitReasons  map[string]Seconds `json:"waited_for_first_session_reason_seconds"`
	WorkerWaitReasons map[string]Seconds `json:"waited_for_worker_reason_seconds"`
	// NoJob is the rest: the time without a job or a session, such as the one
	// waiting for the checks and the merge.
	NoJob Seconds `json:"no_job_seconds"`
}

// of is the time of a part; a role without one has 0.
func (p Parts) of(k partKey) Seconds {
	switch k.part {
	case PartFirstWait:
		return p.FirstWait
	case PartSession:
		return p.Sessions[k.role]
	case PartWorkerWait:
		return p.WorkerWaits[k.role]
	case PartHandedOver:
		return p.HandedOver
	}
	return p.NoJob
}

// starts are when the leases of the jobs were taken, in their order: the
// oldest first.
func starts(jobs []store.JobRecord) []time.Time {
	var out []time.Time
	for _, j := range jobs {
		if j.LeasedAt != nil {
			out = append(out, *j.LeasedAt)
		}
	}
	return out
}

// parts splits the time from accepted to merged. first is the time until the
// first session, alive the spans in which the item was neither merged nor with
// a person. Where spans overlap, a session counts before a person, and a person
// before a job that waits.
func parts(accepted, merged time.Time, first Seconds, jobs []store.JobRecord, alive []span, log waitLog) *Parts {
	lead := merged.Sub(accepted)
	begin := time.Duration(first)
	// at is a time after the acceptance in whole seconds, so that the parts
	// still add up when all are written rounded to seconds; the merge stays as
	// it is.
	at := func(t time.Time) time.Duration {
		d := t.Sub(accepted)
		if d >= lead {
			return lead
		}
		return max(d.Truncate(time.Second), begin)
	}
	type stretch struct {
		from, to time.Duration
		role     string
		job      int64
	}
	var sessions, waits, open []stretch
	cuts := []time.Duration{begin, lead}
	add := func(to *[]stretch, from, until time.Time, role string, job int64) {
		s := stretch{at(from), at(until), role, job}
		if s.to > s.from {
			*to = append(*to, s)
			cuts = append(cuts, s.from, s.to)
		}
	}
	or := func(t *time.Time) time.Time {
		if t == nil {
			return merged
		}
		return *t
	}
	for _, j := range jobs {
		if j.LeasedAt == nil {
			add(&waits, j.CreatedAt, or(j.FinalizedAt), j.Role, j.ID)
			continue
		}
		add(&waits, j.CreatedAt, *j.LeasedAt, j.Role, j.ID)
		add(&sessions, *j.LeasedAt, or(j.ReleasedAt), j.Role, j.ID)
	}
	for _, s := range alive {
		add(&open, s.from, s.to, "", 0)
	}
	// The reason of a waiting job changes at its records and at the gaps.
	for _, t := range log.changes(jobs) {
		cuts = append(cuts, at(t))
	}
	slices.Sort(cuts)

	out := &Parts{
		FirstWait: first, Sessions: map[string]Seconds{}, WorkerWaits: map[string]Seconds{},
		FirstWaitReasons: log.firstWait(accepted, begin, jobs), WorkerWaitReasons: map[string]Seconds{},
	}
	for i := 1; i < len(cuts); i++ {
		from, to := cuts[i-1], cuts[i]
		if to <= from {
			continue
		}
		covering := func(all []stretch) int {
			return slices.IndexFunc(all, func(s stretch) bool { return s.from <= from && s.to >= to })
		}
		d := Seconds(to - from)
		if n := covering(sessions); n >= 0 {
			out.Sessions[sessions[n].role] += d
		} else if covering(open) < 0 {
			out.HandedOver += d
		} else if n := covering(waits); n >= 0 {
			out.WorkerWaits[waits[n].role] += d
			out.WorkerWaitReasons[log.reason(waits[n].job, accepted.Add(from))] += d
		} else {
			out.NoJob += d
		}
	}
	return out
}

// partKey names a part; role is empty for a part that has none.
type partKey struct{ part, role string }

func (k partKey) String() string {
	switch k.part {
	case PartFirstWait:
		return "Waiting for the first session"
	case PartSession:
		return cell(k.role) + " sessions"
	case PartWorkerWait:
		return "Waiting for a worker: " + cell(k.role)
	case PartHandedOver:
		return "Handed over to a person"
	}
	return "Without a job or session (checks and merge)"
}

// coreRoles are those listed also when no session of them ran.
var coreRoles = []string{flow.RoleImplement, flow.RoleReview, flow.RoleFix}

// partRoles are the core roles and those seen, the known ones first.
func partRoles(seen map[string]bool) []string {
	out := slices.Clone(coreRoles)
	if seen[flow.RoleRepair] {
		out = append(out, flow.RoleRepair)
	}
	for _, role := range slices.Sorted(maps.Keys(seen)) {
		if !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	return out
}

// partKeys are the parts in their order, for these roles.
func partKeys(roles []string) []partKey {
	keys := []partKey{{part: PartFirstWait}}
	for _, part := range []string{PartSession, PartWorkerWait} {
		for _, role := range roles {
			keys = append(keys, partKey{part, role})
		}
	}
	return append(keys, partKey{part: PartHandedOver}, partKey{part: PartNoJob})
}

// PartFigure is one part over the items with parts.
type PartFigure struct {
	Part string `json:"part"`
	// Role is that of a session or of the job that waited.
	Role   string  `json:"role,omitempty"`
	Mean   Seconds `json:"mean_seconds"`
	Median Seconds `json:"median_seconds"`
	// Share is that of the part in the sum of all parts, between 0 and 1; nil
	// when that sum is 0.
	Share *float64 `json:"share"`
}

// addParts adds the figures of the parts of the items that have them.
func (t *Totals) addParts(items []Item) {
	var all []Parts
	seen := map[string]bool{}
	for _, i := range items {
		if i.Parts == nil {
			continue
		}
		all = append(all, *i.Parts)
		for _, byRole := range []map[string]Seconds{i.Parts.Sessions, i.Parts.WorkerWaits} {
			for role := range byRole {
				seen[role] = true
			}
		}
	}
	t.PartItems = len(all)
	if len(all) == 0 {
		return
	}
	t.WaitReasons = reasonFigures(all)
	keys := partKeys(partRoles(seen))
	sums := make([]time.Duration, len(keys))
	var total, sessions time.Duration
	t.SessionMinutesByRole = map[string]float64{}
	for n, k := range keys {
		values := make([]time.Duration, len(all))
		for i, p := range all {
			values[i] = time.Duration(p.of(k))
			sums[n] += values[i]
		}
		total += sums[n]
		if k.part == PartSession {
			sessions += sums[n]
			t.SessionMinutesByRole[k.role] = sums[n].Minutes() / float64(len(all))
		}
		t.Parts = append(t.Parts, PartFigure{
			Part: k.part, Role: k.role,
			Mean: Seconds(sums[n] / time.Duration(len(all))), Median: *median(values),
		})
	}
	if total > 0 {
		for n := range t.Parts {
			share := float64(sums[n]) / float64(total)
			t.Parts[n].Share = &share
		}
	}
	minutes := sessions.Minutes() / float64(len(all))
	t.SessionMinutes = &minutes
}

// sessionMinutes writes the session minutes per merged item, in all and by
// role.
func (t Totals) sessionMinutes() string {
	if t.SessionMinutes == nil {
		return "-"
	}
	seen := map[string]bool{}
	for role := range t.SessionMinutesByRole {
		seen[role] = true
	}
	var byRole []string
	for _, role := range partRoles(seen) {
		byRole = append(byRole, fmt.Sprintf("%s %.1f", cell(role), t.SessionMinutesByRole[role]))
	}
	return fmt.Sprintf("%.1f (%s)", *t.SessionMinutes, strings.Join(byRole, ", "))
}

func shareOf(f float64) string { return fmt.Sprintf("%.1f %%", 100*f) }

// partsMarkdown writes the table of the parts, when an item has them.
func (t Totals) partsMarkdown(b *strings.Builder) {
	if t.Parts == nil {
		return
	}
	fmt.Fprintf(b, "\n| Part, over %d merged items | Mean | Median | Share |\n| :-- | --: | --: | --: |\n", t.PartItems)
	for _, p := range t.Parts {
		share := "-"
		if p.Share != nil {
			share = shareOf(*p.Share)
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n", partKey{p.Part, p.Role}, length(p.Mean), length(p.Median), share)
	}
	if len(t.WaitReasons) == 0 {
		return
	}
	b.WriteString("\n| Wait, by reason | Reason | Mean | Median | Share |\n| :-- | :-- | --: | --: | --: |\n")
	for _, r := range t.WaitReasons {
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s |\n", waitName(r.Part), cell(r.Reason), length(r.Mean), length(r.Median), shareOf(r.Share))
	}
}

// PartValues is one part of a period in a comparison, or the difference of
// two; a figure that is not known is nil.
type PartValues struct {
	Part   string   `json:"part"`
	Role   string   `json:"role,omitempty"`
	Mean   *Seconds `json:"mean_seconds"`
	Median *Seconds `json:"median_seconds"`
	Share  *float64 `json:"share"`
}

func partValues(all []PartFigure) []PartValues {
	var out []PartValues
	for _, p := range all {
		out = append(out, PartValues{Part: p.Part, Role: p.Role, Mean: &p.Mean, Median: &p.Median, Share: p.Share})
	}
	return out
}

// compareParts gives both periods the same parts and roles and adds their
// differences. A role a known period lacks had no time there.
func (c *Comparison) compareParts() {
	sides := []*Side{&c.Before, &c.After}
	seen := map[string]bool{}
	for _, s := range sides {
		for _, p := range s.Parts {
			if p.Role != "" {
				seen[p.Role] = true
			}
		}
	}
	roles := partRoles(seen)
	keys := partKeys(roles)
	for _, s := range sides {
		if s.Parts == nil {
			continue
		}
		have := map[partKey]PartValues{}
		total := 0.0
		for _, p := range s.Parts {
			have[partKey{p.Part, p.Role}] = p
			if p.Share != nil {
				total += *p.Share
			}
		}
		s.Parts = nil
		for _, k := range keys {
			p, ok := have[k]
			if !ok {
				p = PartValues{Part: k.part, Role: k.role, Mean: new(Seconds), Median: new(Seconds)}
				if total > 0 {
					p.Share = new(float64)
				}
			}
			s.Parts = append(s.Parts, p)
		}
		for _, role := range roles {
			if s.SessionMinutesByRole[role] == nil {
				s.SessionMinutesByRole[role] = new(float64)
			}
		}
	}
	at := func(s *Side, n int) PartValues {
		if s.Parts == nil {
			return PartValues{}
		}
		return s.Parts[n]
	}
	c.Difference.SessionMinutesByRole = map[string]*float64{}
	for _, role := range roles {
		c.Difference.SessionMinutesByRole[role] = less(c.After.SessionMinutesByRole[role], c.Before.SessionMinutesByRole[role])
	}
	for n, k := range keys {
		a, b := at(&c.After, n), at(&c.Before, n)
		c.Difference.Parts = append(c.Difference.Parts, PartValues{
			Part: k.part, Role: k.role,
			Mean: less(a.Mean, b.Mean), Median: less(a.Median, b.Median), Share: less(a.Share, b.Share),
		})
	}
}

// partsMarkdown writes the session minutes and the one table of the parts of
// both periods.
func (c Comparison) partsMarkdown(b *strings.Builder) {
	x, y, d := c.Before, c.After, c.Difference
	seen := map[string]bool{}
	for role := range d.SessionMinutesByRole {
		seen[role] = true
	}
	number := func(f *float64) string { return fmt.Sprintf("%.1f", *f) }
	b.WriteString("\n| Session minutes per merged item | Before | After | Difference |\n| :-- | --: | --: | --: |\n")
	row := func(name string, before, after, difference *float64) {
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n", name, known(before, number), known(after, number), signed(difference, number))
	}
	row("All roles", x.SessionMinutes, y.SessionMinutes, d.SessionMinutes)
	for _, role := range partRoles(seen) {
		row(cell(role), x.SessionMinutesByRole[role], y.SessionMinutesByRole[role], d.SessionMinutesByRole[role])
	}

	b.WriteString("\n| Part | Mean before | Mean after | Difference | Median before | Median after | Difference |" +
		" Share before | Share after | Difference |\n| :-- |" + strings.Repeat(" --: |", 9) + "\n")
	duration := func(s *Seconds) string { return length(*s) }
	share := func(f *float64) string { return shareOf(*f) }
	points := func(f *float64) string { return fmt.Sprintf("%.1f points", 100**f) }
	value := func(s Side, n int) PartValues {
		if s.Parts == nil {
			return PartValues{}
		}
		return s.Parts[n]
	}
	for n, p := range d.Parts {
		before, after := value(x, n), value(y, n)
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", partKey{p.Part, p.Role},
			known(before.Mean, duration), known(after.Mean, duration), signed(p.Mean, duration),
			known(before.Median, duration), known(after.Median, duration), signed(p.Median, duration),
			known(before.Share, share), known(after.Share, share), signed(p.Share, points))
	}
}

// split cuts the lead time at the start of the first session of the item after
// its acceptance; without one before the merge there is nothing to cut at.
// starts are the oldest first.
func split(accepted, merged time.Time, starts []time.Time) (wait, delivery *Seconds) {
	for _, at := range starts {
		if at.Before(accepted) {
			continue
		}
		if at.After(merged) {
			break
		}
		// Whole seconds, so that the two still add up to the lead time when
		// all three are written rounded to seconds.
		w := Seconds(at.Sub(accepted).Truncate(time.Second))
		d := Seconds(merged.Sub(accepted)) - w
		return &w, &d
	}
	return nil, nil
}

// average fills the figures that need every item of the period.
func (t *Totals) average(items []Item, leads, firstWaits, deliveries []time.Duration, mergedConflicts int) {
	t.MedianLead = median(leads)
	t.MedianWait, t.MedianDelivery = median(firstWaits), median(deliveries)
	t.P85Lead, t.P85Wait, t.P85Delivery = p85(leads), p85(firstWaits), p85(deliveries)
	t.addParts(items)
	if n := t.Merged + t.MergedByHand; n > 0 {
		per := float64(mergedConflicts) / float64(n)
		t.ConflictsPerMerged = &per
	}
}

// spend splits the open time of the item into working and waiting.
func (i *Item) spend(open, working []span) {
	var total time.Duration
	for _, o := range open {
		total += o.length()
	}
	i.Working = Seconds(union(working))
	i.Waiting = Seconds(total) - i.Working
	i.open, i.working = open, working
}
