package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// scheduleStores is what refine runs, rhythms, patterns, the proposals, the
// merges and the merge trains need of a store together.
type scheduleStores interface {
	refineScheduleStore
	rhythmStore
	patternStore
	proposalStore
	entryStore
	findingStore
	checkStore
	measureStore
	flakyStore
	baseMoveStore
	mergeOrderStore
	mergerStore
	trainStore
}

// memoryStore is the fake of the store for them. As in the store, most of
// what it answers comes from its log. The tests in schedulestores_test.go hold
// it to the store. It leaves out replay runs and sessions without a known cost.
type memoryStore struct {
	t     *testing.T
	clock *fakeClock
	log   []store.Event
	// granted are the repositories as users were granted them.
	granted  []string
	settings []store.Setting
	tasks    []*memoryTask
	spent    []memoryCost
	// items are the states of items; leases are the roles of the sessions, by
	// the lease that the end of one names.
	items  map[store.ItemRef]store.Item
	leases map[int64]string
	// trains are the stored merge trains, see mergestore_test.go.
	trains []store.TrainRow
	// requests are those of the started tasks, refuse is why none starts.
	requests []TaskRequest
	refuse   error
}

type memoryTask struct {
	store.FlowTask
	kind string
}

type memoryCost struct {
	item store.ItemRef
	at   time.Time
	usd  float64
}

var _ scheduleStores = (*memoryStore)(nil)

func newMemoryStore(t *testing.T) *memoryStore {
	return &memoryStore{t: t, clock: &fakeClock{now: start}, granted: []string{repo, otherRepo},
		items: map[store.ItemRef]store.Item{}, leases: map[int64]string{}}
}

func (m *memoryStore) AppendEvent(_ context.Context, ev store.NewEvent) (int64, bool, error) {
	if ev.Source == "" || ev.Key == "" || ev.Type == "" {
		return 0, false, errors.New("an event needs a source, a key and a type")
	}
	if i := slices.IndexFunc(m.log, func(e store.Event) bool { return e.Source == ev.Source && e.Key == ev.Key }); i >= 0 {
		return m.log[i].Position, true, nil
	}
	position := int64(len(m.log) + 1)
	m.log = append(m.log, store.Event{Position: position, Source: ev.Source, Key: ev.Key, Type: ev.Type, Item: ev.Item,
		Payload: ev.Payload, Time: m.clock.Now()})
	return position, false, nil
}

func (m *memoryStore) where(match func(store.Event) bool) []store.Event {
	var out []store.Event
	for _, ev := range m.log {
		if match(ev) {
			out = append(out, ev)
		}
	}
	return out
}

func (m *memoryStore) RepoEventsSince(_ context.Context, source, typ string, since time.Time) ([]store.Event, error) {
	return m.where(func(ev store.Event) bool {
		return ev.Source == source && ev.Type == typ && ev.Item == nil && !ev.Time.Before(since)
	}), nil
}

// ofItems are the events of the dispatcher of the items of a kind of a
// repository.
func (m *memoryStore) ofItems(repo string, kind store.Kind, since time.Time, types ...string) []store.Event {
	return m.where(func(ev store.Event) bool {
		return ev.Source == store.SourceDispatcher && slices.Contains(types, ev.Type) && !ev.Time.Before(since) &&
			ev.Item != nil && ev.Item.Kind == kind && strings.EqualFold(ev.Item.Repo, repo)
	})
}

func (m *memoryStore) TaskEventsSince(_ context.Context, repo, typ string, since time.Time) ([]store.Event, error) {
	return m.ofItems(repo, store.KindTask, since, typ), nil
}

func (m *memoryStore) EventByKey(_ context.Context, source, key string) (*store.Event, error) {
	if found := m.where(func(ev store.Event) bool { return ev.Source == source && ev.Key == key }); len(found) > 0 {
		return &found[0], nil
	}
	return nil, nil
}

func (m *memoryStore) GetItem(_ context.Context, ref store.ItemRef) (store.Item, error) {
	item, ok := m.items[ref]
	if !ok {
		return store.Item{}, fmt.Errorf("item %s: %w", ref, store.ErrNotFound)
	}
	return item, nil
}

