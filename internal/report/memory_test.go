package report

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// theWorker is the one worker of a world.
const theWorker = "owner/mac"

// memory is the ledger of a world without a database. It builds store.Records
// of what the test says and copies no condition of the queries of the store.
// Of what is said, it keeps the events the report asks the store for
// (eventTypes, taskTypes, repoTypes, reviewQuery):
//   - An event of an item is in Events, TaskEvents or Releases by the kind of
//     the item. Reviews, Conflicts, RepoEvents and the causes of bug issues are
//     what the test says, and a bug issue is in Defects when it says so.
//   - A period has all of these, unless the test says where it ends
//     (periodEndsHere). Defects and CauseEvents are over all time.
type memory struct {
	events []store.Event
	items  map[store.ItemRef]store.Item
	jobs   []*memoryJob
	// sessions are the leases; the id of one is its place, from 1.
	sessions []store.SessionRecord
	waits    []store.JobWaiting
	runs     map[string]*store.ReplayDetail
	// active are the items the test says were active in a window of time, for
	// the figures of complexity.
	active map[window][]store.ActiveItem

	// The records the test said are of these lists.
	reviews    []store.ReviewEvent
	conflicts  []store.Event
	repoEvents []store.Event
	defects    []store.Event
	causes     map[store.ItemRef]bool
	// ends are the periods the test said the end of, by that end.
	ends map[time.Time]said
}

// said is how much of each list a period has.
type said struct{ events, sessions, jobs, reviews, conflicts, repoEvents int }

type memoryJob struct {
	item   store.ItemRef
	record store.JobRecord
}

// newWorld is a world without a database.
func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{t: t, ctx: context.Background(), now: day, ledger: &memory{
		items: map[store.ItemRef]store.Item{}, runs: map[string]*store.ReplayDetail{},
		active: map[window][]store.ActiveItem{}, causes: map[store.ItemRef]bool{}, ends: map[time.Time]said{},
	}}
}

func (m *memory) appendEvent(at time.Time, ev store.NewEvent) (int64, error) {
	position := int64(len(m.events) + 1)
	m.events = append(m.events, store.Event{
		Position: position, Source: ev.Source, Key: ev.Key, Type: ev.Type, Item: ev.Item, Payload: ev.Payload, Time: at,
	})
	return position, nil
}

func (m *memory) putItem(item store.Item) error {
	m.items[item.Ref] = item
	return nil
}

func (m *memory) enqueue(at time.Time, spec store.JobSpec) error {
	m.jobs = append(m.jobs, &memoryJob{item: spec.Item, record: store.JobRecord{
		ID: int64(len(m.jobs) + 1), Role: spec.Session.Role, CreatedAt: at,
	}})
	return nil
}

// claim leases the job that waits longest.
func (m *memory) claim(at time.Time) (*store.ClaimedJob, error) {
	for _, j := range m.jobs {
		if j.record.LeasedAt != nil || j.record.FinalizedAt != nil {
			continue
		}
		j.record.LeasedAt = &at
		lease := int64(len(m.sessions) + 1)
		m.sessions = append(m.sessions, store.SessionRecord{
			Lease: lease, Job: j.record.ID, Item: j.item, Worker: theWorker, Role: j.record.Role, Tier: "standard", LeasedAt: at,
		})
		return &store.ClaimedJob{LeaseRef: store.LeaseRef{LeaseID: lease}}, nil
	}
	return nil, nil
}

// heartbeat does nothing: a lease in memory is lost by expire only.
func (m *memory) heartbeat(time.Time, store.LeaseRef) error { return nil }

// release ends a lease and its job.
func (m *memory) release(at time.Time, s *store.SessionRecord) {
	s.ReleasedAt = &at
	j := m.jobs[s.Job-1]
	j.record.ReleasedAt, j.record.FinalizedAt = &at, &at
}

