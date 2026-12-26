// Package report turns the event log of a period into the figures of a run:
// time, sessions, rounds, conflicts, outcome and cost per item and in total,
// and what was counted of events, calls and quota.
package report

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// Outcomes of an item at the end of the period.
const (
	Merged       = "merged"
	MergedByHand = "merged by hand"
	HandedOver   = "handed over"
	Open         = "open"
	// Closed is a handed-over item whose issue was closed.
	Closed = "closed"
	// Reverted is a merge a person took back.
	Reverted = "reverted"
)

// trackerWrite is the type of the event that carries the reason of a
// handover.
const trackerWrite = "tracker.write"

// eventTypes are the events a report reads.
var eventTypes = []string{
	events.ItemAccepted, events.PullMerged, flow.EventStepChanged, flow.EventMergeDone, flow.EventMergeRefused,
	flow.EventPullRead, trackerWrite, events.ItemReverted,
}

// taskTypes are the events of a task and of a release a report reads.
var taskTypes = []string{flow.EventTaskRequested, flow.EventReleaseRequested, flow.EventStepChanged}

// reviewQuery is what a report reads for the findings.
var reviewQuery = store.ReviewQuery{
	Review: flow.RoleReview, Implement: flow.RoleImplement,
	PullTypes: []string{events.PullOpened, events.PullHeadChanged, events.PullMerged, flow.EventPullRead},
}

// Seconds is a duration, in JSON as whole seconds.
type Seconds time.Duration

// MarshalJSON implements json.Marshaler.
func (s Seconds) MarshalJSON() ([]byte, error) {
	return json.Marshal(int64(time.Duration(s).Round(time.Second) / time.Second))
}

// Cost is the cost of sessions that ended. A session whose cost is not known,
// because it was stopped, lost or ran before the worker reported it, counts as
// Unknown and is never taken for free.
type Cost struct {
	// USD is the sum of the known costs, nil when none is known.
	USD     *float64 `json:"usd"`
	Unknown int      `json:"sessions_without_cost"`
	// known counts the sessions the sum is of.
	known int
}

func (c *Cost) add(s store.SessionRecord) {
	if s.Usage == nil || s.Usage.CostUSD == nil {
		c.Unknown++
		return
	}
	sum := *s.Usage.CostUSD
	if c.USD != nil {
		sum += *c.USD
	}
	c.USD = &sum
	c.known++
}

// Known counts the sessions whose cost is known: those USD is the sum of.
func (c Cost) Known() int { return c.known }

// merge adds the cost of other sessions.
func (c *Cost) merge(o Cost) {
	c.Unknown += o.Unknown
	c.known += o.known
	if o.USD == nil {
		return
	}
	sum := *o.USD
	if c.USD != nil {
		sum += *c.USD
	}
	c.USD = &sum
}

// Item is one item that was active in the period.
type Item struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Outcome string `json:"outcome"`
	// Step is the step at the end of the period.
	Step string `json:"step"`
	// Reason is that of the last handover, also of an item merged since.
	Reason     string     `json:"handover_reason,omitempty"`
	AcceptedAt *time.Time `json:"accepted_at"`
	MergedAt   *time.Time `json:"merged_at"`
	// Lead is the time from accepted to merged, also when the item was
	// accepted before the period.
	Lead *Seconds `json:"lead_seconds"`
	// WaitedForStart is the time from the acceptance Lead counts from to the
	// start of the first session after it, StartToMerged the time from there
	// to the merge; the two add up to Lead. Both are nil unless partition
	// merged the item and it had such a session.
	WaitedForStart *Seconds `json:"waited_for_start_seconds"`
	StartToMerged  *Seconds `json:"start_to_merged_seconds"`
	// Parts split Lead by where the time went; nil unless partition merged the
	// item in the period and it had a session after its acceptance.
	Parts *Parts `json:"parts"`
	// Working is the time of the period with a session, Waiting the time
	// without one, while the item was neither merged nor with a person.
	Working Seconds `json:"working_seconds"`
	Waiting Seconds `json:"waiting_seconds"`
	// Sessions counts the sessions started in the period by role.
	Sessions map[string]int `json:"sessions"`
	// ReviewRounds are the reviews that ended with a verdict.
	ReviewRounds int  `json:"review_rounds"`
	Conflicts    int  `json:"conflicts"`
	Cost         Cost `json:"cost"`
	// AllowedPaths are the protected paths the merge changed by the permission
	// of an admin.
	AllowedPaths []string `json:"allowed_paths,omitempty"`

	handovers int
	// reasons are those of the handovers in the period, codes their codes.
	reasons     []string
	codes       []string
	gaveBack    int
	leaseLosses int
	inPeriod    bool
	// takenBack says that a merge of the item was taken back in the period.
	takenBack bool
	// handedOverAt are the times of the handovers in the period, open the
	// spans of the period in which the item was neither merged nor with a
	// person, working the spans of its sessions within those. The trends cut
	// them into days.
	handedOverAt  []time.Time
	open, working []span
}

