package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

var monthly = config.Rhythm{EveryWeeks: 4, At: "02:00", TimeZone: "UTC"}

// rhythmRepos are the repositories of a test with their rhythms.
type rhythmRepos struct {
	fixedReactor
	list *[]config.RepoRhythm
	// others are those of the kinds other than project-review.
	others map[string][]config.RepoRhythm
}

func (r rhythmRepos) Rhythms(kind string) []config.RepoRhythm {
	if kind == flow.KindProjectReview {
		return *r.list
	}
	return r.others[kind]
}
func (r rhythmRepos) Base(string) string { return "main" }

type rhythmGitHub struct {
	heads map[string]string
	err   error
	reads int
}

func (h *rhythmGitHub) Commit(_ context.Context, repo, _ string) (string, time.Time, error) {
	h.reads++
	return h.heads[repo], start, h.err
}

func (h *rhythmGitHub) KnownIssues(context.Context, string) (open, declined github.KnownIssueList, err error) {
	return open, declined, h.err
}

type rhythmEnv struct {
	*reactEnv
	list   []config.RepoRhythm
	others map[string][]config.RepoRhythm
	gh     *rhythmGitHub
}

func newRhythmEnv(t *testing.T) *rhythmEnv {
	t.Helper()
	e := &rhythmEnv{
		list:   []config.RepoRhythm{{Repo: repo, Rhythm: monthly}},
		gh:     &rhythmGitHub{heads: map[string]string{repo: headA, otherRepo: headA}},
		others: map[string][]config.RepoRhythm{},
	}
	opts := ReactorOptions{TaskPolicy: configured}
	opts.Repositories = func() ReactorRepositories {
		return rhythmRepos{fixedReactor{e.reactor, e.routineOpts}, &e.list, e.others}
	}
	e.reactEnv = newRoutineEnv(t, opts, RoutineOptions{Rhythms: e.gh})
	return e
}

// to sets the clock.
func (e *rhythmEnv) to(at time.Time) {
	e.clock.Advance(at.Sub(e.clock.Now()))
}

// tasks are the project reviews, oldest first.
func (e *rhythmEnv) tasks() []store.FlowTask {
	e.t.Helper()
	tasks, err := e.store.FlowTasks(e.ctx, flow.KindProjectReview, flow.EventTaskRequested, flow.EventStepChanged)
	if err != nil {
		e.t.Fatal(err)
	}
	return tasks
}

// start reacts at a time and returns the number of reviews then.
func (e *rhythmEnv) at(at time.Time) int {
	e.t.Helper()
	e.to(at)
	e.react()
	e.react()
	return len(e.tasks())
}

// review runs the sessions of the review that waits.
func (e *rhythmEnv) reviewed(cost float64) {
	e.t.Helper()
	for _, result := range []string{projectReviewed(),
		`{"checks":[{"finding":1,"confirmed":true},{"finding":2,"confirmed":true}]}`} {
		e.spend(e.take(), result, cost/2)
		e.react()
	}
}

func (e *rhythmEnv) status() protocol.ReadRhythm {
	e.t.Helper()
	all, err := RhythmStatuses(e.ctx, e.store, func(kind string) []config.RepoRhythm {
		if kind != flow.KindProjectReview {
			return nil
		}
		return e.list[:1]
	}, e.clock.Now())
	if err != nil || len(all) != 1 {
		e.t.Fatalf("statuses %+v, %v", all, err)
	}
	return all[0]
}

const day = 24 * time.Hour

