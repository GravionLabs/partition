package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func newPatternEnv(t *testing.T, of RoutineOptions) *proposeEnv {
	t.Helper()
	if of.PatternRepos == nil {
		of.PatternRepos = []string{repo}
	}
	// Proposals of reports are off: those of patterns need no other setting.
	of.ProposalRepos = []string{}
	return newProposeEnv(t, ReactorOptions{}, of)
}

// conflicted records the result of a session of an item with conflicts.
func (e *proposeEnv) conflicted(item int, files ...string) int64 {
	ref := ref(item)
	return e.event(store.SourceDispatcher, store.EventJobResult, &ref,
		map[string]any{"outcome": "succeeded", "result": map[string]any{"conflict_files": files}})
}

// fiveConflicts gives a file the conflicts of five sessions.
func (e *proposeEnv) fiveConflicts(file string) {
	for i := range 5 {
		e.conflicted(10+i, file)
	}
}

func (e *proposeEnv) observations() []store.FlowTask {
	e.t.Helper()
	tasks, err := e.store.FlowTasks(e.ctx, flow.KindObserve, flow.EventTaskRequested, flow.EventStepChanged)
	if err != nil {
		e.t.Fatal(err)
	}
	return tasks
}

func (e *proposeEnv) started(want int) {
	e.t.Helper()
	e.react()
	e.react()
	if got := e.observations(); len(got) != want {
		e.t.Fatalf("%d observations, want %d", len(got), want)
	}
}

func (e *proposeEnv) noticed(pattern string) []patternNote {
	e.t.Helper()
	all, err := patternNotes(e.ctx, e.store, repo)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []patternNote
	for _, n := range all {
		if n.Pattern == pattern {
			out = append(out, n)
		}
	}
	return out
}

// answer ends the session of the observation with one entry about an event.
func (e *proposeEnv) seen(position int64) {
	e.t.Helper()
	e.spendJob(e.take(), `{"entries":[`+entryJSON("improvement", "the cause", "two items change one list", position)+`]}`)
	e.react()
}

func (e *proposeEnv) spendJob(job *store.ClaimedJob, result string) {
	e.t.Helper()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: "succeeded", Summary: "Seen.", Result: json.RawMessage(result),
	}); err != nil {
		e.t.Fatal(err)
	}
}

func TestAnIdleInstanceLeadsToOneTaskWhereTheMostIsHeld(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, RoutineOptions{PatternRepos: []string{repo, "acme/other"}})
	position := e.event(store.SourceDispatcher, store.EventIdleStarted, nil,
		store.Idle{Since: e.clock.Now(), Repo: "acme/other", Number: 1, HoldsMost: repo})
	e.started(1)
	if got := e.observations()[0].Ref.Repo; got != repo {
		t.Fatalf("observed %s", got)
	}
	if got := e.noticed(patternIdle); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	// The idle time is of the instance: an entry may cite it, whatever
	// repository its largest holder is of.
	e.seen(position)
	e.created(1)
}

func TestTheRepositoryThatHoldsTheMostIsNamed(t *testing.T) {
	t.Parallel()
	got := holdsMost(idleHoldersOf("a/one", 2, "b/two", 3, "a/one", 2))
	if got != "a/one" {
		t.Errorf("got %q", got)
	}
	if got := holdsMost(idleHoldersOf("a/one", 0)); got != "" {
		t.Errorf("got %q, want none", got)
	}
}