// The methods below tell the read side which items a figure of the report
// counted, so that it can list them.

// MergedWithin is when the item was merged, for a merge the report counts in
// its period as that of partition or of a person; nil otherwise, also after a
// merge that was taken back.
func (i Item) MergedWithin() *time.Time {
	if !i.inPeriod || i.Outcome != Merged && i.Outcome != MergedByHand {
		return nil
	}
	return i.MergedAt
}

// Handovers are the times of the handovers in the period, the oldest first.
func (i Item) Handovers() []time.Time { return i.handedOverAt }

// TakenBack says whether a merge of the item was taken back in the period.
func (i Item) TakenBack() bool { return i.takenBack }

// LeaseLosses counts the leases of the item that expired in the period.
func (i Item) LeaseLosses() int { return i.leaseLosses }

// Worker is one worker that had a session in the period.
type Worker struct {
	Worker   string `json:"worker"`
	Sessions int    `json:"sessions"`
	// Slots are those of its last registration.
	Slots int `json:"slots"`
	// Active is the time from its first to its last session, Busy the time of
	// all its sessions together. Busy by Active is the average number of
	// sessions at a time, Average; Peak is the largest.
	Active  Seconds `json:"active_seconds"`
	Busy    Seconds `json:"busy_seconds"`
	Average float64 `json:"average_parallel"`
	Peak    int     `json:"peak_parallel"`
}

// Totals are the figures of the period.
type Totals struct {
	Merged       int `json:"merged"`
	MergedByHand int `json:"merged_by_hand"`
	// MergedByPermission are those of Merged that changed protected paths only
	// the permission of an admin covered (ADR 0009).
	MergedByPermission int `json:"merged_by_permission"`
	// Reverted are the items whose merge was taken back in the period. One
	// that was not merged again since counts neither as merged nor as open.
	Reverted int `json:"reverted"`
	// Handovers counts every handover in the period, also of an item that
	// went on or was merged since.
	Handovers  int `json:"handovers"`
	HandedOver int `json:"handed_over"`
	Closed     int `json:"closed"`
	Open       int `json:"open"`
	// MedianLead is of the items partition merged in the period.
	MedianLead *Seconds `json:"median_lead_seconds"`
	// MedianWait and MedianDelivery are those of WaitedForStart and
	// StartToMerged of these items that have them. Medians do not add up.
	MedianWait     *Seconds `json:"median_waited_for_start_seconds"`
	MedianDelivery *Seconds `json:"median_start_to_merged_seconds"`
	// P85Lead, P85Wait and P85Delivery are the 85th percentiles of what the
	// three medians are of. Only the read side sends them; partition report
	// does not print them.
	P85Lead     *Seconds `json:"-"`
	P85Wait     *Seconds `json:"-"`
	P85Delivery *Seconds `json:"-"`
	// PartItems are the items with Parts, those the figures of Parts and the
	// session minutes are of.
	PartItems int `json:"items_with_parts"`
	// Parts are the parts of the lead time over these items, in the order of
	// Parts; nil when there is none.
	Parts []PartFigure `json:"parts"`
	// WaitReasons split the two waits of these items by reason; nil when there
	// is no item with parts.
	WaitReasons []ReasonFigure `json:"wait_reasons"`
	// SessionMinutes are the minutes of the sessions of these items per such
	// item, in all and by role; nil when there is none.
	SessionMinutes       *float64           `json:"session_minutes_per_merged_item"`
	SessionMinutesByRole map[string]float64 `json:"session_minutes_per_merged_item_by_role"`
	Sessions             map[string]int     `json:"sessions"`
	Conflicts            int                `json:"conflicts"`
	// ConflictsPerMerged is the conflicts in the period of the items merged in
	// it, by partition or by hand, per such item; nil when none was merged.
	ConflictsPerMerged *float64 `json:"conflicts_per_merged_item"`
	Repairs            Repairs  `json:"repairs"`
	// Stopped are the sessions that ended cancelled.
	Stopped int `json:"stopped_sessions"`
	// LeaseLosses are the leases that expired in the period.
	LeaseLosses int `json:"lease_losses"`
	// DoubleTakes are the pairs of leases of one item that were live at the
	// same time. The store rules them out; the report checks it.
	DoubleTakes int  `json:"double_takes"`
	Cost        Cost `json:"cost"`
}