func (m *memoryStore) EvidenceAt(_ context.Context, positions []int64) ([]store.Evidence, error) {
	var out []store.Evidence
	for _, ev := range m.where(func(ev store.Event) bool { return slices.Contains(positions, ev.Position) }) {
		e := store.Evidence{Position: ev.Position, Source: ev.Source, Key: ev.Key, Type: ev.Type, Item: ev.Item, Time: ev.Time, Payload: ev.Payload}
		if ev.Item != nil {
			e.Flow = m.items[*ev.Item].FlowName
			e.Role = m.lastRole(*ev.Item, ev.Position)
		}
		out = append(out, e)
	}
	return out, nil
}

// lastRole is the role of the last session of an item that ended up to a
// position.
func (m *memoryStore) lastRole(item store.ItemRef, position int64) string {
	for _, ev := range slices.Backward(m.log) {
		var p struct {
			Lease int64 `json:"lease"`
		}
		if ev.Position > position || ev.Source != store.SourceDispatcher || ev.Item == nil || *ev.Item != item ||
			ev.Type != store.EventJobResult && ev.Type != store.EventJobLeaseLost {
			continue
		}
		if m.read(ev, &p); m.leases[p.Lease] != "" {
			return m.leases[p.Lease]
		}
	}
	return ""
}

func (m *memoryStore) OpenProposalRepos(_ context.Context, written, state string) ([]string, error) {
	type issue struct {
		repo   string
		number int
	}
	open := map[issue]string{}
	for _, ev := range m.log {
		var p proposalRecord
		if ev.Source != store.SourceDispatcher || ev.Item != nil || ev.Type != written && ev.Type != state {
			continue
		}
		m.read(ev, &p)
		of := issue{strings.ToLower(p.Repo), p.Issue}
		if delete(open, of); p.Open == nil || *p.Open {
			open[of] = p.Repo
		}
	}
	names := map[string]string{}
	for of, name := range open {
		if was, ok := names[of.repo]; !ok || name < was {
			names[of.repo] = name
		}
	}
	var out []string
	for _, repo := range slices.Sorted(maps.Keys(names)) {
		out = append(out, names[repo])
	}
	return out, nil
}

func (m *memoryStore) IssueEventsSince(_ context.Context, repo, typ string, since time.Time) ([]store.Event, error) {
	return m.ofItems(repo, store.KindIssue, since, typ), nil
}

func (m *memoryStore) EventsAfter(_ context.Context, item store.ItemRef, position int64) ([]store.Event, error) {
	return m.where(func(ev store.Event) bool { return ev.Item != nil && *ev.Item == item && ev.Position > position }), nil
}

func (m *memoryStore) ConflictResults(_ context.Context, repo string, since time.Time) ([]store.ConflictResult, error) {
	var out []store.ConflictResult
	for _, ev := range m.log {
		var p struct {
			Result map[string]json.RawMessage `json:"result"`
		}
		if ev.Source != store.SourceDispatcher || ev.Type != store.EventJobResult || ev.Item == nil ||
			!strings.EqualFold(ev.Item.Repo, repo) || ev.Time.Before(since) {
			continue
		}
		m.read(ev, &p)
		if _, ok := p.Result["conflict_files"]; ok {
			out = append(out, store.ConflictResult{Position: ev.Position, Item: *ev.Item, Time: ev.Time, Result: m.json(p.Result)})
		}
	}
	return out, nil
}

func (m *memoryStore) IssueSessionEnded(_ context.Context, repo string, since time.Time, findings bool) (bool, error) {
	return slices.ContainsFunc(m.ofItems(repo, store.KindIssue, since, store.EventJobResult, store.EventJobLeaseLost), func(ev store.Event) bool {
		var p struct {
			Result struct {
				Verdict  *string           `json:"verdict"`
				Findings []json.RawMessage `json:"findings"`
			} `json:"result"`
		}
		m.read(ev, &p)
		return !findings || ev.Type == store.EventJobResult && p.Result.Verdict != nil && len(p.Result.Findings) > 0
	}), nil
}

func (m *memoryStore) RepoSettingHistory(_ context.Context, repo, name string) ([]store.SettingValue, error) {
	var out []store.SettingValue
	for _, ev := range m.log {
		var p memorySetting
		if ev.Type != "setting.changed" {
			continue
		}
		if m.read(ev, &p); strings.EqualFold(p.Repo, repo) && p.Name == name {
			out = append(out, store.SettingValue{Value: p.New, At: ev.Time})
		}
	}
	return out, nil
}