func TestAPatternStartsOneTaskAndWritesOneProposal(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, RoutineOptions{})
	e.fiveConflicts("internal/a.go")
	e.started(1)
	job := e.take()
	for _, want := range []string{"<<<data pattern ", "pattern file_conflicts internal/a.go", "5 sessions", "items #10, #11", "files internal/a.go",
		"<<<data idle-times ", "<<<data waited-for-blockers "} {
		if !strings.Contains(job.Session.Prompt, want) {
			t.Errorf("the prompt has no %q:\n%s", want, job.Session.Prompt)
		}
	}
	position := e.noticed(patternFile)[0].position
	e.spendJob(job, `{"entries":[`+entryJSON("improvement", "the list", "two items change one list", position)+`,`+
		entryJSON("improvement", "another", "second entry", position)+`]}`)
	e.react()
	p := e.created(1)[0]
	if len(p.Labels) != 1 || p.Labels[0] != config.ProposalLabel {
		t.Errorf("labels %v", p.Labels)
	}
	for _, want := range []string{"5 sessions", "two items change one list", "Touches: internal/a.go"} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("the body has no %q:\n%s", want, p.Body)
		}
	}
	if strings.Contains(p.Body, "second entry") || strings.Contains(p.Body, "partition:ready") {
		t.Errorf("body:\n%s", p.Body)
	}
	e.react()
	e.created(1)
}

func TestAnObservationKnowsWhatWaitedAndWhenItWasIdle(t *testing.T) {
	t.Parallel()
	var blocked []store.BlockedIssue
	e := newPatternEnv(t, RoutineOptions{BlockedOf: func([]string) ([]store.BlockedIssue, []string) { return blocked, nil }})
	since := e.clock.Now()
	for number, step := range map[int]string{2: flow.StepHandover, 3: flow.StepMerged} {
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{
				Ref: ref(number), Owner: "owner", FlowName: "default", FlowVersion: latestDefault,
				Step: step, State: json.RawMessage(`{}`),
			})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	blocked = []store.BlockedIssue{{Ref: ref(5), Blockers: []string{fmt.Sprintf("%s#4", repo)}},
		{Ref: ref(6), Blockers: []string{fmt.Sprintf("%s#5", repo)}},
		{Ref: ref(7), Blockers: []string{fmt.Sprintf("%s#2", repo), fmt.Sprintf("%s#3", repo)}}}
	e.react()
	idle := e.event(store.SourceDispatcher, store.EventIdleStarted, nil, store.Idle{Since: since, Repo: repo, Number: 4})
	e.react()
	input := func() string {
		text, err := ObserveInput(e.ctx, e.store, repo, since.Add(-time.Hour), e.clock.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	other := e.event(store.SourceDispatcher, store.EventIdleEnded, nil, map[string]any{})
	e.event(store.SourceDispatcher, store.EventIdleStarted, nil, store.Idle{Since: since, Repo: "acme/secret", Number: 9})
	got := input()
	if strings.Contains(got, "acme/secret") || !strings.Contains(got, fmt.Sprintf("(event %d)", other)) {
		t.Errorf("idle times:\n%s", got)
	}
	for _, want := range []string{fmt.Sprintf("- event %d, idle from", idle), "#5 waits for " + repo + "#4 (not released)",
		"#6 waits for " + repo + "#5 (released, waits for blockers itself)",
		"#7 waits for " + repo + "#2 (handed over), " + repo + "#3 (merged but still open)"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	// What did not change is not written again, and what ended is said.
	e.react()
	blocked = nil
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventIssueWaiting); n != 6 {
		t.Errorf("%d events", n)
	}
	if got := input(); !strings.Contains(got, "#5 waits no more") {
		t.Errorf("input:\n%s", got)
	}
}

// idleHoldersOf are holders of a repository and the number each holds, in pairs.
func idleHoldersOf(pairs ...any) []protocol.ReadIdleHolder {
	var out []protocol.ReadIdleHolder
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, protocol.ReadIdleHolder{Repo: pairs[i].(string), Holds: pairs[i+1].(int)})
	}
	return out
}

// patternRepos are repositories that ask for patterns, off those switched off.
type patternRepos struct{ repos, off []string }

func (a patternRepos) PatternRepositories() []string { return a.repos }
func (a patternRepos) Accepting(repo string) bool    { return !slices.Contains(a.off, repo) }