func TestAReviewStartsOnceWhenItsRhythmIsDueAlsoOverARestart(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	first := monthly.First(start)
	if n := e.at(first.Add(-time.Minute)); n != 0 {
		t.Fatalf("%d reviews before the time of day", n)
	}
	if got := e.status(); !got.NextDue.Equal(first) || got.Code != "" {
		t.Errorf("status %+v, want due %s", got, first)
	}
	if n := e.at(first); n != 1 {
		t.Fatalf("%d reviews at the time of day", n)
	}
	restart := func() {
		e.rhythmHostless(t)
		e.newRoutines()
	}
	restart()
	if n := e.at(first.Add(time.Hour)); n != 1 {
		t.Fatalf("%d reviews while the first runs", n)
	}
	e.reviewed(1)
	// Counted from the end of that one.
	next := monthly.After(e.clock.Now())
	e.gh.heads[repo] = headB
	restart()
	if n := e.at(next.Add(-time.Minute)); n != 1 {
		t.Fatalf("%d reviews before the next is due", n)
	}
	if n := e.at(next); n != 2 {
		t.Fatalf("%d reviews when the next is due", n)
	}
}

// memoryRhythms are the rhythms on a store in memory.
type memoryRhythms struct {
	*memoryStore
	schedule rhythmSchedule
	list     []config.RepoRhythm
	others   map[string][]config.RepoRhythm
	gh       *rhythmGitHub
}

func newMemoryRhythms(t *testing.T) *memoryRhythms {
	t.Helper()
	m := &memoryRhythms{memoryStore: newMemoryStore(t), others: map[string][]config.RepoRhythm{},
		gh: &rhythmGitHub{heads: map[string]string{repo: headA, otherRepo: headA}}}
	m.schedule = rhythmSchedule{store: m, limits: m.limits(), startTask: m.startTask,
		host: m.gh, now: m.clock.Now, log: slog.New(slog.DiscardHandler), retries: map[string]retry{}, observing: &observations{},
		input: func(_ context.Context, kind, _ string, since, now time.Time) (string, error) {
			return fmt.Sprintf("%s from %s to %s", kind, since.Format(time.RFC3339), now.Format(time.RFC3339)), nil
		}}
	return m
}

func (m *memoryRhythms) settings() rhythmRepos { return rhythmRepos{list: &m.list, others: m.others} }

// at looks twice at a time and returns the number of tasks of a kind then.
func (m *memoryRhythms) at(kind string, at time.Time) int {
	m.t.Helper()
	m.to(at)
	for range 2 {
		if err := m.schedule.run(m.t.Context(), m.settings()); err != nil {
			m.t.Fatal(err)
		}
	}
	return len(m.of(kind))
}

func (m *memoryRhythms) of(kind string) []store.FlowTask {
	return must(m.FlowTasks(m.t.Context(), kind, "", ""))(m.t)
}

// notes are the notes of the log that match.
func (m *memoryRhythms) notes(match func(rhythmNote) bool) (n int) {
	m.t.Helper()
	for _, ev := range m.events(EventRhythm) {
		var note rhythmNote
		if m.read(ev, &note); match(note) {
			n++
		}
	}
	return n
}

func (m *memoryRhythms) heldBy(code string) int {
	m.t.Helper()
	return m.notes(func(n rhythmNote) bool { return n.Note == noteHeld && n.Code == code })
}

func (m *memoryRhythms) skips() int {
	m.t.Helper()
	return m.notes(func(n rhythmNote) bool { return n.Note == noteSkipped })
}

// status is that of the only rhythm.
func (m *memoryRhythms) status() protocol.ReadRhythm {
	m.t.Helper()
	all := must(rhythmStatuses(m.t.Context(), m, m.limits(), m.settings().Rhythms, m.clock.Now()))(m.t)
	if len(all) != 1 {
		m.t.Fatalf("statuses %+v", all)
	}
	return all[0]
}