// Repairs are the repair sessions of the period.
type Repairs struct {
	Sessions int `json:"sessions"`
	// GaveBack are those after which the item went on.
	GaveBack int `json:"gave_back"`
	// Cost is part of the cost of the period.
	Cost Cost `json:"cost"`
}

// Base is the base branch of a repository that was red in the period.
type Base struct {
	Repo string `json:"repo"`
	// Times counts the times it was red in the period, also one that began
	// before it.
	Times int `json:"red_times"`
	// Red is how long it was red in the period, from when the reader saw it
	// turn red to when it saw it green.
	Red      Seconds `json:"red_seconds"`
	RedAtEnd bool    `json:"red_at_end"`
}

// Flaky is a check that failed and later passed on the same commit in the
// period.
type Flaky struct {
	Repo  string `json:"repo"`
	Check string `json:"check"`
	// Commits are those it did so on, in order.
	Commits []string `json:"commits"`
	// FixSessions are the fix sessions of the period that started for an item
	// while its head, which later passed unchanged, was red.
	FixSessions int `json:"fix_sessions"`
}

// Report is what happened between Since and Until, without Until.
type Report struct {
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Repo    string    `json:"repo,omitempty"`
	Totals  Totals    `json:"totals"`
	Items   []Item    `json:"items"`
	Workers []Worker  `json:"workers"`
	Bases   []Base    `json:"bases"`
	Flaky   []Flaky   `json:"flaky_checks"`
	Defects Defects   `json:"defects"`
	// Tasks are apart from the items: no figure of Totals and Items counts
	// them.
	Tasks []TaskKind `json:"tasks"`
	// Releases are those open at some time of the period.
	Releases []Release `json:"releases"`
	// ReleaseFigures are of the releases that ended in the period.
	ReleaseFigures ReleaseFigures `json:"release_figures"`
	// ConflictFiles are the files with the most conflicts of the period.
	ConflictFiles []ConflictFile `json:"conflict_files"`
	// Findings are those of the reviews of the period.
	Findings Findings `json:"findings"`
	// Idle is the time of the period in which the instance was idle. It is of
	// the instance, so no filter for a repository or a reader changes it.
	Idle IdleTime `json:"idle"`
	// Targets are the figures that have a target, after Judge only.
	Targets []Target `json:"targets,omitempty"`
	// Rates are derived from the figures above.
	Rates Rates `json:"rates"`
	// CommandTime is that of the sessions of the items that started in the
	// period and ended in it, by role.
	CommandTime []CommandTime `json:"command_time"`
	// Groups are the figures by flow version or model, after GroupBy only.
	Groups *Groups `json:"groups,omitzero"`
	Measured

	grouped grouped
}