func TestOnlyRepositoriesThatAskAndAreSwitchedOnAreLookedAt(t *testing.T) {
	t.Parallel()
	if got := patternRepositories(patternRepos{}); len(got) != 0 {
		t.Errorf("nobody asks: %v", got)
	}
	if got := patternRepositories(patternRepos{[]string{repo, otherRepo}, []string{repo}}); !slices.Equal(got, []string{otherRepo}) {
		t.Errorf("one is switched off: %v", got)
	}
}

// memoryPatterns are the patterns on a store in memory.
type memoryPatterns struct {
	*memoryStore
	watch patternWatch
	repos []string
	// comments are those written, down is why none can be.
	comments []string
	down     error
}

func newMemoryPatterns(t *testing.T) *memoryPatterns {
	t.Helper()
	m := &memoryPatterns{memoryStore: newMemoryStore(t), repos: []string{repo}}
	m.watch = patternWatch{store: m, limits: m.limits(), startTask: m.startTask, now: m.clock.Now, log: slog.New(slog.DiscardHandler), observing: &observations{},
		input: func(_ context.Context, _ string, since, now time.Time, lines []string) (string, error) {
			return fmt.Sprintf("%s to %s\n%s", since.Format(time.RFC3339), now.Format(time.RFC3339), strings.Join(lines, "\n")), nil
		},
		tracker: m}
	return m
}

func (m *memoryPatterns) CommentProposal(_ context.Context, repo string, issue int, mark, body string) error {
	if m.down == nil {
		m.comments = append(m.comments, fmt.Sprintf("%s#%d %s\n%s", repo, issue, mark, body))
	}
	return m.down
}

// started looks twice and compares the repositories of the observations.
func (m *memoryPatterns) started(want ...string) {
	m.t.Helper()
	for range 2 {
		if err := m.watch.run(m.t.Context(), m.repos); err != nil {
			m.t.Fatal(err)
		}
	}
	var got []string
	for _, t := range m.tasks {
		got = append(got, t.Ref.Repo)
	}
	if !slices.Equal(got, want) {
		m.t.Fatalf("observed %v, want %v", got, want)
	}
}

// conflicts gives a file of a repository the conflicts of n sessions.
func (m *memoryPatterns) conflicts(repo, file string, n int) {
	m.t.Helper()
	for i := range n {
		m.session(store.ItemRef{Repo: repo, Number: 10 + i}, map[string]any{"conflict_files": []string{file}})
	}
}

func (m *memoryPatterns) solves(item store.ItemRef, n int) {
	m.t.Helper()
	for range n {
		m.write(store.SourceDispatcher, flow.EventConflictSession, &item, map[string]any{"conflicts": 1})
	}
}

// proposed records the proposal of the last noticed pattern.
func (m *memoryPatterns) proposed(issue int) {
	m.t.Helper()
	last := m.events(EventPatternNoticed)
	var n patternNote
	m.read(last[len(last)-1], &n)
	m.write(store.SourceDispatcher, events.ProposalWritten, nil, proposalRecord{Repo: repo, Issue: issue, Entry: "task-1/9/1",
		Fingerprints: []string{n.fingerprint()}, Through: last[len(last)-1].Position, At: m.clock.Now()})
}

func TestAPatternIsNoticedOnceAndObservedWithItsFigures(t *testing.T) {
	t.Parallel()
	m := newMemoryPatterns(t)
	m.conflicts(repo, "a.go", 4)
	m.started()
	m.conflicts(repo, "a.go", 1)
	m.started(repo)
	noticed := m.events(EventPatternNoticed)
	if len(noticed) != 1 || noticed[0].Key != "pattern/gravionlabs/partition/31eba774b2282740e578d60f87a37a6a6b27b0359ab90540c39c5ee9f8a24a36/5" {
		t.Fatalf("noticed %+v", noticed)
	}
	got := m.requests[0]
	want := "2030-01-01T10:00:00Z to 2030-01-02T10:00:00Z\n- event 6, pattern file_conflicts a.go: " +
		"5 sessions of 24 hours had this file in their conflicts, of 4 items; items #10, #11, #12, #13; files a.go; events 1, 2, 3, 4, 5"
	if got.Kind != flow.KindObserve || got.Cause != "pattern/6" || got.Input != want {
		t.Errorf("request %+v, want the input %q", got, want)
	}
}