func TestARhythmSkipsABaseThatWasReviewed(t *testing.T) {
	t.Parallel()
	const kind = flow.KindProjectReview
	m := newMemoryRhythms(t)
	m.list = []config.RepoRhythm{{Repo: repo, Rhythm: monthly}}
	m.at(kind, start)
	// By hand: its commit is read while it runs.
	if _, _, err := m.startTask(t.Context(), TaskRequest{Kind: kind, Repo: repo}); err != nil {
		t.Fatal(err)
	}
	m.at(kind, start)
	m.end(flow.StepDone, 1)
	due := monthly.After(start)
	for minute := range 3 {
		if n := m.at(kind, due.Add(time.Duration(minute)*time.Minute)); n != 1 {
			t.Fatalf("%d reviews of an unchanged base", n)
		}
	}
	if n := m.skips(); n != 1 {
		t.Errorf("the skip is recorded %d times", n)
	}
	got := m.status()
	if !got.NextDue.Equal(monthly.After(due)) || !strings.Contains(got.Skipped, "main has no commit since") {
		t.Errorf("status %+v", got)
	}
	// The next time the base has moved on.
	m.gh.heads[repo] = headB
	if n := m.at(kind, got.NextDue); n != 2 {
		t.Fatalf("%d reviews once the base moved", n)
	}
}

func TestReviewsOfARhythmRunOneAtATimeInTheOrderTheyBecameDue(t *testing.T) {
	t.Parallel()
	const kind = flow.KindProjectReview
	m := newMemoryRhythms(t)
	// The other one, whose name comes first, is due later.
	m.list = []config.RepoRhythm{
		{Repo: otherRepo, Rhythm: config.Rhythm{EveryWeeks: 4, At: "03:00", TimeZone: "UTC"}},
		{Repo: repo, Rhythm: monthly},
	}
	m.at(kind, start)
	late := start.Add(3 * day)
	if n := m.at(kind, late); n != 1 || m.of(kind)[0].Ref.Repo != repo {
		t.Fatalf("at once: %+v", m.of(kind))
	}
	if n := m.heldBy(protocol.RhythmWaiting); n != 1 {
		t.Errorf("waiting is recorded %d times", n)
	}
	m.end(flow.StepDone, 1)
	if n := m.at(kind, late.Add(time.Hour)); n != 2 || m.of(kind)[1].Ref.Repo != otherRepo {
		t.Fatalf("after the first ended: %+v", m.of(kind))
	}
}

func TestARhythmThatCannotReadGitHubTriesAgainLater(t *testing.T) {
	t.Parallel()
	const kind = flow.KindProjectReview
	m := newMemoryRhythms(t)
	m.list = []config.RepoRhythm{{Repo: repo, Rhythm: monthly}}
	m.at(kind, start)
	m.gh.err = errors.New("down")
	at := monthly.First(start)
	m.at(kind, at)
	reads := m.gh.reads
	m.at(kind, at.Add(time.Second))
	if reads == 0 || m.gh.reads != reads {
		t.Errorf("%d reads, %d before", m.gh.reads, reads)
	}
	if n := m.heldBy(protocol.RhythmUnread); n != 1 {
		t.Errorf("recorded %d times", n)
	}
	m.gh.err = nil
	if n := m.at(kind, at.Add(2*time.Minute)); n != 1 {
		t.Fatalf("%d reviews once GitHub answers", n)
	}
}

func TestAStartThatIsRefusedIsNotedOnceAndTriedAgain(t *testing.T) {
	t.Parallel()
	m := newMemoryRhythms(t)
	m.others[flow.KindObserve] = []config.RepoRhythm{{Repo: repo, Rhythm: daily}}
	m.at(flow.KindObserve, start)
	m.session(ref(1), nil)
	m.refuse = errors.New("no policy")
	if n := m.at(flow.KindObserve, jan(3, 2, 0)); n != 0 || m.heldBy(protocol.RhythmRefused) != 1 {
		t.Fatalf("%d tasks, refused %d times", n, m.heldBy(protocol.RhythmRefused))
	}
	if got := m.status(); got.Code != protocol.RhythmRefused || got.Reason != "no policy" {
		t.Errorf("status %+v", got)
	}
	m.refuse = nil
	if n := m.at(flow.KindObserve, jan(3, 2, 1)); n != 1 {
		t.Fatalf("%d tasks once nothing refuses", n)
	}
}