// Read reads the report of a period from the store; an empty repo means every
// repository.
func Read(ctx context.Context, s *store.Store, since, until time.Time, repo string) (Report, error) {
	if !until.After(since) {
		return Report{}, fmt.Errorf("the period ends at %s, not after its start %s", stamp(until), stamp(since))
	}
	records, err := s.Records(ctx, since, until, repo, eventTypes,
		events.SourceGitHub, []string{events.BaseRed, events.BaseGreen, events.CheckFlaky}, taskTypes, reviewQuery)
	if err != nil {
		return Report{}, err
	}
	return build(records, since, until, repo)
}

// ReadTotals reads the totals of a period as Read does, of the items the reader
// may see only; an empty repo means every repository.
func ReadTotals(ctx context.Context, s *store.Store, reader store.Reader, repoUsers map[string]string,
	since, until time.Time, repo string) (Totals, error) {
	p, err := ReadPeriod(ctx, s, reader, repoUsers, since, until, until, repo)
	if err != nil {
		return Totals{}, err
	}
	return p.Totals()
}

// ReadFor reads the report of a period as Read does, of what the reader may see
// only (Period.Report).
func ReadFor(ctx context.Context, s *store.Store, reader store.Reader, repoUsers map[string]string,
	since, until time.Time, repo string) (Report, error) {
	p, err := ReadPeriod(ctx, s, reader, repoUsers, since, until, until, repo)
	if err != nil {
		return Report{}, err
	}
	return p.Report()
}

// ofReader keeps of the records what ofItems keeps, and also limits the causes
// of faults to the visible items. What belongs to a repository and to no item,
// red bases, flaky checks and bug issues without a stored cause, stays for a
// repository the reader sees. It leaves the given records as they are.
func ofReader(records store.Records, items map[store.ItemRef]bool, sees func(string) bool) (store.Records, error) {
	records = ofItems(records, items)
	records.CauseEvents = slices.DeleteFunc(slices.Clone(records.CauseEvents),
		func(e store.Event) bool { return !items[*e.Item] })
	var err error
	// keep says whether an event of a repository is for the reader.
	keep := func(ev store.Event, bug bool) bool {
		var p struct {
			Repo string `json:"repo"`
			Item int    `json:"item"`
		}
		if e := json.Unmarshal(ev.Payload, &p); e != nil {
			err = fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, e)
			return false
		}
		if !bug {
			return sees(p.Repo)
		}
		// A bug issue goes with its cause; without a stored one, it goes with
		// the repository. Flows holds every stored issue.
		cause := store.ItemRef{Repo: p.Repo, Number: p.Item}
		if _, stored := records.Flows[cause]; stored || items[cause] {
			return items[cause]
		}
		return sees(p.Repo)
	}
	records.RepoEvents = slices.DeleteFunc(slices.Clone(records.RepoEvents),
		func(e store.Event) bool { return !keep(e, false) })
	records.Defects = slices.DeleteFunc(slices.Clone(records.Defects),
		func(e store.Event) bool { return !keep(e, true) })
	return records, err
}

// ofItems keeps of the sessions, events and reviews those of the items. It
// leaves the given records as they are.
func ofItems(records store.Records, items map[store.ItemRef]bool) store.Records {
	records.Sessions = slices.DeleteFunc(slices.Clone(records.Sessions),
		func(r store.SessionRecord) bool { return !items[r.Item] })
	records.Events = slices.DeleteFunc(slices.Clone(records.Events),
		func(e store.Event) bool { return !items[*e.Item] })
	records.Conflicts = slices.DeleteFunc(slices.Clone(records.Conflicts),
		func(e store.Event) bool { return !items[*e.Item] })
	records.Reviews = slices.DeleteFunc(slices.Clone(records.Reviews),
		func(e store.ReviewEvent) bool { return !items[*e.Item] })
	return records
}

// span is a time from, to; to is excluded.
type span struct{ from, to time.Time }

// clip cuts a span to another one; the result is empty when they do not
// overlap.
func (s span) clip(by span) span {
	if s.from.Before(by.from) {
		s.from = by.from
	}
	if s.to.After(by.to) {
		s.to = by.to
	}
	if s.to.Before(s.from) {
		s.to = s.from
	}
	return s
}

func (s span) length() time.Duration { return s.to.Sub(s.from) }