func (m *memoryStore) Settings(context.Context) ([]store.Setting, error) { return m.settings, nil }

func (m *memoryStore) CanonicalRepo(_ context.Context, repo string) (string, error) {
	for _, granted := range m.granted {
		if strings.EqualFold(granted, repo) {
			return granted, nil
		}
	}
	return repo, nil
}

func (m *memoryStore) Pauses(context.Context) (store.Pauses, error) {
	last := map[string]store.Event{}
	for _, ev := range m.log {
		if ev.Type == store.EventPaused || ev.Type == store.EventUnpaused {
			var p store.Pause
			m.read(ev, &p)
			last[strings.ToLower(p.Repo)] = ev
		}
	}
	var out store.Pauses
	for _, ev := range last {
		if ev.Type == store.EventPaused {
			var p store.Pause
			m.read(ev, &p)
			p.Since = ev.Time
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b store.Pause) int { return strings.Compare(strings.ToLower(a.Repo), strings.ToLower(b.Repo)) })
	return out, nil
}

func (m *memoryStore) CostDay(context.Context) (*store.CostDay, error) {
	i := slices.IndexFunc(m.settings, func(s store.Setting) bool {
		return s.Scope == store.SettingScope{} && s.Name == store.SettingCostLimit
	})
	if i < 0 {
		return nil, nil
	}
	var limit struct {
		USD      float64 `json:"usd"`
		TimeZone string  `json:"time_zone"`
	}
	if err := json.Unmarshal(m.settings[i].Value, &limit); err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(limit.TimeZone)
	if err != nil {
		return nil, err
	}
	year, month, day := m.clock.Now().In(location).Date()
	out := &store.CostDay{Start: time.Date(year, month, day, 0, 0, 0, 0, location), LimitUSD: limit.USD}
	for _, c := range m.spent {
		if !c.at.Before(out.Start) && c.at.Before(out.Start.AddDate(0, 0, 1)) {
			out.SpentUSD += c.usd
		}
	}
	return out, nil
}

func (m *memoryStore) FlowTasks(_ context.Context, flowName, _, _ string) ([]store.FlowTask, error) {
	var out []store.FlowTask
	for _, t := range m.tasks {
		if t.kind == flowName {
			out = append(out, t.FlowTask)
		}
	}
	return out, nil
}

func (m *memoryStore) limits() limitReads {
	return limitReads{openProposals: m.openProposals, taskRuns: m.taskRuns}
}

func (m *memoryStore) taskRuns(_ context.Context, kind, repo string, since time.Time) ([]store.TaskRun, error) {
	var out []store.TaskRun
	for _, t := range slices.Backward(m.tasks) {
		if t.kind != kind || !strings.EqualFold(t.Ref.Repo, repo) {
			continue
		}
		run := store.TaskRun{Ref: t.Ref, Step: t.Step, Started: t.Started, Cause: t.Cause}
		for _, c := range m.spent {
			if c.item != t.Ref {
				continue
			}
			run.CostUSD += c.usd
			if !c.at.Before(since) {
				run.RecentUSD += c.usd
			}
		}
		out = append(out, run)
	}
	return out, nil
}

func (m *memoryStore) openProposals(_ context.Context, repo string) (int, error) {
	open, other := map[int]bool{}, map[int]bool{}
	for _, ev := range m.log {
		var p proposalRecord
		if ev.Item != nil || ev.Type != events.ProposalWritten && ev.Type != events.ProposalState {
			continue
		}
		if m.read(ev, &p); !strings.EqualFold(p.Repo, repo) {
			continue
		}
		open[p.Issue] = p.Open == nil || *p.Open
		if ev.Type == events.ProposalWritten && (strings.HasPrefix(p.Entry, "review-") || strings.HasPrefix(p.Entry, "breakdown-")) {
			other[p.Issue] = true
		}
	}
	n := 0
	for issue, is := range open {
		if is && !other[issue] {
			n++
		}
	}
	return n, nil
}