func TestTheStateShowsTheRhythmsOfTheReader(t *testing.T) {
	t.Parallel()
	file, err := new(config.File).WithStored(config.Stored{Repos: []config.Repo{
		{Repo: repo, Base: "main", User: "owner", Rhythms: map[string]config.Rhythm{flow.KindProjectReview: monthly}},
		{Repo: otherRepo, Base: "main", User: "someone", Rhythms: map[string]config.Rhythm{flow.KindProjectReview: monthly}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, Options{Repositories: func() ReadRepositories { return file }})
	e.token("owner", "mac", repo)
	token := e.readToken("owner", false)
	status, body := e.get(protocol.PathState, token)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if err := protocol.ValidateReadState([]byte(body)); err != nil {
		t.Error(err)
	}
	if !strings.Contains(body, `"next_due"`) || !strings.Contains(body, repo) || strings.Contains(body, otherRepo) {
		t.Errorf("state %s", body)
	}
}

// ended is a task of the repository, requested and last changed at a time.
func ended(number int, step, cause string, started, changed time.Time) store.FlowTask {
	return store.FlowTask{Ref: ref(number), Step: step, Cause: cause, Started: started, Changed: changed}
}

func startedAt(at time.Time) string { return causeRhythm + at.Format(time.RFC3339Nano) }

func TestWhenARhythmIsDue(t *testing.T) {
	t.Parallel()
	// The rhythm was seen at start, 2 January 10:00.
	seen := []rhythmNote{{Note: noteSet, Repo: repo, At: start, Rhythm: &monthly}}
	first := jan(3, 2, 0)
	// Summer time begins on 31 March 2030: 02:00 is skipped, so it is 03:00.
	berlin := config.Rhythm{EveryDays: 1, At: "02:00", TimeZone: "Europe/Berlin"}
	march := func(day, hour int) time.Time { return time.Date(2030, 3, day, hour, 0, 0, 0, time.UTC) }
	other := ended(1, flow.StepDone, "", jan(5, 12, 0), jan(5, 13, 0))
	other.Ref.Repo = otherRepo
	upperCase := ended(1, flow.StepDone, "", jan(5, 12, 0), jan(5, 13, 0))
	upperCase.Ref.Repo = strings.ToUpper(repo)
	for name, c := range map[string]struct {
		kind   string
		rhythm config.Rhythm
		notes  []rhythmNote
		tasks  []store.FlowTask
		now    time.Time
		want   time.Time
	}{
		"never seen":              {flow.KindProjectReview, monthly, nil, nil, jan(20, 10, 0), jan(21, 2, 0)},
		"seen, before the first":  {flow.KindProjectReview, monthly, seen, nil, start, first},
		"a missed start stays":    {flow.KindProjectReview, monthly, seen, nil, start.Add(140 * day), first},
		"changed, not seen yet":   {flow.KindProjectReview, daily, seen, nil, jan(20, 10, 0), jan(21, 2, 0)},
		"removed and set anew":    {flow.KindProjectReview, monthly, append(slices.Clone(seen), rhythmNote{Note: noteSet, Repo: repo, At: jan(4, 0, 0)}, rhythmNote{Note: noteSet, Repo: repo, At: jan(60, 10, 0), Rhythm: &monthly}), nil, jan(60, 10, 0), jan(61, 2, 0)},
		"one by hand ended":       {flow.KindProjectReview, monthly, seen, []store.FlowTask{ended(1, flow.StepDone, "", jan(5, 12, 0), jan(5, 13, 0))}, jan(6, 0, 0), jan(33, 2, 0)},
		"the case of the name":    {flow.KindProjectReview, monthly, seen, []store.FlowTask{upperCase}, jan(6, 0, 0), jan(33, 2, 0)},
		"one of another":          {flow.KindProjectReview, monthly, seen, []store.FlowTask{other}, jan(6, 0, 0), first},
		"one by hand failed":      {flow.KindProjectReview, monthly, seen, []store.FlowTask{ended(1, flow.StepFailed, "", jan(2, 12, 0), jan(2, 13, 0))}, jan(6, 0, 0), first},
		"one by rhythm failed":    {flow.KindProjectReview, monthly, seen, []store.FlowTask{ended(1, flow.StepFailed, startedAt(first), first, jan(3, 3, 0))}, jan(4, 2, 0), jan(31, 2, 0)},
		"a late one counts anew":  {flow.KindProjectReview, monthly, seen, []store.FlowTask{ended(1, flow.StepDone, startedAt(jan(142, 10, 0)), jan(142, 10, 0), jan(142, 10, 0))}, jan(142, 11, 0), jan(170, 2, 0)},
		"one was skipped":         {flow.KindProjectReview, monthly, append(slices.Clone(seen), rhythmNote{Note: noteSkipped, Repo: repo, At: first}), nil, jan(4, 0, 0), jan(31, 2, 0)},
		"the latest of all":       {flow.KindProjectReview, monthly, append(slices.Clone(seen), rhythmNote{Note: noteSkipped, Repo: repo, At: jan(9, 2, 0)}), []store.FlowTask{ended(1, flow.StepDone, "", jan(5, 12, 0), jan(5, 13, 0))}, jan(10, 0, 0), jan(37, 2, 0)},
		"a review past midnight":  {flow.KindProjectReview, monthly, nil, []store.FlowTask{ended(1, flow.StepDone, "", jan(5, 23, 0), jan(6, 1, 0))}, jan(7, 0, 0), jan(34, 2, 0)},
		"a log kind by its start": {flow.KindObserve, daily, nil, []store.FlowTask{ended(1, flow.StepDone, "", jan(5, 23, 0), jan(6, 1, 0))}, jan(6, 1, 30), jan(6, 2, 0)},
		"a late one, each day":    {flow.KindObserve, daily, seen, []store.FlowTask{ended(1, flow.StepDone, startedAt(jan(3, 7, 0)), jan(3, 7, 0), jan(3, 8, 0))}, jan(3, 9, 0), jan(4, 2, 0)},
		"into summer time":        {flow.KindObserve, berlin, nil, []store.FlowTask{ended(1, flow.StepDone, "", march(30, 1), march(30, 1))}, march(30, 2), march(31, 1)},
		"in summer time":          {flow.KindObserve, berlin, nil, []store.FlowTask{ended(1, flow.StepDone, "", march(31, 1), march(31, 1))}, march(31, 2), march(32, 0)},
		"one of a pattern":        {flow.KindObserve, monthly, seen, []store.FlowTask{ended(1, flow.StepDone, causePattern+"1", jan(5, 12, 0), jan(5, 13, 0))}, jan(6, 0, 0), first},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newRhythmState(c.tasks...)
			for i, n := range c.notes {
				st.add(n, int64(i+1))
			}
			rh := config.RepoRhythm{Repo: repo, Rhythm: c.rhythm}
			if got := st.due(c.kind, rh, c.now); !got.Equal(c.want) {
				t.Errorf("due %s, want %s", got, c.want)
			}
			if starts, due := st.starts(c.kind, []config.RepoRhythm{rh}, c.now), !c.want.After(c.now); (len(starts) == 1) != due {
				t.Errorf("starts %+v, want one: %t", starts, due)
			}
		})
	}
}

func TestTheRhythmThatBecameDueFirstStartsFirst(t *testing.T) {
	t.Parallel()
	later := config.RepoRhythm{Repo: otherRepo, Rhythm: config.Rhythm{EveryWeeks: 4, At: "03:00", TimeZone: "UTC"}}
	sooner := config.RepoRhythm{Repo: repo, Rhythm: monthly}
	notYet := config.RepoRhythm{Repo: "GravionLabs/third", Rhythm: monthly}
	st := newRhythmState()
	st.add(rhythmNote{Note: noteSet, Repo: later.Repo, At: start, Rhythm: &later.Rhythm}, 1)
	st.add(rhythmNote{Note: noteSet, Repo: sooner.Repo, At: start, Rhythm: &sooner.Rhythm}, 2)
	st.add(rhythmNote{Note: noteSet, Repo: notYet.Repo, At: jan(5, 9, 0), Rhythm: &notYet.Rhythm}, 3)
	got := st.starts(flow.KindProjectReview, []config.RepoRhythm{later, notYet, sooner}, jan(5, 10, 0))
	want := []rhythmStart{{sooner, jan(3, 2, 0)}, {later, jan(3, 3, 0)}}
	if !slices.Equal(got, want) {
		t.Errorf("starts %+v, want %+v", got, want)
	}
}

func TestWhatIsNotedOfRhythmsThatChanged(t *testing.T) {
	t.Parallel()
	was := func(notes ...rhythmNote) rhythmState {
		st := newRhythmState()
		for i, n := range notes {
			st.add(n, int64(i+1))
		}
		return st
	}
	set, removed := rhythmNote{Note: noteSet, Repo: repo, Rhythm: &monthly}, rhythmNote{Note: noteSet, Repo: repo}
	listed := []config.RepoRhythm{{Repo: repo, Rhythm: monthly}}
	for name, c := range map[string]struct {
		st      rhythmState
		rhythms []config.RepoRhythm
		// want is the rhythm of the note, nil for a removal.
		notes int
		want  *config.Rhythm
	}{
		"first seen":      {was(), listed, 1, &monthly},
		"unchanged":       {was(set), listed, 0, nil},
		"changed":         {was(set), []config.RepoRhythm{{Repo: repo, Rhythm: daily}}, 1, &daily},
		"removed":         {was(set), nil, 1, nil},
		"removed before":  {was(set, removed), nil, 0, nil},
		"set again":       {was(set, removed), listed, 1, &monthly},
		"never set":       {was(), nil, 0, nil},
		"in another case": {was(set), []config.RepoRhythm{{Repo: strings.ToUpper(repo), Rhythm: monthly}}, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := c.st.changes(c.rhythms)
			if len(got) != c.notes {
				t.Fatalf("notes %+v, want %d", got, c.notes)
			}
			for _, n := range got {
				if n.Note != noteSet || n.Repo != repo || (n.Rhythm == nil) != (c.want == nil) || (c.want != nil && *n.Rhythm != *c.want) {
					t.Errorf("note %+v, want the rhythm %+v", n, c.want)
				}
			}
		})
	}
}