// union returns how long at least one of the spans lasts.
func union(spans []span) time.Duration {
	slices.SortFunc(spans, func(a, b span) int { return a.from.Compare(b.from) })
	var total time.Duration
	var end time.Time
	for _, s := range spans {
		if s.from.Before(end) {
			s.from = end
		}
		if s.to.After(s.from) {
			total += s.length()
			end = s.to
		}
	}
	return total
}

func build(records store.Records, since, until time.Time, repo string) (Report, error) {
	period := span{since, until}
	out := Report{
		Since: since.UTC(), Until: until.UTC(), Repo: repo, Items: []Item{}, Workers: []Worker{}, Bases: []Base{},
		Totals: Totals{Sessions: map[string]int{}},
	}
	var err error
	if out.Measured, err = measure(records, since, until); err != nil {
		return Report{}, err
	}
	if out.Bases, err = buildBases(records.RepoEvents, period); err != nil {
		return Report{}, err
	}
	if out.Flaky, err = buildFlaky(records, period); err != nil {
		return Report{}, err
	}
	if out.grouped, err = groupData(records, period); err != nil {
		return Report{}, err
	}
	if out.Idle, err = buildIdle(records.Idle, period); err != nil {
		return Report{}, err
	}
	out.CommandTime = commandTimes(out.grouped.sessions)
	itemEvents := map[store.ItemRef][]store.Event{}
	for _, ev := range records.Events {
		itemEvents[*ev.Item] = append(itemEvents[*ev.Item], ev)
	}
	itemSessions := map[store.ItemRef][]store.SessionRecord{}
	workerSessions := map[string][]store.SessionRecord{}
	for _, s := range records.Sessions {
		s = asOf(s, until)
		itemSessions[s.Item] = append(itemSessions[s.Item], s)
		workerSessions[s.Worker] = append(workerSessions[s.Worker], s)
		// The totals are those of the items; a task counts for its worker only.
		if s.Item.Kind != store.KindIssue {
			continue
		}
		if s.Expired {
			out.Totals.LeaseLosses++
		}
		if s.LeasedAt.Before(since) {
			continue
		}
		out.Totals.Sessions[s.Role]++
		if s.ReleasedAt != nil {
			out.Totals.Cost.add(s)
		}
		if s.Role == flow.RoleRepair {
			out.Totals.Repairs.Sessions++
			if s.ReleasedAt != nil {
				out.Totals.Repairs.Cost.add(s)
			}
		}
		if s.Outcome == "cancelled" {
			out.Totals.Stopped++
		}
	}

	waits := newWaitLog(records.JobWaits, records.WaitGaps)
	var leads, firstWaits, deliveries []time.Duration
	mergedConflicts := 0
	for ref, evs := range itemEvents {
		item, err := buildItem(ref, evs, itemSessions[ref], records.Jobs[ref], waits, period)
		if err != nil {
			return Report{}, err
		}
		if item.AcceptedAt == nil {
			// An issue no flow ever had.
			continue
		}
		out.Totals.DoubleTakes += overlaps(itemSessions[ref], until)
		out.Totals.Conflicts += item.Conflicts
		out.Totals.Handovers += item.handovers
		out.Totals.Repairs.GaveBack += item.gaveBack
		if item.takenBack {
			out.Totals.Reverted++
		}
		if (item.Outcome == Merged || item.Outcome == MergedByHand) && item.inPeriod {
			mergedConflicts += item.Conflicts
		}
		switch {
		case item.Outcome == Reverted:
		case item.Outcome == HandedOver:
			out.Totals.HandedOver++
		case item.Outcome == Closed:
			out.Totals.Closed++
		case item.Outcome == Open:
			out.Totals.Open++
		case !item.inPeriod:
			// Merged before the period: only its last session or a late event
			// is in it.
		case item.Outcome == MergedByHand:
			out.Totals.MergedByHand++
		default:
			out.Totals.Merged++
			if len(item.AllowedPaths) > 0 {
				out.Totals.MergedByPermission++
			}
			leads = append(leads, time.Duration(*item.Lead))
			if item.WaitedForStart != nil {
				firstWaits = append(firstWaits, time.Duration(*item.WaitedForStart))
				deliveries = append(deliveries, time.Duration(*item.StartToMerged))
			}
		}
		out.Items = append(out.Items, item)
	}
	slices.SortFunc(out.Items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
	})
	if out.Defects, err = buildDefects(records, period, out.Items); err != nil {
		return Report{}, err
	}
	if out.Tasks, err = buildTasks(records.TaskEvents, itemSessions, period); err != nil {
		return Report{}, err
	}
	if out.Releases, err = buildReleases(records, period); err != nil {
		return Report{}, err
	}
	out.ReleaseFigures = releaseFigures(out.Releases)
	if out.ConflictFiles, err = buildConflictFiles(records.Conflicts); err != nil {
		return Report{}, err
	}
	if out.Findings, err = buildFindings(records.Reviews, period, out.Items); err != nil {
		return Report{}, err
	}
	out.Totals.MedianLead = median(leads)
	out.Totals.MedianWait, out.Totals.MedianDelivery = median(firstWaits), median(deliveries)
	out.Totals.P85Lead, out.Totals.P85Wait, out.Totals.P85Delivery = p85(leads), p85(firstWaits), p85(deliveries)
	out.Totals.addParts(out.Items)
	if n := out.Totals.Merged + out.Totals.MergedByHand; n > 0 {
		per := float64(mergedConflicts) / float64(n)
		out.Totals.ConflictsPerMerged = &per
	}

	slots := map[string]int{}
	for _, w := range records.Workers {
		slots[w.Worker] = w.Slots
	}
	for _, name := range slices.Sorted(maps.Keys(workerSessions)) {
		out.Workers = append(out.Workers, buildWorker(name, slots[name], workerSessions[name], period))
	}
	out.Rates = rates(out)
	return out, nil
}