func TestWhatPatternsRestOnIsRead(t *testing.T) {
	t.Parallel()
	m := newMemoryPatterns(t)
	item, now := ref(7), start.Add(30*time.Hour)
	checks := func(item store.ItemRef, pull int, conclusion string) {
		m.write(events.SourceGitHub, events.ChecksCompleted, &item, events.Checks{Pull: pull, Conclusion: conclusion})
	}
	red := func(merges ...events.BaseMerge) int64 {
		return m.write(events.SourceGitHub, events.BaseRed, nil, events.RedBase{Repo: repo, Merges: merges})
	}
	red()
	m.write(store.SourceDispatcher, store.EventIdleStarted, nil, store.Idle{Repo: repo})
	m.session(item, map[string]any{"conflict_files": []string{"a.go"}})
	m.solves(item, 2)
	m.solves(ref(8), 1)
	checks(item, 3, events.ConclusionFailure)
	checks(item, 3, events.ConclusionSuccess)
	checks(item, 4, events.ConclusionFailure)
	m.to(now)
	m.solves(item, 2)
	redAt := red(events.BaseMerge{Pull: 3, Item: 7}, events.BaseMerge{Pull: 4, Item: 7}, events.BaseMerge{Pull: 5, Item: 9})
	idleAt := m.write(store.SourceDispatcher, store.EventIdleStarted, nil, store.Idle{Repo: otherRepo, Number: 1})
	f, err := readPatternFacts(t.Context(), m, repo, now)
	if err != nil {
		t.Fatal(err)
	}
	// Conflicts of a week, and what happened within a day. An item with a
	// session within the day has all of its history.
	if len(f.conflicts) != 1 || f.conflicts[0].item != item || !slices.Equal(f.conflicts[0].files, []string{"a.go"}) || !f.conflicts[0].at.Equal(start) {
		t.Errorf("conflicts %+v", f.conflicts)
	}
	if len(f.sessions) != 1 || f.sessions[0].item != item || len(f.sessions[0].events) != 4 {
		t.Errorf("sessions %+v", f.sessions)
	}
	if len(f.reds) != 1 || f.reds[0].position != redAt || len(f.idles) != 1 || f.idles[0].position != idleAt || f.idles[0].Number != 1 {
		t.Errorf("red %+v, idle %+v", f.reds, f.idles)
	}
	if want := (map[mergedPull]string{{7, 3}: events.ConclusionSuccess, {7, 4}: events.ConclusionFailure}); !maps.Equal(f.checks, want) {
		t.Errorf("checks %v, want %v", f.checks, want)
	}
}