func TestWhatHoldsARhythmBack(t *testing.T) {
	t.Parallel()
	open := ended(5, "review", "", start, start)
	elsewhere := open
	elsewhere.Ref.Repo = otherRepo
	reached := &store.CostDay{LimitUSD: 1, SpentUSD: 2}
	for name, c := range map[string]struct {
		holds        rhythmHolds
		code, reason string
	}{
		"nothing":                       {rhythmHolds{}, "", ""},
		"a pause of the instance":       {rhythmHolds{pauses: store.Pauses{{}}}, protocol.RhythmPaused, "the instance is paused"},
		"a pause of the repository":     {rhythmHolds{pauses: store.Pauses{{Repo: repo}}}, protocol.RhythmPaused, "the repository is paused"},
		"a pause of another repository": {rhythmHolds{pauses: store.Pauses{{Repo: otherRepo}}}, "", ""},
		"an open task":                  {rhythmHolds{tasks: []store.FlowTask{open}}, protocol.RhythmOpen, open.Ref.String() + " still runs"},
		"an open task elsewhere":        {rhythmHolds{tasks: []store.FlowTask{elsewhere}}, "", ""},
		"a task that ended":             {rhythmHolds{tasks: []store.FlowTask{ended(5, flow.StepFailed, "", start, start)}}, "", ""},
		"10 open proposals":             {rhythmHolds{proposals: 10}, protocol.RhythmProposals, "10 proposals are open: close or finish some"},
		"9 open proposals":              {rhythmHolds{proposals: 9}, "", ""},
		"the cost limit of the day":     {rhythmHolds{day: reached}, protocol.RhythmDailyLimit, "the cost limit of the day is reached"},
		"below the limit of the day":    {rhythmHolds{day: &store.CostDay{LimitUSD: 3, SpentUSD: 2}}, "", ""},
		"a limit of the kind":           {rhythmHolds{costs: "too much"}, protocol.RhythmCostLimit, "too much: a start by hand with --allow-cost goes past it"},
		"a pause before all else": {rhythmHolds{pauses: store.Pauses{{}}, tasks: []store.FlowTask{open}, proposals: 10, day: reached, costs: "too much"},
			protocol.RhythmPaused, "the instance is paused"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c.holds.repo = repo
			if code, reason := c.holds.blocked(); code != c.code || reason != c.reason {
				t.Errorf("%q, %q; want %q, %q", code, reason, c.code, c.reason)
			}
		})
	}
}