// asOf is the session as it was at the end of a period: one that ended later
// ran in it.
func asOf(s store.SessionRecord, until time.Time) store.SessionRecord {
	if s.ReleasedAt != nil && !s.ReleasedAt.Before(until) {
		s.ReleasedAt, s.Expired, s.Outcome, s.Usage = nil, false, "", nil
	}
	return s
}

// buildBases follows the base of each repository from red to green, in order.
func buildBases(evs []store.Event, period span) ([]Base, error) {
	since := map[string]time.Time{}
	bases := map[string]*Base{}
	// red counts the time from, to as far as it is in the period.
	red := func(repo string, from, to time.Time) *Base {
		c := span{from, to}.clip(period)
		if c.length() <= 0 {
			return nil
		}
		b := bases[repo]
		if b == nil {
			b = &Base{Repo: repo}
			bases[repo] = b
		}
		b.Times++
		b.Red += Seconds(c.length())
		return b
	}
	for _, ev := range evs {
		var p struct {
			Repo string `json:"repo"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		from, isRed := since[p.Repo]
		switch {
		case ev.Type == events.BaseRed && !isRed:
			since[p.Repo] = ev.Time.UTC()
		case ev.Type == events.BaseGreen && isRed:
			red(p.Repo, from, ev.Time.UTC())
			delete(since, p.Repo)
		}
	}
	for repo, from := range since {
		if b := red(repo, from, period.to); b != nil {
			b.RedAtEnd = true
		}
	}
	out := []Base{}
	for _, repo := range slices.Sorted(maps.Keys(bases)) {
		out = append(out, *bases[repo])
	}
	return out, nil
}

// buildFlaky lists the flaky checks seen in the period, with the fix sessions
// that ran between the failure of a head and its pass.
func buildFlaky(records store.Records, period span) ([]Flaky, error) {
	out := []Flaky{}
	index := map[[2]string]int{}
	// counted keeps a session from counting twice for a check.
	counted := map[[2]string]map[int64]bool{}
	for _, ev := range records.RepoEvents {
		if ev.Type != events.CheckFlaky || ev.Time.Before(period.from) {
			continue
		}
		var p events.FlakyCheck
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		key := [2]string{p.Repo, p.Check}
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key], counted[key] = i, map[int64]bool{}
			out = append(out, Flaky{Repo: p.Repo, Check: p.Check})
		}
		out[i].Commits = append(out[i].Commits, p.Commit)
		for _, s := range records.Sessions {
			if p.Item != 0 && s.Role == flow.RoleFix && s.Item == (store.ItemRef{Repo: p.Repo, Number: p.Item}) &&
				!s.LeasedAt.Before(p.FailedAt) && !s.LeasedAt.After(ev.Time) && !s.LeasedAt.Before(period.from) &&
				!counted[key][s.Lease] {
				counted[key][s.Lease] = true
				out[i].FixSessions++
			}
		}
	}
	slices.SortFunc(out, func(a, b Flaky) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Check, b.Check))
	})
	return out, nil
}

// buildItem follows the steps of an item through its events, in order.
func buildItem(ref store.ItemRef, evs []store.Event, sessions []store.SessionRecord,
	jobs []store.JobRecord, waits waitLog, period span) (Item, error) {
	item := Item{Repo: ref.Repo, Number: ref.Number, Outcome: Open, Step: flow.StepNew, Sessions: map[string]int{}}
	// alive are the spans of open before they are cut to the period.
	var open, alive []span
	var since *time.Time
	stop := func(at time.Time) {
		if since != nil {
			alive = append(alive, span{*since, at})
			open = append(open, span{*since, at}.clip(period))
			since = nil
		}
	}
	mergeDone, reverted := false, false
	for _, ev := range evs {
		at := ev.Time.UTC()
		in := !at.Before(period.from)
		var p struct {
			From     string `json:"from"`
			To       string `json:"to"`
			Reason   string `json:"reason"`
			Conflict bool   `json:"conflict"`
			// AllowedPaths are those of a merge, see flow.MergeOutcome.
			AllowedPaths []string    `json:"allowed_paths"`
			Action       flow.Action `json:"action"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return Item{}, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		merged := func() {
			stop(at)
			item.Step, item.MergedAt, item.inPeriod = flow.StepMerged, &at, in
		}
		switch ev.Type {
		case events.ItemReverted:
			// The item starts anew; MergedAt stays for the faults of the merge.
			stop(at)
			item.Step, item.inPeriod, mergeDone, reverted, item.AllowedPaths = flow.StepNew, false, false, true, nil
			item.takenBack = item.takenBack || in
		case events.ItemAccepted:
			if reverted {
				item.AcceptedAt, item.MergedAt, reverted = nil, nil, false
			}
			if item.AcceptedAt == nil {
				item.AcceptedAt, since = &at, &at
			}
		case flow.EventStepChanged:
			if item.Step == flow.StepMerged && (p.From != flow.StepClosed || p.To == flow.StepMerged) {
				// v3 follows a merge by hand with a step change of its own.
				continue
			}
			switch p.To {
			case flow.StepMerged:
				merged()
				continue
			case flow.StepHandover:
				stop(at)
				if in {
					item.handovers++
					item.handedOverAt = append(item.handedOverAt, at)
				}
			case flow.StepClosed, flow.StepDone:
				stop(at)
			default:
				if since == nil {
					since = &at
				}
				if in && p.From == flow.StepRepair {
					item.gaveBack++
				}
			}
			item.Step = p.To
		case events.PullMerged:
			// The flows before default v3 leave a handed-over item where it is
			// when a person merges its pull request.
			if item.Step == flow.StepHandover || item.Step == flow.StepClosed {
				merged()
			}
		case flow.EventMergeDone:
			mergeDone, item.AllowedPaths = true, p.AllowedPaths
		case flow.EventMergeRefused:
			if in && p.Reason == flow.RefusedConflict {
				item.Conflicts++
			}
		case flow.EventPullRead:
			if in && p.Conflict {
				item.Conflicts++
			}
		case trackerWrite:
			if p.Action.Kind == flow.ActionHandover {
				item.Reason = p.Action.Reason
				if in {
					item.reasons = append(item.reasons, p.Action.Reason)
					// A handover from before there were codes has none.
					item.codes = append(item.codes, cmp.Or(p.Action.Code, unknown))
				}
			}
		}
	}
	stop(period.to)
	switch item.Step {
	case flow.StepMerged:
		item.Outcome = Merged
		if !mergeDone {
			item.Outcome = MergedByHand
		}
		if item.AcceptedAt != nil {
			lead := Seconds(item.MergedAt.Sub(*item.AcceptedAt))
			item.Lead = &lead
			if item.Outcome == Merged {
				item.WaitedForStart, item.StartToMerged = split(*item.AcceptedAt, *item.MergedAt, starts(jobs))
				if item.WaitedForStart != nil && item.inPeriod {
					item.Parts = parts(*item.AcceptedAt, *item.MergedAt, *item.WaitedForStart, jobs, alive, waits)
				}
			}
		}
	case flow.StepHandover:
		item.Outcome = HandedOver
	case flow.StepClosed, flow.StepDone:
		// A report that is answered closes its issue.
		item.Outcome = Closed
	}
	if reverted {
		item.Outcome = Reverted
	}

	var working []span
	for _, s := range sessions {
		for _, o := range open {
			working = append(working, spanOf(s, period.to).clip(o))
		}
		if s.Expired {
			item.leaseLosses++
		}
		if s.LeasedAt.Before(period.from) {
			continue
		}
		item.Sessions[s.Role]++
		if s.Role == flow.RoleReview && s.Outcome == "succeeded" {
			item.ReviewRounds++
		}
		if s.ReleasedAt != nil {
			item.Cost.add(s)
		}
	}
	var total time.Duration
	for _, o := range open {
		total += o.length()
	}
	item.Working = Seconds(union(working))
	item.Waiting = Seconds(total) - item.Working
	item.open, item.working = open, working
	return item, nil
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

// spanOf is the time of a session; a live one lasts to the end of the period.
func spanOf(s store.SessionRecord, end time.Time) span {
	if s.ReleasedAt != nil {
		end = *s.ReleasedAt
	}
	return span{s.LeasedAt, end}
}

func overlaps(sessions []store.SessionRecord, end time.Time) int {
	n := 0
	for i, a := range sessions {
		for _, b := range sessions[i+1:] {
			if spanOf(a, end).clip(spanOf(b, end)).length() > 0 {
				n++
			}
		}
	}
	return n
}

func buildWorker(name string, slots int, sessions []store.SessionRecord, period span) Worker {
	w := Worker{Worker: name, Slots: slots}
	var spans []span
	for _, s := range sessions {
		if !s.LeasedAt.Before(period.from) {
			w.Sessions++
		}
		c := spanOf(s, period.to).clip(period)
		spans = append(spans, c)
		w.Busy += Seconds(c.length())
	}
	first, last := spans[0].from, spans[0].to
	for _, s := range spans {
		if s.from.Before(first) {
			first = s.from
		}
		if s.to.After(last) {
			last = s.to
		}
		// The largest number of sessions at a time is reached when one starts.
		n := 0
		for _, o := range spans {
			if !o.from.After(s.from) && o.to.After(s.from) {
				n++
			}
		}
		w.Peak = max(w.Peak, n)
	}
	w.Active = Seconds(last.Sub(first))
	if w.Active > 0 {
		w.Average = float64(w.Busy) / float64(w.Active)
	}
	return w
}

func median(all []time.Duration) *Seconds { return percentile(all, 50) }

func p85(all []time.Duration) *Seconds { return percentile(all, 85) }

// percentile is the value below which percent of the sorted durations lie,
// between the two values around that place in proportion, so the 50th is the
// median. It sorts all, and is nil without one.
func percentile(all []time.Duration, percent int) *Seconds {
	if len(all) == 0 {
		return nil
	}
	slices.Sort(all)
	// The place is (len-1) * percent/100, in whole numbers and hundredths.
	place := (len(all) - 1) * percent
	low, part := place/100, place%100
	v := all[low]
	if part > 0 {
		v += (all[low+1] - v) * time.Duration(part) / 100
	}
	s := Seconds(v)
	return &s
}