func TestWhatIsAPattern(t *testing.T) {
	t.Parallel()
	conflicts := func(n int, at time.Time, files ...string) (out []conflictFact) {
		for i := range n {
			out = append(out, conflictFact{int64(i + 1), ref(10 + i), at, files})
		}
		return out
	}
	ofTask := conflicts(5, start, "a.go")
	ofTask[0].item.Kind = store.KindTask
	green := map[mergedPull]string{{7, 3}: events.ConclusionSuccess, {8, 4}: events.ConclusionFailure}
	red := func(name string, change func(*events.RedBase)) patternFacts {
		of := events.RedBase{Repo: name, Branch: "main", Commit: headA, Failed: []events.FailedCheck{{Name: "verify"}, {Name: "lint"}},
			Merges: []events.BaseMerge{{Pull: 3, Item: 7}}}
		change(&of)
		return patternFacts{checks: green, reds: []redFact{{20, of}}}
	}
	as := func(*events.RedBase) {}
	merged := func(merges ...events.BaseMerge) func(*events.RedBase) {
		return func(r *events.RedBase) { r.Merges = merges }
	}
	idle := func(of store.Idle) patternFacts {
		of.Since = start
		return patternFacts{idles: []idleFact{{30, of}}}
	}
	const (
		file     = "pattern file_conflicts a.go: 5 sessions of 24 hours had this file in their conflicts, of "
		redLine  = "- event 0, pattern red_base main: lint, verify: the base turned red at " + headA + " after 1 commit whose own checks were green; items #7; events 20"
		idleLine = "- event 0, pattern idle idle: the instance was idle from 2030-01-02T10:00:00Z and items of this repository held up the most"
	)
	for name, c := range map[string]struct {
		facts patternFacts
		want  []string
	}{
		"nothing":                 {patternFacts{}, nil},
		"a file of 4 sessions":    {patternFacts{conflicts: conflicts(4, start, "a.go")}, nil},
		"a file of 5 sessions":    {patternFacts{conflicts: conflicts(5, start, "a.go")}, []string{"- event 0, " + file + "5 items; items #10, #11, #12, #13, #14; files a.go; events 1, 2, 3, 4, 5"}},
		"a session of a task":     {patternFacts{conflicts: ofTask}, []string{"- event 0, " + file + "4 items; items #11, #12, #13, #14; files a.go; events 1, 2, 3, 4, 5"}},
		"one is older than a day": {patternFacts{conflicts: append(conflicts(4, start, "a.go"), conflicts(1, start.Add(-25*time.Hour), "a.go")...)}, nil},
		"an item of 2 sessions":   {patternFacts{sessions: []sessionFact{{ref(7), []int64{1, 2}}}}, nil},
		"an item of 3 sessions, its files also from before": {
			patternFacts{sessions: []sessionFact{{ref(10), []int64{1, 2, 3}}}, conflicts: conflicts(2, start.Add(-3*day), "b.go", "a.go")},
			[]string{"- event 0, pattern item_conflicts 10: item #10 got 3 sessions that solve conflicts; items #10; files b.go, a.go; events 1, 2, 3"}},
		"a red base after green checks":      {red(repo, as), []string{redLine}},
		"the case of the repository":         {red(strings.ToUpper(repo), as), []string{redLine}},
		"a red base of another repository":   {red(otherRepo, as), nil},
		"its checks had failed":              {red(repo, merged(events.BaseMerge{Pull: 4, Item: 8})), nil},
		"the checks of one of two failed":    {red(repo, merged(events.BaseMerge{Pull: 3, Item: 7}, events.BaseMerge{Pull: 4, Item: 8})), nil},
		"no checks are known":                {red(repo, merged(events.BaseMerge{Pull: 5, Item: 7})), nil},
		"pushed directly":                    {red(repo, merged(events.BaseMerge{Commit: headA})), nil},
		"no merge":                           {red(repo, merged()), nil},
		"the last green is not known":        {red(repo, func(r *events.RedBase) { r.GreenUnknown = true }), nil},
		"idle, by an item of the repository": {idle(store.Idle{Repo: repo, Number: 4}), []string{idleLine + "; items #4; events 30"}},
		"idle, the most is held here":        {idle(store.Idle{Repo: otherRepo, Number: 4, HoldsMost: repo}), []string{idleLine + "; events 30"}},
		"idle, the most is held elsewhere":   {idle(store.Idle{Repo: repo, Number: 4, HoldsMost: otherRepo}), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, n := range c.facts.patterns(repo, start) {
				if n.Repo != repo || !n.At.Equal(start) {
					t.Errorf("note %+v", n)
				}
				got = append(got, patternLine(n))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

// note is a pattern of a file, noticed at a position and time.
func note(position int64, file string, at time.Time) patternNote {
	return patternNote{Repo: repo, Pattern: patternFile, Subject: file, At: at, Events: []int64{position - 1}, position: position}
}

func noted(of ...patternNote) noticedPatterns {
	out := noticedPatterns{}
	for _, n := range of {
		out[n.position] = n
	}
	return out
}

func TestAPatternIsNoticedAgainOnlyAfterSomethingHappened(t *testing.T) {
	t.Parallel()
	notes := noted(note(5, "a.go", start), note(9, "a.go", start))
	same, more, other := note(9, "a.go", start), note(12, "a.go", start), note(3, "b.go", start)
	if got := notes.fresh([]patternNote{same, more, other}); len(got) != 2 || got[0].position != 12 || got[1].position != 3 {
		t.Errorf("fresh %+v", got)
	}
}

func TestWhenAnObservationOfAPatternIsDue(t *testing.T) {
	t.Parallel()
	now := start.Add(20 * day)
	first, again := note(5, "a.go", start), note(50, "a.go", now)
	fp := first.fingerprint()
	proposal := func(open, declined bool, closed int64) proposalLog {
		return proposalLog{marks: map[int]events.ProposalMark{1: {Entry: "task-1/9/1", Fingerprints: []string{fp}}},
			open: map[int]bool{1: open}, declined: map[int]bool{1: declined}, closed: map[int]int64{1: closed}}
	}
	task := func(step, cause string, ago time.Duration) []store.FlowTask {
		return []store.FlowTask{ended(1, step, cause, now.Add(-ago), now.Add(-ago))}
	}
	elsewhere := task("work", "pattern/5", day)
	elsewhere[0].Ref.Repo = otherRepo
	for name, c := range map[string]struct {
		latest patternNote
		log    proposalLog
		tasks  []store.FlowTask
		want   bool
	}{
		"never observed":                         {first, proposalLog{}, nil, true},
		"its observation runs":                   {again, proposalLog{}, task("work", "pattern/5", 9*day), false},
		"one of another pattern runs":            {first, proposalLog{}, task("work", "pattern/6", day), true},
		"one of a rhythm runs":                   {first, proposalLog{}, task("work", startedAt(start), day), true},
		"one of another repository":              {first, proposalLog{}, elsewhere, true},
		"observed without a proposal":            {first, proposalLog{}, task(flow.StepDone, "pattern/5", 9*day), false},
		"noticed again within 7 days":            {again, proposalLog{}, task(flow.StepDone, "pattern/4,5", 7*day-time.Second), false},
		"noticed again after 7 days":             {again, proposalLog{}, task(flow.StepDone, "pattern/4,5", 7*day), true},
		"its proposal is open":                   {again, proposal(true, false, 0), task(flow.StepDone, "pattern/5", 9*day), false},
		"its proposal was declined":              {again, proposal(false, true, 20), task(flow.StepDone, "pattern/5", 9*day), false},
		"its proposal was completed":             {first, proposal(false, false, 20), task(flow.StepDone, "pattern/5", 9*day), false},
		"noticed after its proposal was done":    {again, proposal(false, false, 20), task(flow.StepDone, "pattern/5", day), true},
		"a proposal of another task, then again": {again, proposal(false, false, 20), []store.FlowTask{ended(2, flow.StepDone, "pattern/5", now.Add(-day), now)}, false},
	} {
		if got := patternDue(c.latest, c.log, c.tasks, noted(first, note(6, "b.go", start), again), now); got != c.want {
			t.Errorf("%s: due %t, want %t", name, got, c.want)
		}
	}
}

func TestThePatternNoticedFirstIsObservedFirst(t *testing.T) {
	t.Parallel()
	item := note(7, "7", start)
	item.Pattern = patternItem
	now := start.Add(day)
	got := noted(note(9, "b.go", now), item, note(5, "a.go", start.Add(time.Hour)), note(8, "a.go", now)).due(proposalLog{}, nil, now)
	// The patterns of an item come first, so those of files wait.
	if patternCause(got) != "pattern/7" {
		t.Errorf("cause %s", patternCause(got))
	}
	got = noted(note(9, "b.go", now), note(5, "a.go", start)).due(proposalLog{}, nil, now)
	if patternCause(got) != "pattern/5,9" {
		t.Errorf("cause %s", patternCause(got))
	}
	if got := noted().due(proposalLog{}, nil, now); len(got) != 0 {
		t.Errorf("nothing noticed: %+v", got)
	}
	// The evidence of the oldest is a day old when it is noticed.
	for ago, want := range map[time.Duration]time.Duration{0: day, 2 * day: 3 * day, 9 * day: 7 * day} {
		if since := patternPeriod([]patternNote{note(9, "b.go", now), note(5, "a.go", now.Add(-ago))}, now); now.Sub(since) != want {
			t.Errorf("noticed %s ago: a period of %s, want %s", ago, now.Sub(since), want)
		}
	}
}

func TestWhenACommentOnAProposalIsDue(t *testing.T) {
	t.Parallel()
	now := start.Add(day)
	fp := note(1, "a.go", start).fingerprint()
	log := func(open bool) proposalLog {
		return proposalLog{open: map[int]bool{4: open}, marks: map[int]events.ProposalMark{4: {Fingerprints: []string{fp, note(1, "b.go", start).fingerprint()}}},
			patterns: map[int]patternComments{4: {Issue: 4, Through: 5, At: start}}}
	}
	commented := func(repo string, issue int, through int64, ago time.Duration) []patternComments {
		return []patternComments{{Repo: repo, Issue: issue, Through: through, At: now.Add(-ago)}}
	}
	news := noted(note(5, "a.go", start), note(9, "a.go", now), note(7, "b.go", now))
	for name, c := range map[string]struct {
		log     proposalLog
		written []patternComments
		notes   noticedPatterns
		now     time.Time
		through []int64
	}{
		"new figures a day after it was written":  {log(true), nil, news, now, []int64{7, 9}},
		"within a day":                            {log(true), nil, news, now.Add(-time.Second), nil},
		"nothing new":                             {log(true), nil, noted(note(5, "a.go", start)), now, nil},
		"the proposal is closed":                  {log(false), nil, news, now, nil},
		"another pattern":                         {log(true), nil, noted(note(9, "c.go", now)), now, nil},
		"a comment within the last day":           {log(true), commented(repo, 4, 7, time.Hour), news, now, nil},
		"a comment of a day ago holds a part":     {log(true), commented(strings.ToUpper(repo), 4, 7, day), news, now, []int64{9}},
		"a comment of a day ago holds everything": {log(true), commented(repo, 4, 9, day), news, now, nil},
		"a comment in another repository":         {log(true), commented(otherRepo, 4, 9, time.Hour), news, now, []int64{7, 9}},
		"a comment on an issue without a pattern": {log(true), commented(repo, 8, 9, time.Hour), news, now, []int64{7, 9}},
	} {
		var through []int64
		for _, due := range patternCommentsDue(repo, c.log, c.written, c.notes.latest(), c.now) {
			if due.issue != 4 {
				t.Errorf("%s: a comment on #%d", name, due.issue)
			}
			for _, n := range due.news {
				through = append(through, n.position)
			}
		}
		if !slices.Equal(through, c.through) {
			t.Errorf("%s: %v, want %v", name, through, c.through)
		}
	}
}

// A comment that failed is tried again, and one that was written is not
// written twice.
func TestAnOpenProposalGetsNewFiguresOnce(t *testing.T) {
	t.Parallel()
	m := newMemoryPatterns(t)
	m.conflicts(repo, "a.go", 5)
	m.started(repo)
	m.end(flow.StepDone, 0)
	m.proposed(4)
	m.clock.Advance(time.Hour)
	m.conflicts(repo, "a.go", 1)
	m.started(repo)
	m.down = errors.New("down")
	m.clock.Advance(23 * time.Hour)
	m.started(repo)
	if n := len(m.events(EventPatternCommented)); n != 0 {
		t.Fatalf("%d comments are recorded that failed", n)
	}
	m.down = nil
	m.started(repo)
	m.started(repo)
	written := m.events(EventPatternCommented)
	if len(m.comments) != 1 || len(written) != 1 {
		t.Fatalf("comments %q, %d recorded", m.comments, len(written))
	}
	through := m.events(EventPatternNoticed)[1].Position
	if want := fmt.Sprintf("%s#4 <!-- partition:pattern through=%d -->\nThe partition dispatcher noticed this pattern again.", repo, through); !strings.HasPrefix(m.comments[0], want) ||
		!strings.Contains(m.comments[0], "6 sessions") {
		t.Errorf("comment %q, want %q", m.comments[0], want)
	}
	if want := fmt.Sprintf("pattern-commented/%s#4/%d", repo, through); written[0].Key != want {
		t.Errorf("key %s, want %s", written[0].Key, want)
	}
}

func TestAPatternThatIsHeldBackStaysDue(t *testing.T) {
	t.Parallel()
	m := newMemoryPatterns(t)
	m.pause("", "")
	m.conflicts(repo, "a.go", 5)
	m.started()
	// Days later the evidence is out of the window, the pattern is still due.
	m.clock.Advance(3 * day)
	m.unpause("")
	m.started(repo)
	if got := m.requests[0].Input; !strings.HasPrefix(got, "2030-01-01T10:00:00Z to 2030-01-05T10:00:00Z\n") {
		t.Errorf("input %q", got)
	}
}

func TestAHeldBackPatternStaysDueAtTheCostLimit(t *testing.T) {
	t.Parallel()
	m := newMemoryPatterns(t)
	m.conflicts(repo, "a.go", 5)
	m.started(repo)
	// A run past the limit of a run holds the next one back.
	m.end(flow.StepDone, 1000)
	m.solves(ref(7), 3)
	m.started(repo)
	// A person goes past the limit with a cheap run; then the pattern starts.
	m.clock.Advance(8 * day)
	if _, _, err := m.startTask(t.Context(), TaskRequest{Kind: flow.KindObserve, Repo: repo}); err != nil {
		t.Fatal(err)
	}
	m.end(flow.StepDone, 0.1)
	m.started(repo, repo, repo)
}

func TestARefusedObservationOfAPatternStaysDue(t *testing.T) {
	t.Parallel()
	m := newMemoryPatterns(t)
	m.conflicts(repo, "a.go", 5)
	m.refuse = errors.New("no policy")
	m.started()
	m.refuse = nil
	m.started(repo)
}

func TestOneObservationOfAPatternRunsAtATimeInTheInstance(t *testing.T) {
	t.Parallel()
	m := newMemoryPatterns(t)
	m.repos = []string{strings.ToUpper(repo), otherRepo}
	m.conflicts(repo, "a.go", 5)
	m.conflicts(otherRepo, "b.go", 5)
	m.solves(ref(7), 3)
	m.started(repo)
	m.end(flow.StepDone, 0)
	m.started(repo, repo)
	m.end(flow.StepDone, 0)
	m.started(repo, repo, otherRepo)
}

func TestTheObservationOfAPatternHoldsBackARhythmOfAnotherRepository(t *testing.T) {
	t.Parallel()
	m, rhythms := newMemoryPatterns(t), newMemoryRhythms(t)
	rhythms.memoryStore = m.memoryStore
	rhythms.schedule.store, rhythms.schedule.limits = m, m.limits()
	rhythms.schedule.startTask, rhythms.schedule.now = m.startTask, m.clock.Now
	rhythms.others[flow.KindObserve] = []config.RepoRhythm{{Repo: otherRepo, Rhythm: daily}}
	rhythms.at(flow.KindObserve, start)
	m.session(store.ItemRef{Repo: otherRepo, Number: 1}, nil)
	m.conflicts(repo, "a.go", 5)
	m.started(repo)
	// The rhythm is due while the observation of the pattern runs.
	if n := rhythms.at(flow.KindObserve, start.Add(day)); n != 1 {
		t.Fatalf("%d observations while one runs", n)
	}
	m.end(flow.StepDone, 0)
	rhythms.at(flow.KindObserve, start.Add(day))
	m.started(repo, otherRepo)
}