// startTask is StartTask without the policy and the limits of a kind: the same
// cause starts one task.
func (m *memoryStore) startTask(_ context.Context, request TaskRequest) (store.ItemRef, bool, error) {
	if m.refuse != nil {
		return store.ItemRef{}, false, m.refuse
	}
	for _, t := range m.tasks {
		if t.kind == request.Kind && t.Ref.Repo == request.Repo && t.Cause == request.Cause {
			return t.Ref, false, nil
		}
	}
	m.requests = append(m.requests, request)
	ref := store.ItemRef{Repo: request.Repo, Kind: store.KindTask, Number: len(m.tasks) + 1}
	m.tasks = append(m.tasks, &memoryTask{kind: request.Kind,
		FlowTask: store.FlowTask{Ref: ref, Step: flow.StepNew, Cause: request.Cause, Started: m.clock.Now()}})
	return ref, true, nil
}

// end ends the last task that runs at a step, after a session that cost usd.
func (m *memoryStore) end(step string, usd float64) store.ItemRef {
	m.t.Helper()
	for _, t := range slices.Backward(m.tasks) {
		if !taskEnded(t.Step) {
			t.Step, t.Changed = step, m.clock.Now()
			m.spent = append(m.spent, memoryCost{t.Ref, m.clock.Now(), usd})
			return t.Ref
		}
	}
	m.t.Fatal("no task runs")
	return store.ItemRef{}
}

// pause and unpause write the event of a pause; kind is empty for everything.
func (m *memoryStore) pause(repo, kind string) {
	m.write(store.SourceDispatcher, store.EventPaused, nil, store.Pause{Repo: repo, Kind: kind, Reason: "update", By: "alice"})
}

func (m *memoryStore) unpause(repo string) {
	m.write(store.SourceDispatcher, store.EventUnpaused, nil, store.Pause{Repo: repo, By: "alice"})
}

type memorySetting struct {
	Repo string          `json:"repo"`
	Name string          `json:"name"`
	New  json.RawMessage `json:"new"`
}

// set changes a setting; a nil value removes it.
func (m *memoryStore) set(scope store.SettingScope, name string, value json.RawMessage) {
	i := slices.IndexFunc(m.settings, func(s store.Setting) bool { return s.Scope == scope && s.Name == name })
	switch {
	case i >= 0 && string(m.settings[i].Value) == string(value), i < 0 && value == nil:
		return
	case value == nil:
		m.settings = slices.Delete(m.settings, i, i+1)
	case i >= 0:
		m.settings[i].Value = value
	default:
		m.settings = append(m.settings, store.Setting{Scope: scope, Name: name, Value: value})
	}
	m.write(store.SourceDispatcher, "setting.changed", nil, memorySetting{scope.Repo, name, value})
}

func (m *memoryStore) setDayLimit(usd float64) {
	m.t.Helper()
	value, err := store.CostLimitValue(usd, "")
	if err != nil {
		m.t.Fatal(err)
	}
	m.set(store.SettingScope{}, store.SettingCostLimit, value)
}

// write appends an event with a key of its own.
func (m *memoryStore) write(source, typ string, item *store.ItemRef, payload any) int64 {
	m.t.Helper()
	position, _, err := m.AppendEvent(context.Background(), store.NewEvent{
		Source: source, Key: typ + "/" + time.Duration(len(m.log)).String(), Type: typ, Item: item, Payload: m.json(payload)})
	if err != nil {
		m.t.Fatal(err)
	}
	return position
}

// session records that a session of an issue ended with a result.
func (m *memoryStore) session(item store.ItemRef, result map[string]any) int64 {
	m.t.Helper()
	return m.write(store.SourceDispatcher, store.EventJobResult, &item,
		map[string]any{"outcome": protocol.OutcomeSucceeded, "result": result})
}

func (m *memoryStore) events(typ string) []store.Event {
	return m.where(func(ev store.Event) bool { return ev.Type == typ })
}

func (m *memoryStore) read(ev store.Event, into any) {
	m.t.Helper()
	if err := json.Unmarshal(ev.Payload, into); err != nil {
		m.t.Fatalf("event %d: %v", ev.Position, err)
	}
}

func (m *memoryStore) json(value any) json.RawMessage {
	m.t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		m.t.Fatal(err)
	}
	return data
}

// to sets the clock.
func (m *memoryStore) to(at time.Time) { m.clock.Advance(at.Sub(m.clock.Now())) }