func TestWhichCostLimitsRunsPass(t *testing.T) {
	t.Parallel()
	limits := CostLimits{RunCostUSD: 25, WeekCostUSD: 50}
	run := func(cost float64) store.TaskRun { return store.TaskRun{Ref: ref(1), CostUSD: cost} }
	aRun := ref(1).String() + " cost $30.00, more than $25.00 a run"
	for name, c := range map[string]struct {
		runs []store.TaskRun
		week float64
		want string
	}{
		"no run":                    {nil, 0, ""},
		"at both limits":            {[]store.TaskRun{run(25)}, 50, ""},
		"the last run":              {[]store.TaskRun{run(30)}, 30, aRun},
		"an earlier run":            {[]store.TaskRun{run(1), run(30)}, 31, ""},
		"the week":                  {[]store.TaskRun{run(20)}, 60, "the runs of the last 7 days cost $60.00, more than $50.00"},
		"the last run and the week": {[]store.TaskRun{run(30)}, 60, aRun + "; the runs of the last 7 days cost $60.00, more than $50.00"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := limits.passed(c.runs, c.week); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestADroppedTaskIsNoRunButItsCostCounts(t *testing.T) {
	t.Parallel()
	counted, week := countedRuns([]store.TaskRun{{Ref: ref(2), Step: flow.StepDropped, RecentUSD: 3}, {Ref: ref(1), Step: flow.StepDone, RecentUSD: 4}})
	if len(counted) != 1 || counted[0].Ref != ref(1) || week != 7 {
		t.Errorf("runs %+v, $%v", counted, week)
	}
}

func TestADueStartWaitsForTheOneThatRuns(t *testing.T) {
	t.Parallel()
	const waits = "it waits until x, which the dispatcher started by itself, has ended"
	for name, c := range map[string]struct {
		code, running string
		unread        bool
		want, reason  string
	}{
		"nothing":            {"", "", false, "", ""},
		"held back":          {protocol.RhythmPaused, "x", true, protocol.RhythmPaused, "why"},
		"another one runs":   {"", "x", true, protocol.RhythmWaiting, waits},
		"GitHub is not read": {"", "", true, protocol.RhythmUnread, "the dispatcher does not read GitHub"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			why := ""
			if c.code != "" {
				why = "why"
			}
			if code, reason := startBlocked(c.code, why, c.running, c.unread); code != c.want || reason != c.reason {
				t.Errorf("%q, %q; want %q, %q", code, reason, c.want, c.reason)
			}
		})
	}
	for name, c := range map[string]struct {
		task store.FlowTask
		want string
	}{
		"by a rhythm":        {ended(5, "review", startedAt(start), start, start), ref(5).String()},
		"by a pattern":       {ended(5, "review", causePattern+"1", start, start), ref(5).String()},
		"by hand":            {ended(5, "review", "", start, start), ""},
		"by a rhythm, ended": {ended(5, flow.StepDone, startedAt(start), start, start), ""},
	} {
		if got := newRhythmState(c.task).running(); got != c.want {
			t.Errorf("%s: %q runs, want %q", name, got, c.want)
		}
	}
}

func TestAReasonIsNotedOnceForAStart(t *testing.T) {
	t.Parallel()
	st := newRhythmState()
	st.add(rhythmNote{Note: noteHeld, Repo: repo, Due: jan(3, 2, 0), Code: protocol.RhythmWaiting, Reason: "x"}, 1)
	st.add(rhythmNote{Note: noteHeld, Repo: otherRepo, Due: jan(3, 2, 0), Code: protocol.RhythmOpen, Reason: "x"}, 2)
	for name, c := range map[string]struct {
		repo         string
		due          time.Time
		code, reason string
		want         bool
	}{
		"the same":                      {repo, jan(3, 2, 0), protocol.RhythmWaiting, "x", true},
		"it waits for another task":     {repo, jan(3, 2, 0), protocol.RhythmWaiting, "y", false},
		"another code":                  {repo, jan(3, 2, 0), protocol.RhythmPaused, "x", false},
		"another start":                 {repo, jan(31, 2, 0), protocol.RhythmWaiting, "x", false},
		"other words of the same code":  {otherRepo, jan(3, 2, 0), protocol.RhythmOpen, "y", true},
		"a repository without a reason": {"GravionLabs/third", jan(3, 2, 0), protocol.RhythmOpen, "x", false},
	} {
		start := rhythmStart{config.RepoRhythm{Repo: c.repo, Rhythm: monthly}, c.due}
		if got := st.heldBefore(start, c.code, c.reason); got != c.want {
			t.Errorf("%s: noted before %t, want %t", name, got, c.want)
		}
	}
}

func TestABaseWithoutACommitSinceTheLastReviewIsSkipped(t *testing.T) {
	t.Parallel()
	st := newRhythmState(
		ended(1, flow.StepDone, "", jan(3, 2, 0), jan(3, 3, 0)),
		ended(2, flow.StepDone, "", jan(4, 2, 0), jan(4, 3, 0)),
		ended(3, flow.StepFailed, "", jan(5, 2, 0), jan(5, 3, 0)),
	)
	st.reviewed = map[int]string{1: headA, 2: headB, 3: "c"}
	for commit, want := range map[string]string{headA: "", headB: "main has no commit since " + ref(2).String(), "c": ""} {
		if got := st.unchanged(repo, "main", commit); got != want {
			t.Errorf("at %s: %q, want %q", commit, got, want)
		}
	}
	if got := newRhythmState().unchanged(repo, "main", headA); got != "" {
		t.Errorf("without a review: %q", got)
	}
}

func TestTheStatusOfARhythm(t *testing.T) {
	t.Parallel()
	rh := config.RepoRhythm{Repo: repo, Rhythm: monthly}
	first := jan(3, 2, 0)
	seen := rhythmNote{Note: noteSet, Repo: repo, At: start, Rhythm: &monthly}
	unread := rhythmNote{Note: noteHeld, Repo: repo, Due: first, Code: protocol.RhythmUnread, Reason: "no answer"}
	for name, c := range map[string]struct {
		notes         []rhythmNote
		code          string
		now           time.Time
		due           time.Time
		want, skipped string
	}{
		"nothing holds it back":      {[]rhythmNote{seen}, "", start, first, "", ""},
		"what the loop noted":        {[]rhythmNote{seen, unread}, "", jan(3, 2, 1), first, protocol.RhythmUnread, ""},
		"what holds now comes first": {[]rhythmNote{seen, unread}, protocol.RhythmPaused, jan(3, 2, 1), first, protocol.RhythmPaused, ""},
		"a note of an earlier start": {[]rhythmNote{seen, unread, {Note: noteSkipped, Repo: repo, At: jan(3, 2, 5), Reason: "no commit"}},
			"", jan(4, 0, 0), jan(31, 2, 0), "", "no commit"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newRhythmState()
			for i, n := range c.notes {
				st.add(n, int64(i+1))
			}
			got := st.status(flow.KindProjectReview, rh, c.code, "", c.now)
			if got.Repo != repo || got.EveryWeeks != 4 || !got.NextDue.Equal(c.due) || got.Code != c.want || got.Skipped != c.skipped {
				t.Errorf("status %+v", got)
			}
		})
	}
}
