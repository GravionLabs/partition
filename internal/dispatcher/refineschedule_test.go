package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// scheduleEnv is a reaction loop whose repository is a setting of the store, so
// that the log says since when a key holds. The clock starts at 10:00 UTC.
type scheduleEnv struct {
	*reactEnv
	repos  *StoredRepositories
	source issues
	labels int64
}

func newScheduleEnv(t *testing.T, edit func(*config.Repo), source ...github.RefineIssue) *scheduleEnv {
	t.Helper()
	base := newEnv(t, Options{})
	e := &scheduleEnv{source: source}
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows:\n  default: {flow: default}\nroutes:\n  - {policy: default}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	repos, err := NewStoredRepositories(base.ctx, base.store, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.repos = repos
	e.reactEnv = newRoutinesOn(t, base, ReactorOptions{
		Repositories: func() ReactorRepositories { return repos.Current() },
	}, RoutineOptions{Refine: e})
	e.change(func(r *config.Repo) {
		r.Base, r.User, r.Off, r.RefineIssues = "main", "owner", false, true
		edit(r)
	})
	return e
}

func (e *scheduleEnv) LabeledIssues(ctx context.Context, repo, label string) ([]github.RefineIssue, error) {
	return e.source.LabeledIssues(ctx, repo, label)
}

func (e *scheduleEnv) RefineIssue(ctx context.Context, repo string, n int) (github.RefineIssue, error) {
	return e.source.RefineIssue(ctx, repo, n)
}

func (e *scheduleEnv) change(edit func(*config.Repo)) {
	e.t.Helper()
	_, _, err := ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error {
		edit(r)
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// to moves the clock to a time of the day of start, days later, and reacts.
func (e *scheduleEnv) to(days, hour, minute int) {
	e.t.Helper()
	at := time.Date(start.Year(), start.Month(), start.Day()+days, hour, minute, 0, 0, time.UTC)
	e.clock.Advance(at.Sub(e.clock.Now()))
	e.react()
}

// label records that the refine label was set on an issue now, as the GitHub
// source does.
func (e *scheduleEnv) label(number int) {
	e.t.Helper()
	e.labelAt(number, e.clock.Now())
}

// labelAt records now a refine label that was set at a time, as the GitHub
// source does when it reads an old one.
func (e *scheduleEnv) labelAt(number int, at time.Time) {
	e.t.Helper()
	e.labels++
	payload, err := json.Marshal(events.RefineLabel{Repo: repo, Issue: number, Label: "partition:refine",
		LabelEvent: e.labels, At: at})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: events.SourceGitHub,
		Key: events.RefineLabelKey(repo, number, e.labels), Type: events.RefineLabeled, Payload: payload}); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func (e *scheduleEnv) runs() int { return e.events(EventRefineRequested) }

func (e *scheduleEnv) show() string {
	e.t.Helper()
	var out bytes.Buffer
	if err := ShowRefine(e.ctx, e.store, e.repos.Current(), repo, e.clock.Now(), &out); err != nil {
		e.t.Fatal(err)
	}
	return out.String()
}

func (e *scheduleEnv) wantShow(want ...string) {
	e.t.Helper()
	got := e.show()
	for _, w := range want {
		if !strings.Contains(got, w) {
			e.t.Errorf("show says %q, want %q", got, w)
		}
	}
}

func (e *scheduleEnv) discard() {
	e.t.Helper()
	if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

// restart replaces the loop by a new one on the same log.
func (e *scheduleEnv) restart() {
	e.t.Helper()
	r, err := NewReactor(ReactorOptions{
		Store: e.store, Now: e.clock.Now, Tracker: e.tracker, CodeHost: e.host,
		Route:        fixedRoute("default", flow.DefaultPolicy("owner", "main")),
		Repositories: func() ReactorRepositories { return e.repos.Current() },
	}, RoutineOptions{Sync: e.host, Refine: e})
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
	e.react()
}

func at(text string) func(*config.Repo) {
	return func(r *config.Repo) { r.RefineAt = &text }
}

func onLabel(r *config.Repo) { r.RefineOnLabel = true }

func TestARefineRunThatIsDueStartsOnceAlsoOverARestart(t *testing.T) {
	t.Parallel()
	// 12:00 in Berlin is 11:00 UTC in January.
	e := newScheduleEnv(t, at("12:00 Europe/Berlin"), labeled(3, "pbi"))
	e.to(0, 10, 59)
	if e.runs() != 0 {
		t.Fatal("started before its time")
	}
	e.to(0, 11, 0)
	if e.runs() != 1 || e.refineTasks() != 1 {
		t.Fatalf("%d runs, %d tasks", e.runs(), e.refineTasks())
	}
	e.wantShow("Next run: none while run 1 is open.", "The next time of refine_at is 2030-01-03 12:00 CET")
	e.discard()
	e.restart()
	e.to(0, 20, 0)
	if e.runs() != 1 {
		t.Fatal("a second run of the day")
	}
	e.to(1, 11, 0)
	if e.runs() != 2 {
		t.Fatal("no run the next day")
	}
}

func (e *scheduleEnv) refineTasks() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = 'refine'`)
}

func TestLabelsStartOneRunAlsoOverARestart(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, onLabel, labeled(3, "pbi"), labeled(4, "pbi"))
	e.to(0, 10, 1)
	e.label(3)
	e.to(0, 10, 9)
	e.label(4)
	e.wantShow("Next run: 2030-01-02 10:19 UTC, after the refine label.")
	e.to(0, 10, 18)
	if e.runs() != 0 {
		t.Fatal("started less than 10 minutes after the last label")
	}
	e.to(0, 10, 19)
	if e.runs() != 1 || e.refineTasks() != 2 {
		t.Fatalf("%d runs, %d tasks", e.runs(), e.refineTasks())
	}
	// The labels stay on the issues and start nothing again.
	e.discard()
	e.restart()
	e.to(0, 12, 0)
	if e.runs() != 1 {
		t.Fatalf("%d runs", e.runs())
	}
}

// memorySchedule is the refine schedule on a store in memory. The repository is
// a setting of the store, so that the log says since when a key holds.
type memorySchedule struct {
	*memoryStore
	schedule refineSchedule
	repo     config.Repo
	// takes says that a run takes an issue; err is why none can start.
	takes  bool
	err    error
	starts int
}

func newMemorySchedule(t *testing.T, edit func(*config.Repo)) *memorySchedule {
	t.Helper()
	m := &memorySchedule{memoryStore: newMemoryStore(t), takes: true}
	m.schedule = refineSchedule{store: m, now: m.clock.Now, log: slog.New(slog.DiscardHandler), retries: map[string]retry{},
		start: func(_ context.Context, _ refineSettings, repo string, why refineRecord) (StartedRefine, error) {
			m.starts++
			if m.err != nil || !m.takes {
				return StartedRefine{}, m.err
			}
			return StartedRefine{Run: m.request(why)}, nil
		}}
	m.repo = config.Repo{Repo: repo, Base: "main", User: "owner", RefineIssues: true}
	m.change(edit)
	return m
}

// request records a run, as startRefine does.
func (m *memorySchedule) request(why refineRecord) int {
	why.Repo, why.Run = repo, len(m.events(EventRefineRequested))+1
	why.Issues = []RefineTaken{{Number: 3}}
	m.write(store.SourceDispatcher, EventRefineRequested, nil, why)
	return why.Run
}

func (m *memorySchedule) change(edit func(*config.Repo)) {
	edit(&m.repo)
	m.set(store.SettingScope{Repo: repo}, SettingRepository, m.json(m.repo))
}

func (m *memorySchedule) file() *config.File { return &config.File{Repos: []config.Repo{m.repo}} }

// pass moves the clock and looks once.
func (m *memorySchedule) pass(at time.Time) error {
	m.to(at)
	return m.schedule.run(m.t.Context(), m.file(), []string{repo})
}

// want compares the number of runs and of skips in the log.
func (m *memorySchedule) want(runs, skips int) {
	m.t.Helper()
	if r, s := len(m.events(EventRefineRequested)), len(m.events(EventRefineSkipped)); r != runs || s != skips {
		m.t.Fatalf("%d runs and %d skips, want %d and %d", r, s, runs, skips)
	}
}

func (m *memorySchedule) next() string {
	m.t.Helper()
	return must(describeNextRefine(m.t.Context(), m, m.file(), repo, m.clock.Now()))(m.t)
}

func TestALabelThatIsNotTakenIsDoneWith(t *testing.T) {
	t.Parallel()
	m := newMemorySchedule(t, onLabel)
	m.takes = false
	m.write(events.SourceGitHub, events.RefineLabeled, nil, marked(3, jan(2, 10, 1)))
	for _, minute := range []int{20, 21} {
		if err := m.pass(jan(2, 10, minute)); err != nil {
			t.Fatal(err)
		}
	}
	m.want(0, 1)
	if ev := m.events(EventRefineSkipped)[0]; ev.Key != "refine-skipped/"+repo+"/label/103" {
		t.Errorf("key %s", ev.Key)
	}
	m.takes = true
	if err := m.pass(jan(2, 11, 0)); err != nil {
		t.Fatal(err)
	}
	m.want(0, 1)
}

func TestWhatHoldsARunBackIsReadAndTheSkipOfTheDayWritten(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		says        string
		hold, let   func(*memorySchedule)
		runs, skips int
	}{
		"an open run": {"run 1 is open", func(m *memorySchedule) { m.request(refineRecord{Named: true}) },
			func(m *memorySchedule) {
				m.write(store.SourceDispatcher, EventRefineDiscarded, nil, refineRecord{Repo: repo, Run: 1})
			}, 1, 1},
		"a pause of the instance": {"the instance is paused", func(m *memorySchedule) { m.pause("", "") },
			func(m *memorySchedule) { m.unpause("") }, 0, 1},
		"a pause of the repository": {"the repository is paused", func(m *memorySchedule) { m.pause(repo, "") },
			func(m *memorySchedule) { m.unpause(repo) }, 0, 1},
		"the cost limit": {"the cost limit of the day is reached", func(m *memorySchedule) {
			m.spent = append(m.spent, memoryCost{ref(20), m.clock.Now(), 3})
			m.setDayLimit(1)
		}, func(m *memorySchedule) { m.setDayLimit(100) }, 0, 1},
		"refine_issues off": {"refine_issues is off", func(m *memorySchedule) { m.change(func(r *config.Repo) { r.RefineIssues = false }) },
			func(m *memorySchedule) { m.change(func(r *config.Repo) { r.RefineIssues = true }) }, 0, 1},
		"a repository that is switched off": {"the repository is switched off", func(m *memorySchedule) { m.change(func(r *config.Repo) { r.Off = true }) },
			func(m *memorySchedule) { m.change(func(r *config.Repo) { r.Off = false }) }, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMemorySchedule(t, at("11:00 UTC"))
			c.hold(m)
			if got := m.next(); !strings.Contains(got, "Next run: none while "+c.says+".") {
				t.Errorf("held back: %q", got)
			}
			if err := m.pass(jan(2, 11, 0)); err != nil {
				t.Fatal(err)
			}
			m.want(c.runs, c.skips)
			c.let(m)
			if err := m.pass(jan(2, 12, 0)); err != nil {
				t.Fatal(err)
			}
			m.want(c.runs, c.skips)
			if got := m.next(); !strings.HasPrefix(got, "Next run: 2030-01-03 11:00 UTC, by refine_at") {
				t.Errorf("afterwards: %q", got)
			}
		})
	}
}

func TestARunThatCannotBeReadIsTriedAgainLater(t *testing.T) {
	t.Parallel()
	m := newMemorySchedule(t, at("11:00 UTC"))
	m.err = errors.New("no answer")
	if err := m.pass(jan(2, 11, 0)); !errors.Is(err, m.err) {
		t.Fatalf("the failure is not told: %v", err)
	}
	for range 2 {
		if err := m.pass(jan(2, 11, 0)); err != nil {
			t.Fatal(err)
		}
	}
	m.want(0, 0)
	if m.starts != 1 {
		t.Fatalf("%d reads at once", m.starts)
	}
	m.err = nil
	if err := m.pass(jan(2, 11, 0).Add(closeRetry)); err != nil {
		t.Fatal(err)
	}
	m.want(1, 0)
}

// A person starts a run between the look and the start.
func TestADueRunGivesWayToOneThatWasJustOpened(t *testing.T) {
	t.Parallel()
	m := newMemorySchedule(t, at("11:00 UTC"))
	m.err = fmt.Errorf("run 1: %w", ErrRefineOpen)
	if err := m.pass(jan(2, 11, 0)); err != nil {
		t.Fatal(err)
	}
	m.want(0, 0)
}

// asOf is the setting of the repository from a time on: refine_at, empty for
// none, and refine_on_label.
func asOf(from time.Time, refineAt string, onLabel bool) repoAsOf {
	r := &config.Repo{Repo: repo, RefineOnLabel: onLabel}
	if refineAt != "" {
		r.RefineAt = &refineAt
	}
	return repoAsOf{at: from, repo: r}
}

// factsOf are the facts with the last value of history as the setting.
func factsOf(t *testing.T, history ...repoAsOf) refineFacts {
	t.Helper()
	f := refineFacts{repo: repo, label: "partition:refine", history: history}
	last := history[len(history)-1].repo
	f.trigger, f.on = (&config.File{Repos: []config.Repo{*last}}).RefineTrigger(repo)
	return f
}

func (f refineFacts) with(runs ...refineLogged) refineFacts {
	f.runs = runs
	return f
}

func (f refineFacts) labeled(labels ...events.RefineLabel) refineFacts {
	f.labels = labels
	return f
}

func marked(issue int, at time.Time) events.RefineLabel {
	return events.RefineLabel{Repo: repo, Issue: issue, Label: "partition:refine", LabelEvent: int64(100 + issue), At: at}
}

func requested(at time.Time, r refineRecord) refineLogged {
	r.Repo = repo
	return refineLogged{at: at, refineRecord: r}
}

func skipped(at time.Time, r refineRecord) refineLogged {
	r.Repo = repo
	return refineLogged{at: at, skipped: true, refineRecord: r}
}

func TestWhenARefineRunIsDue(t *testing.T) {
	t.Parallel()
	byTime := func(day string) refineRecord { return refineRecord{By: refineByTime, Day: day} }
	taken := func(issues ...int) (out []RefineTaken) {
		for _, n := range issues {
			out = append(out, RefineTaken{Number: n})
		}
		return out
	}
	elevenUTC := factsOf(t, asOf(start, "11:00 UTC", false))
	berlin := factsOf(t, asOf(start, "12:00 Europe/Berlin", false))
	labels := factsOf(t, asOf(start, "", true))
	both := factsOf(t, asOf(start, "11:00 UTC", true))
	off := labels
	off.label = ""
	other := marked(3, jan(2, 10, 1))
	other.Repo = otherRepo
	otherLabel := marked(3, jan(2, 10, 1))
	otherLabel.Label = "something"
	upperCase := marked(3, jan(2, 10, 1))
	upperCase.Repo, upperCase.Label = strings.ToUpper(repo), "Partition:Refine"
	otherRun := requested(jan(2, 11, 0), byTime("2030-01-02"))
	otherRun.Repo = otherRepo
	through := jan(2, 10, 1)
	for name, c := range map[string]struct {
		facts           refineFacts
		now             time.Time
		byTime, byLabel bool
	}{
		"nothing is set":               {factsOf(t, asOf(start, "", false)).labeled(marked(3, jan(2, 10, 1))), jan(2, 12, 0), false, false},
		"before the time":              {berlin, jan(2, 10, 59), false, false},
		"at the time in its zone":      {berlin, jan(2, 11, 0), true, false},
		"later the same day":           {elevenUTC, jan(2, 17, 0), true, false},
		"the day had its run":          {elevenUTC.with(requested(jan(2, 11, 0), byTime("2030-01-02"))), jan(2, 20, 0), false, false},
		"the day had its skip":         {elevenUTC.with(skipped(jan(2, 11, 0), byTime("2030-01-02"))), jan(2, 12, 0), false, false},
		"another repository had a run": {elevenUTC.with(otherRun), jan(2, 12, 0), true, false},
		"the day after a run":          {elevenUTC.with(requested(jan(2, 11, 0), byTime("2030-01-02"))), jan(3, 11, 0), true, false},
		"missed days, at a later time": {elevenUTC, jan(4, 17, 0), true, false},
		"missed days, before the time": {elevenUTC, jan(7, 10, 0), false, false},
		"a missed day is made up once": {elevenUTC.with(requested(jan(4, 17, 0), byTime("2030-01-04"))), jan(4, 23, 0), false, false},
		"set after the time passed":    {factsOf(t, asOf(start, "09:00 UTC", false)), jan(2, 23, 0), false, false},
		"set yesterday":                {factsOf(t, asOf(start, "09:00 UTC", false)), jan(3, 9, 0), true, false},
		"changed after the time":       {factsOf(t, asOf(start, "11:00 UTC", false), asOf(jan(3, 12, 0), "09:00 UTC", false)), jan(3, 13, 0), false, false},
		"another change of the setting": {factsOf(t, asOf(start, "11:00 UTC", false), asOf(jan(3, 12, 0), "11:00 UTC", true)),
			jan(3, 13, 0), true, false},
		"a run of a person covers no day": {elevenUTC.with(requested(jan(2, 10, 30), refineRecord{})), jan(2, 11, 0), true, false},

		"no label":                        {labels, jan(2, 12, 0), false, false},
		"less than 10 minutes after":      {labels.labeled(marked(3, jan(2, 10, 1))), jan(2, 10, 10), false, false},
		"10 minutes after":                {labels.labeled(marked(3, jan(2, 10, 1))), jan(2, 10, 11), false, true},
		"10 minutes after the first":      {labels.labeled(marked(3, jan(2, 10, 1)), marked(4, jan(2, 10, 9))), jan(2, 10, 18), false, false},
		"10 minutes after the last":       {labels.labeled(marked(3, jan(2, 10, 1)), marked(4, jan(2, 10, 9))), jan(2, 10, 19), false, true},
		"a label of another repository":   {labels.labeled(other), jan(2, 12, 0), false, false},
		"another label":                   {labels.labeled(otherLabel), jan(2, 12, 0), false, false},
		"the case of the names":           {labels.labeled(upperCase), jan(2, 12, 0), false, true},
		"any label while refining is off": {off.labeled(otherLabel), jan(2, 12, 0), false, true},
		"a run of a person covers it":     {labels.labeled(marked(3, jan(2, 10, 1))).with(requested(jan(2, 10, 2), refineRecord{Issues: taken(3)})), jan(2, 11, 0), false, false},
		"a run covers what it left out":   {labels.labeled(marked(3, jan(2, 10, 1)), marked(4, jan(2, 10, 1))).with(requested(jan(2, 10, 11), refineRecord{By: refineByMark, Issues: taken(3)})), jan(2, 11, 0), false, false},
		"a label after the run":           {labels.labeled(marked(3, jan(2, 10, 30))).with(requested(jan(2, 10, 11), refineRecord{Issues: taken(3)})), jan(2, 11, 0), false, true},
		"a run of other named issues":     {labels.labeled(marked(3, jan(2, 10, 1))).with(requested(jan(2, 10, 2), refineRecord{Named: true, Issues: taken(9)})), jan(2, 10, 11), false, true},
		"a run that named the issue":      {labels.labeled(marked(3, jan(2, 10, 1))).with(requested(jan(2, 10, 2), refineRecord{Named: true, Issues: taken(3)})), jan(2, 10, 11), false, false},
		"a skip covers it":                {labels.labeled(marked(3, jan(2, 10, 1))).with(skipped(jan(2, 10, 11), refineRecord{By: refineByMark, Through: &through})), jan(2, 11, 0), false, false},
		"a label after the skipped one":   {labels.labeled(marked(3, jan(2, 10, 5))).with(skipped(jan(2, 10, 11), refineRecord{By: refineByMark, Through: &through})), jan(2, 11, 0), false, true},
		"a skip by time covers no label":  {both.labeled(marked(3, jan(2, 10, 1))).with(skipped(jan(2, 11, 0), byTime("2030-01-02"))), jan(2, 11, 1), false, true},
		"by time and by label":            {both.labeled(marked(3, jan(2, 10, 1))), jan(2, 11, 0), true, true},
		"a label from before the setting": {factsOf(t, asOf(start, "", false), asOf(jan(2, 10, 5), "", true)).labeled(marked(3, jan(2, 10, 0))), jan(2, 11, 0), false, false},
		"a change that keeps the setting": {factsOf(t, asOf(start, "", true), asOf(jan(2, 10, 5), "09:00 UTC", true)).labeled(marked(3, jan(2, 10, 1))), jan(2, 11, 0), false, true},
		"switched off and on after it":    {factsOf(t, asOf(start, "", true), asOf(jan(2, 11, 1), "", false), asOf(jan(2, 11, 2), "", true)).labeled(marked(4, jan(2, 11, 0))), jan(2, 12, 0), false, false},
		"removed and added after it":      {factsOf(t, asOf(start, "", true), repoAsOf{at: jan(2, 11, 1)}, asOf(jan(2, 11, 2), "", true)).labeled(marked(4, jan(2, 11, 0))), jan(2, 12, 0), false, false},
		"a new label after off and on":    {factsOf(t, asOf(start, "", true), asOf(jan(2, 11, 1), "", false), asOf(jan(2, 11, 2), "", true)).labeled(marked(4, jan(2, 12, 0))), jan(2, 12, 10), false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if byTime, byLabel := c.facts.due(c.now).starts(c.now); byTime != c.byTime || byLabel != c.byLabel {
				t.Errorf("by time %t, by label %t; want %t, %t", byTime, byLabel, c.byTime, c.byLabel)
			}
		})
	}
}

func TestWhatHoldsARefineRunBack(t *testing.T) {
	t.Parallel()
	free := refineHolds{repo: repo, accepting: true, refining: true}
	for name, c := range map[string]struct {
		change func(*refineHolds)
		want   string
	}{
		"nothing":                       {func(*refineHolds) {}, ""},
		"the repository is off":         {func(h *refineHolds) { h.accepting, h.refining = false, false }, "the repository is switched off"},
		"refining is off":               {func(h *refineHolds) { h.refining = false }, "refine_issues is off"},
		"a pause of the instance":       {func(h *refineHolds) { h.pauses = store.Pauses{{}} }, "the instance is paused"},
		"a pause of the repository":     {func(h *refineHolds) { h.pauses = store.Pauses{{Repo: repo}} }, "the repository is paused"},
		"a pause of another repository": {func(h *refineHolds) { h.pauses = store.Pauses{{Repo: otherRepo}} }, ""},
		"a pause of new items":          {func(h *refineHolds) { h.pauses = store.Pauses{{Kind: store.PauseNewItems}} }, ""},
		"the cost limit":                {func(h *refineHolds) { h.cost = &store.CostDay{LimitUSD: 1, SpentUSD: 1} }, "the cost limit of the day is reached"},
		"below the cost limit":          {func(h *refineHolds) { h.cost = &store.CostDay{LimitUSD: 1, SpentUSD: 0.9} }, ""},
		"an open run":                   {func(h *refineHolds) { h.openRun = 7 }, "run 7 is open"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := free
			c.change(&h)
			if got := h.blocked(); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestWhatIsSkippedOfTheRunsThatAreDue(t *testing.T) {
	t.Parallel()
	const paused, nothing = "the instance is paused", "no issue would be taken"
	byTime := factsOf(t, asOf(start, "11:00 UTC", false))
	byLabel := factsOf(t, asOf(start, "", true)).labeled(marked(3, jan(2, 10, 1)))
	both := factsOf(t, asOf(start, "11:00 UTC", true)).labeled(marked(3, jan(2, 10, 1)))
	now := jan(2, 11, 0)
	for name, c := range map[string]struct {
		facts   refineFacts
		blocked string
		// want are the keys, stays says that a run is still due after them.
		want  []string
		stays bool
	}{
		"by time, held back":    {byTime, paused, []string{"time/2030-01-02"}, false},
		"by time, no issue":     {byTime, "", []string{"time/2030-01-02"}, false},
		"by label, held back":   {byLabel, paused, nil, true},
		"by label, no issue":    {byLabel, "", []string{"label/103"}, false},
		"both, held back":       {both, paused, []string{"time/2030-01-02"}, true},
		"both, no issue":        {both, "", []string{"time/2030-01-02", "label/103"}, false},
		"nothing due, no issue": {byTime.with(requested(now, refineRecord{By: refineByTime, Day: "2030-01-02"})), "", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reason := nothing
			if c.blocked != "" {
				reason = c.blocked
			}
			var keys []string
			for _, skip := range c.facts.due(now).skips(repo, now, c.blocked) {
				keys = append(keys, skip.key)
				if skip.record.Repo != repo || skip.record.Reason != reason {
					t.Errorf("record %+v, want the reason %q", skip.record, reason)
				}
				c.facts.runs = append(c.facts.runs, skipped(now, skip.record))
			}
			if !slices.Equal(keys, c.want) {
				t.Errorf("keys %q, want %q", keys, c.want)
			}
			byTime, byLabel := c.facts.due(now).starts(now)
			if open := byTime || byLabel; open != c.stays {
				t.Errorf("still due afterwards: %t, want %t", open, c.stays)
			}
		})
	}
}

func TestHowTheNextRefineRunIsWorded(t *testing.T) {
	t.Parallel()
	const paused = "the instance is paused"
	berlin := factsOf(t, asOf(start, "12:00 Europe/Berlin", false))
	byLabel := factsOf(t, asOf(start, "", true))
	both := factsOf(t, asOf(start, "12:00 UTC", true))
	ran := requested(jan(2, 11, 0), refineRecord{By: refineByTime, Day: "2030-01-02"})
	for name, c := range map[string]struct {
		facts   refineFacts
		blocked string
		now     time.Time
		want    string
	}{
		"nothing set": {factsOf(t, asOf(start, "", false)), "", start,
			"Next run: none by itself; refine_at is not set and refine_on_label is off.\n"},
		"later today": {berlin, "", start, "Next run: 2030-01-02 12:00 CET, by refine_at, if an issue would be taken then.\n"},
		"due now":     {berlin, "", jan(2, 11, 5), "Next run: 2030-01-02 12:05 CET, by refine_at, if an issue would be taken then.\n"},
		"after the run of the day": {berlin.with(ran), "", jan(2, 20, 0),
			"Next run: 2030-01-03 12:00 CET, by refine_at, if an issue would be taken then.\n"},
		"set after the time": {factsOf(t, asOf(start, "09:00 UTC", false)), "", start,
			"Next run: 2030-01-03 09:00 UTC, by refine_at, if an issue would be taken then.\n"},
		"by time or by label": {both, "", start, "Next run: 2030-01-02 12:00 UTC, by refine_at, if an issue would be taken then.\n" +
			"A refine label set before then starts one 10 minutes after it.\n"},
		"a label before the time": {both.labeled(marked(3, jan(2, 10, 9))), "", jan(2, 10, 9), "Next run: 2030-01-02 10:19 UTC, after the refine label.\n"},
		"a label close to the time": {both.labeled(marked(3, jan(2, 11, 55))), "", jan(2, 11, 56),
			"Next run: 2030-01-02 12:00 UTC, by refine_at, if an issue would be taken then.\n"},
		"no label yet":   {byLabel, "", start, "Next run: 10 minutes after the next refine label is set.\n"},
		"a label is due": {byLabel.labeled(marked(3, jan(2, 10, 1))), "", jan(2, 10, 30), "Next run: 2030-01-02 10:30 UTC, after the refine label.\n"},
		"held back before the time": {berlin, paused, start, "Next run: none while the instance is paused.\n" +
			"The next time of refine_at is 2030-01-02 12:00 CET; it is skipped if that still holds.\n"},
		"held back at the time": {berlin, paused, jan(2, 11, 0), "Next run: none while the instance is paused.\n"},
		"held back with a label": {byLabel.labeled(marked(3, jan(2, 10, 1))), paused, jan(2, 10, 30), "Next run: none while the instance is paused.\n" +
			"A run by label is waiting and starts once that is over.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := c.facts.due(c.now).next(c.blocked, c.now); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}
