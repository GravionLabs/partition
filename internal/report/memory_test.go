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
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// theWorker is the one worker of a world.
const theWorker = "owner/mac"

// memory is the ledger of a world without a database. It builds store.Records
// of what the test says happened. A report gets what happened before the end of
// its period, as a log read then holds no more; bug issues and the events of
// their causes count over all time. Nothing is picked by the start
// of the period, a repository or a reader: that is for the store to decide, and
// tested with newStoreWorld.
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
}

type memoryJob struct {
	item   store.ItemRef
	record store.JobRecord
}

// newWorld is a world without a database.
func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{t: t, ctx: context.Background(), now: day, ledger: &memory{
		items: map[store.ItemRef]store.Item{}, runs: map[string]*store.ReplayDetail{},
		active: map[window][]store.ActiveItem{},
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
	records, err := m.records(until)
	if err != nil {
		return Report{}, err
	}
	return build(records, since, until, repo)
}

// records puts what the test said happened before until into the fields of
// store.Records.
func (m *memory) records(until time.Time) (store.Records, error) {
	out := store.Records{
		Jobs: map[store.ItemRef][]store.JobRecord{}, Flows: map[store.ItemRef]store.ItemFlow{},
		JobWaits: slices.Clone(m.waits),
		Workers:  []store.WorkerRecord{{Worker: theWorker, Slots: 2, User: "owner"}},
	}
	for ref, item := range m.items {
		if ref.Kind == store.KindIssue {
			out.Flows[ref] = store.ItemFlow{Name: item.FlowName, Version: item.FlowVersion}
		}
	}
	for _, s := range m.sessions {
		if s.LeasedAt.Before(until) {
			out.Sessions = append(out.Sessions, s)
		}
	}
	for _, j := range m.jobs {
		asked := j.record.CreatedAt
		if j.record.LeasedAt != nil {
			asked = *j.record.LeasedAt
		}
		if j.item.Kind == store.KindIssue && asked.Before(until) {
			out.Jobs[j.item] = append(out.Jobs[j.item], j.record)
		}
	}
	causes := map[store.ItemRef]bool{}
	releases := map[store.ItemRef][]store.Event{}
	for _, ev := range m.events {
		// A bug issue counts for the period its cause was merged in, also when
		// it is reported later.
		defect := ev.Type == store.EventDefectReported || ev.Type == store.EventDefectWithdrawn
		if !ev.Time.Before(until) && !defect {
			continue
		}
		if ev.Item == nil {
			if err := m.other(&out, causes, ev); err != nil {
				return out, err
			}
			continue
		}
		task := slices.Contains(taskTypes, ev.Type) && ev.Source == store.SourceDispatcher
		switch ev.Item.Kind {
		case store.KindIssue:
			if slices.Contains(eventTypes, ev.Type) {
				out.Events = append(out.Events, ev)
			}
			if err := m.result(&out, ev); err != nil {
				return out, err
			}
		case store.KindTask:
			if task {
				out.TaskEvents = append(out.TaskEvents, ev)
			}
		case store.KindRelease:
			if task {
				releases[*ev.Item] = append(releases[*ev.Item], ev)
			}
		}
	}
	// The events of a cause are those of all time.
	for _, ev := range m.events {
		if ev.Item != nil && ev.Item.Kind == store.KindIssue && slices.Contains(eventTypes, ev.Type) && causes[*ev.Item] {
			out.CauseEvents = append(out.CauseEvents, ev)
		}
	}
	for ref, evs := range releases {
		out.Releases = append(out.Releases, store.ReleaseRecord{Ref: ref, State: m.items[ref].State, Events: evs})
	}
	slices.SortFunc(out.Releases, func(a, b store.ReleaseRecord) int {
		return cmp.Or(strings.Compare(a.Ref.Repo, b.Ref.Repo), cmp.Compare(a.Ref.Number, b.Ref.Number))
	})
	return out, nil
}

// other sorts an event of no item, and notes the item a bug issue names.
func (m *memory) other(out *store.Records, causes map[store.ItemRef]bool, ev store.Event) error {
	switch ev.Type {
	case events.BaseRed, events.BaseGreen, events.CheckFlaky, events.RedRepairReleased, events.RedRepairWithdrawn,
		events.TrainCreated, events.TrainPassed, events.TrainFailed:
		out.RepoEvents = append(out.RepoEvents, ev)
	case store.EventIdleStarted, store.EventIdleEnded:
		out.Idle = append(out.Idle, ev)
	case store.EventGitHubCalls:
		out.Calls = append(out.Calls, ev)
	case store.EventDefectReported, store.EventDefectWithdrawn:
		out.Defects = append(out.Defects, ev)
		var p events.Defect
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return err
		}
		if p.Item != 0 {
			causes[store.ItemRef{Repo: p.Repo, Number: p.Item}] = true
		}
	}
	return nil
}

// result adds an event of an issue to the reviews and the conflicts when it is
// one of them.
func (m *memory) result(out *store.Records, ev store.Event) error {
	if slices.Contains(reviewQuery.PullTypes, ev.Type) {
		out.Reviews = append(out.Reviews, store.ReviewEvent{Event: ev})
	}
	if ev.Type != store.EventJobResult {
		return nil
	}
	var p struct {
		Job     int64            `json:"job"`
		Outcome protocol.Outcome `json:"outcome"`
		Result  map[string]any   `json:"result"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return err
	}
	if _, ok := p.Result["conflict_files"]; ok {
		out.Conflicts = append(out.Conflicts, ev)
	}
	role := m.jobs[p.Job-1].record.Role
	if p.Outcome == protocol.OutcomeSucceeded && (role == flow.RoleReview || role == flow.RoleImplement) {
		out.Reviews = append(out.Reviews, store.ReviewEvent{Event: ev, Role: role})
	}
	return nil
}

func (m *memory) compared(since, until, otherSince, otherUntil time.Time) (Comparison, error) {
	read := func(since, until time.Time) (Report, error) { return m.read(since, until, "") }
	return compare(read, since, until, otherSince, otherUntil, "")
}

func (m *memory) effectOf(q EffectQuery) (Effect, error) {
	records, err := m.records(q.After.Add(q.Span))
	if err != nil {
		return Effect{}, err
	}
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
	records, err := m.records(periodEnd(since, until, now))
	if err != nil {
		return nil, err
	}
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
		records, err := m.records(now.Add(time.Microsecond))
		if err != nil {
			return Report{}, err
		}
		return reportOfRun(records, run, now.Add(time.Microsecond))
	}
	return compareReplays(find, report, name, other, by)
}