// outcome appends the event of a result, as the dispatcher does.
func (m *memory) outcome(at time.Time, typ string, s *store.SessionRecord, c store.Completion) error {
	s.Outcome, s.Usage = c.Outcome, c.Usage
	fields := map[string]any{"job": s.Job, "lease": s.Lease, "outcome": c.Outcome, "result": c.Result, "summary": c.Summary}
	if c.Usage != nil {
		fields["usage"] = c.Usage
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	item := s.Item
	_, err = m.appendEvent(at, store.NewEvent{
		Source: store.SourceDispatcher, Key: fmt.Sprintf("%s/%d", typ, s.Lease), Type: typ, Item: &item, Payload: payload,
	})
	return err
}

// complete takes the result of a live lease; that of a lost one is refused.
func (m *memory) complete(at time.Time, ref store.LeaseRef, c store.Completion) error {
	s := &m.sessions[ref.LeaseID-1]
	if s.ReleasedAt != nil {
		if err := m.outcome(at, store.EventJobResultRefused, s, c); err != nil {
			return err
		}
		return store.ErrLeaseLost
	}
	m.release(at, s)
	return m.outcome(at, store.EventJobResult, s, c)
}

// expire loses every live lease.
func (m *memory) expire(at time.Time) error {
	for i := range m.sessions {
		s := &m.sessions[i]
		if s.ReleasedAt != nil {
			continue
		}
		m.release(at, s)
		s.Expired = true
		item := s.Item
		if _, err := m.appendEvent(at, store.NewEvent{
			Source: store.SourceDispatcher, Key: fmt.Sprintf("lease_lost/%d", s.Lease), Type: store.EventJobLeaseLost,
			Item: &item, Payload: []byte(`{}`),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (m *memory) dropJob(at time.Time, item store.ItemRef) error {
	for _, j := range m.jobs {
		if j.item == item && j.record.LeasedAt == nil {
			j.record.FinalizedAt = &at
		}
	}
	return nil
}

func (m *memory) appendWait(wait store.JobWaiting) error {
	m.waits = append(m.waits, wait)
	return nil
}

func (m *memory) lastJob() (int64, error) {
	if len(m.jobs) == 0 {
		return 0, errors.New("no job")
	}
	return m.jobs[len(m.jobs)-1].record.ID, nil
}

func (m *memory) read(since, until time.Time, repo string) (Report, error) {
	if err := checkPeriod(since, until); err != nil {
		return Report{}, err
	}
	return build(m.records(until), since, until, repo)
}

// periodEndsHere says that a period to minute n has what was said before this
// call, and nothing said after it. The store picks by itself.
func (w *world) periodEndsHere(n int) {
	if m, ok := w.ledger.(*memory); ok {
		m.ends[minute(n)] = m.all()
	}
}

// inReviews says that the last event is in Records.Reviews, with the role of the
// session of a result and none for another event.
func (w *world) inReviews(role string) {
	if m, ok := w.ledger.(*memory); ok {
		m.reviews = append(m.reviews, store.ReviewEvent{Event: m.last(), Role: role})
	}
}

// inConflicts says that the last event is in Records.Conflicts.
func (w *world) inConflicts() {
	if m, ok := w.ledger.(*memory); ok {
		m.conflicts = append(m.conflicts, m.last())
	}
}

// inRepoEvents says that the last event is in Records.RepoEvents.
func (w *world) inRepoEvents() {
	if m, ok := w.ledger.(*memory); ok {
		m.repoEvents = append(m.repoEvents, m.last())
	}
}

// inDefects says that the last event is in Records.Defects.
func (w *world) inDefects() {
	if m, ok := w.ledger.(*memory); ok {
		m.defects = append(m.defects, m.last())
	}
}

// causesOfDefects says that the events of these items are in
// Records.CauseEvents.
func (w *world) causesOfDefects(items ...store.ItemRef) {
	if m, ok := w.ledger.(*memory); ok {
		for _, item := range items {
			m.causes[item] = true
		}
	}
}

func (m *memory) last() store.Event { return m.events[len(m.events)-1] }

func (m *memory) all() said {
	return said{
		events: len(m.events), sessions: len(m.sessions), jobs: len(m.jobs),
		reviews: len(m.reviews), conflicts: len(m.conflicts), repoEvents: len(m.repoEvents),
	}
}

// records puts what the test said of a period to until into the fields of
// store.Records.
func (m *memory) records(until time.Time) store.Records {
	has, ok := m.ends[until]
	if !ok {
		has = m.all()
	}
	out := store.Records{
		Jobs: map[store.ItemRef][]store.JobRecord{}, Flows: map[store.ItemRef]store.ItemFlow{},
		Sessions: slices.Clone(m.sessions[:has.sessions]),
		Reviews:  askedReviews(m.reviews[:has.reviews]), Conflicts: slices.Clone(m.conflicts[:has.conflicts]),
		RepoEvents: askedRepoEvents(m.repoEvents[:has.repoEvents]), Defects: slices.Clone(m.defects),
		JobWaits: slices.Clone(m.waits),
		Workers:  []store.WorkerRecord{{Worker: theWorker, Slots: 2, User: "owner"}},
	}
	for ref, item := range m.items {
		if ref.Kind == store.KindIssue {
			out.Flows[ref] = store.ItemFlow{Name: item.FlowName, Version: item.FlowVersion, Policy: item.Policy}
		}
	}
	for _, j := range m.jobs[:has.jobs] {
		if j.item.Kind == store.KindIssue {
			out.Jobs[j.item] = append(out.Jobs[j.item], j.record)
		}
	}
	releases := map[store.ItemRef][]store.Event{}
	for _, ev := range m.events[:has.events] {
		if ev.Item == nil {
			continue
		}
		switch {
		case ev.Item.Kind == store.KindIssue && slices.Contains(eventTypes, ev.Type):
			out.Events = append(out.Events, ev)
		case ev.Item.Kind == store.KindTask && slices.Contains(taskTypes, ev.Type):
			out.TaskEvents = append(out.TaskEvents, ev)
		case ev.Item.Kind == store.KindRelease && slices.Contains(taskTypes, ev.Type):
			releases[*ev.Item] = append(releases[*ev.Item], ev)
		}
	}
	for _, ev := range m.events {
		if ev.Item != nil && ev.Item.Kind == store.KindIssue && m.causes[*ev.Item] && slices.Contains(eventTypes, ev.Type) {
			out.CauseEvents = append(out.CauseEvents, ev)
		}
	}
	for ref, evs := range releases {
		out.Releases = append(out.Releases, store.ReleaseRecord{Ref: ref, State: m.items[ref].State, Events: evs})
	}
	slices.SortFunc(out.Releases, func(a, b store.ReleaseRecord) int {
		return cmp.Or(strings.Compare(a.Ref.Repo, b.Ref.Repo), cmp.Compare(a.Ref.Number, b.Ref.Number))
	})
	return out
}

// askedReviews are the reviews of a type or, for the result of a session, of a
// role that reviewQuery names.
func askedReviews(said []store.ReviewEvent) []store.ReviewEvent {
	var out []store.ReviewEvent
	for _, r := range said {
		asked := slices.Contains(reviewQuery.PullTypes, r.Type)
		if r.Type == store.EventJobResult {
			asked = r.Role == reviewQuery.Review || r.Role == reviewQuery.Implement
		}
		if asked {
			out = append(out, r)
		}
	}
	return out
}

// askedRepoEvents leaves out the events of GitHub of a type repoTypes does not
// name. Which events of the dispatcher are read is for the store to decide.
func askedRepoEvents(said []store.Event) []store.Event {
	var out []store.Event
	for _, ev := range said {
		if ev.Source != events.SourceGitHub || slices.Contains(repoTypes, ev.Type) {
			out = append(out, ev)
		}
	}
	return out
}

func (m *memory) compared(since, until, otherSince, otherUntil time.Time) (Comparison, error) {
	read := func(since, until time.Time) (Report, error) { return m.read(since, until, "") }
	return compare(read, since, until, otherSince, otherUntil, "")
}

func (m *memory) effectOf(q EffectQuery) (Effect, error) {
	records := m.records(q.After.Add(q.Span))
	results := func(time.Time) ([]store.ConflictResult, error) {
		var out []store.ConflictResult
		for _, ev := range records.Conflicts {
			var p struct {
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return nil, err
			}
			out = append(out, store.ConflictResult{Result: p.Result, Time: ev.Time})
		}
		return out, nil
	}
	return effect(q, m.compared, results)
}

// window is from a time to another one, in seconds since 1970.
type window struct{ since, until int64 }

// wereActive says which items were active from a time to another one.
func (w *world) wereActive(since, until time.Time, items ...store.ActiveItem) {
	w.ledger.(*memory).active[window{since.Unix(), until.Unix()}] = items
}

// activeItems are those the test said of exactly this window.
func (m *memory) activeItems(since, until time.Time) ([]store.ActiveItem, error) {
	items, ok := m.active[window{since.Unix(), until.Unix()}]
	if !ok {
		return nil, fmt.Errorf("the test says nothing of the items active from %s to %s", since, until)
	}
	return items, nil
}

// compareWorlds compares a period with a later one, each with the records of a
// world of its own: the test says which records each period has.
func compareWorlds(before, after *world, from, to, otherFrom, otherTo int) Comparison {
	before.t.Helper()
	read := func(since, until time.Time) (Report, error) {
		if since.Equal(minute(from)) {
			return before.read(since, until, "")
		}
		return after.read(since, until, "")
	}
	c, err := compare(read, minute(from), minute(to), minute(otherFrom), minute(otherTo), "")
	before.must(err)
	return c
}

func (m *memory) complexity(r *Report) error {
	read := func(since, until time.Time) (Report, error) { return m.read(since, until, r.Repo) }
	return r.addComplexity(read, m.activeItems)
}

func (m *memory) comparedComplexity(c *Comparison) error { return c.addComplexity(m.activeItems) }

// period is what the figures of a period are built from for a reader of
// everything, who sees every item the test stored.
func (m *memory) period(reader store.Reader, since, until, now time.Time, repo string) (*Period, error) {
	if !reader.All {
		return nil, errors.New("what a reader sees is for the store to decide")
	}
	records := m.records(periodEnd(since, until, now))
	visible := map[store.ItemRef]bool{}
	for ref := range m.items {
		visible[ref] = true
	}
	return &Period{
		records: records, visible: visible, reader: reader, repo: repo, since: since, end: periodEnd(since, until, now), ReadAt: now,
	}, nil
}

func (m *memory) totals(reader store.Reader, since, until time.Time, repo string) (Totals, error) {
	p, err := m.period(reader, since, until, until, repo)
	if err != nil {
		return Totals{}, err
	}
	return p.Totals()
}

func (m *memory) trendsOf(reader store.Reader, since, until, now time.Time, location *time.Location,
	repo string) (Trends, error) {
	p, err := m.period(reader, since, until, now, repo)
	if err != nil {
		return Trends{}, err
	}
	return p.Trends(location)
}

func (m *memory) startReplay(run store.ReplayRun, items []store.ReplayItem) error {
	run.State = store.ReplayRunning
	m.runs[run.Name] = &store.ReplayDetail{
		ReplayStatus: store.ReplayStatus{ReplayRun: run}, Items: items,
	}
	return nil
}

func (m *memory) stopReplay(name, reason string) error {
	m.runs[name].State, m.runs[name].Reason = store.ReplayStopped, reason
	return nil
}

// finishReplay ends a run whose issues all are on a last step.
func (m *memory) finishReplay(name string) error {
	run := m.runs[name]
	run.State, run.Reason = store.ReplayDone, "every issue ended"
	return nil
}

func (m *memory) replaysAt(now time.Time, name, other, by string) (ReplayComparison, error) {
	find := func(name string) (store.ReplayDetail, error) {
		run, ok := m.runs[name]
		if !ok {
			return store.ReplayDetail{}, store.ErrNotFound
		}
		out := *run
		out.Items = slices.Clone(run.Items)
		for i := range out.Items {
			out.Items[i].Outcome = m.items[store.ItemRef{Repo: out.Repo, Number: out.Items[i].Issue}].Step
		}
		return out, nil
	}
	report := func(run store.ReplayDetail) (Report, error) {
		return reportOfRun(m.records(now.Add(time.Microsecond)), run, now.Add(time.Microsecond))
	}
	return compareReplays(find, report, name, other, by)
}
