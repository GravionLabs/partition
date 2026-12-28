package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func newPatternEnv(t *testing.T, opts ReactorOptions) *proposeEnv {
	t.Helper()
	if opts.PatternRepos == nil {
		opts.PatternRepos = []string{repo}
	}
	// Proposals of reports are off: those of patterns need no other setting.
	opts.ProposalRepos = []string{}
	return newProposeEnv(t, opts)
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

// threeSessions gives an item the conflict sessions of a pattern.
func (e *proposeEnv) threeSessions(item int) {
	ref := ref(item)
	for n := range 3 {
		e.event(store.SourceDispatcher, flow.EventConflictSession, &ref, map[string]any{"conflicts": n + 1})
	}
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

func TestTheThirdConflictSessionOfAnItemIsAPattern(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	item := ref(7)
	session := func(n int) {
		e.event(store.SourceDispatcher, flow.EventConflictSession, &item, map[string]any{"conflicts": n})
	}
	session(1)
	session(2)
	e.started(0)
	session(3)
	e.started(1)
	n := e.noticed(patternItem)
	if len(n) != 1 || n[0].Items[0] != 7 || len(n[0].Events) != 3 {
		t.Fatalf("%+v", n)
	}
}

// The counter of an item starts anew when it is given back or accepted again.
func TestTheConflictSessionsOfAnItemCountWhenItsCounterStartsAnew(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	item := ref(7)
	session := func(n int) {
		e.event(store.SourceDispatcher, flow.EventConflictSession, &item, map[string]any{"conflicts": n})
	}
	session(1)
	session(2)
	e.started(0)
	session(1)
	e.started(1)
	if n := e.noticed(patternItem); len(n) != 1 || len(n[0].Events) != 3 {
		t.Fatalf("%+v", n)
	}
}

func TestAFileInTheConflictsOfFiveSessionsIsAPattern(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	for i := range 4 {
		e.conflicted(10+i, "a.go")
	}
	e.started(0)
	e.conflicted(20, "a.go", "b.go")
	e.started(1)
	n := e.noticed(patternFile)
	if len(n) != 1 || n[0].Files[0] != "a.go" || len(n[0].Events) != 5 || len(n[0].Items) != 5 {
		t.Fatalf("%+v", n)
	}
}

func TestConflictsOlderThanADayDoNotCount(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	for i := range 4 {
		e.conflicted(10+i, "a.go")
	}
	e.clock.Advance(25 * time.Hour)
	e.conflicted(20, "a.go")
	e.started(0)
}

func TestARedBaseAfterGreenChecksIsAPattern(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		conclusion string
		merge      events.BaseMerge
		want       int
	}{
		"green":           {events.ConclusionSuccess, events.BaseMerge{Commit: headA, Pull: 3, Item: 7}, 1},
		"checks failed":   {events.ConclusionFailure, events.BaseMerge{Commit: headA, Pull: 3, Item: 7}, 0},
		"pushed directly": {events.ConclusionSuccess, events.BaseMerge{Commit: headA}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPatternEnv(t, ReactorOptions{})
			item := ref(7)
			e.event(events.SourceGitHub, events.ChecksCompleted, &item, events.Checks{Pull: 3, Head: headA, Conclusion: c.conclusion})
			e.event(events.SourceGitHub, events.BaseRed, nil, events.RedBase{Repo: repo, Branch: "main", Commit: headA,
				Failed: []events.FailedCheck{{Name: "verify"}}, Merges: []events.BaseMerge{c.merge}})
			e.started(c.want)
			if got := e.noticed(patternRed); len(got) != c.want {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestAnIdleInstanceLeadsToOneTaskWhereTheMostIsHeld(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{PatternRepos: []string{repo, "acme/other"}})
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

func TestAPatternOfARepositoryThatDoesNotAskStartsNothing(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{PatternRepos: []string{}})
	e.fiveConflicts("a.go")
	e.started(0)
}

func TestAPatternStartsOneTaskAndWritesOneProposal(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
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

func TestAnOpenProposalGetsTheFiguresOnceADay(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	e.fiveConflicts("a.go")
	e.started(1)
	e.seen(e.noticed(patternFile)[0].position)
	number := e.created(1)[0].Number

	e.clock.Advance(time.Hour)
	e.conflicted(30, "a.go")
	e.started(1)
	if got := e.issues.ProposalComments(number); len(got) != 0 {
		t.Fatalf("commented within a day: %v", got)
	}
	e.clock.Advance(23 * time.Hour)
	e.started(1)
	got := e.issues.ProposalComments(number)
	if len(got) != 1 || !strings.Contains(got[0], "6 sessions") {
		t.Fatalf("comments %v", got)
	}
	// Nothing new: nothing is added, however long it takes.
	e.clock.Advance(48 * time.Hour)
	e.started(1)
	if got := e.issues.ProposalComments(number); len(got) != 1 {
		t.Fatalf("comments %v", got)
	}
	e.created(1)
}

func TestADeclinedPatternIsNotProposedAgain(t *testing.T) {
	t.Parallel()
	for reason, want := range map[string]int{"not_planned": 1, "completed": 2} {
		t.Run(reason, func(t *testing.T) {
			e := newPatternEnv(t, ReactorOptions{})
			e.fiveConflicts("a.go")
			e.started(1)
			e.seen(e.noticed(patternFile)[0].position)
			number := e.created(1)[0].Number
			e.issues.CloseProposal(number, reason, e.clock.Now())
			e.clock.Advance(10 * time.Minute)
			e.started(1)
			e.clock.Advance(8 * 24 * time.Hour)
			e.fiveConflicts("a.go")
			e.started(want)
		})
	}
}

func TestAPatternWithoutAProposalIsNotObservedAgainAtOnce(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	e.fiveConflicts("a.go")
	e.started(1)
	e.spendJob(e.take(), `{"entries":[]}`)
	e.react()
	e.conflicted(30, "a.go")
	e.started(1)
	e.clock.Advance(8 * 24 * time.Hour)
	e.fiveConflicts("a.go")
	e.started(2)
}

func TestAPatternThatIsHeldBackStaysDue(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	if _, _, err := e.store.Pause(e.ctx, "", "a test", "alice"); err != nil {
		t.Fatal(err)
	}
	e.fiveConflicts("a.go")
	e.started(0)
	// Days later the evidence is out of the window, the pattern is still due.
	e.clock.Advance(3 * 24 * time.Hour)
	if _, _, err := e.store.Unpause(e.ctx, "", "alice"); err != nil {
		t.Fatal(err)
	}
	e.started(1)
}

func TestOneObservationOfAPatternRunsAtATime(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	e.fiveConflicts("a.go")
	e.started(1)
	e.threeSessions(7)
	e.started(1)
	e.seen(e.noticed(patternFile)[0].position)
	e.started(2)
}

// bothConfigured gives the policy of a task in repo and in otherRepo.
func bothConfigured(r, kind string) (flow.Policy, error) {
	if r == otherRepo {
		r = repo
	}
	return configured(r, kind)
}

// observed are the repositories of the observations, oldest first.
func (e *proposeEnv) observed() []string {
	var out []string
	for _, t := range e.observations() {
		out = append(out, t.Ref.Repo)
	}
	return out
}

func TestOneObservationOfAPatternRunsAtATimeInTheInstance(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{PatternRepos: []string{repo, otherRepo}, TaskPolicy: bothConfigured})
	e.fiveConflicts("a.go")
	for i := range 5 {
		e.event(store.SourceDispatcher, store.EventJobResult, &store.ItemRef{Repo: otherRepo, Number: 10 + i},
			map[string]any{"outcome": "succeeded", "result": map[string]any{"conflict_files": []string{"b.go"}}})
	}
	e.started(1)
	if got := e.observed(); !slices.Equal(got, []string{repo}) {
		t.Fatalf("observed %v", got)
	}
	e.seen(e.noticed(patternFile)[0].position)
	e.started(2)
	if got := e.observed(); !slices.Equal(got, []string{repo, otherRepo}) {
		t.Fatalf("observed %v", got)
	}
}

func TestTheObservationOfAPatternHoldsBackARhythmOfAnotherRepository(t *testing.T) {
	t.Parallel()
	var e *proposeEnv
	reviews := []config.RepoRhythm{}
	others := map[string][]config.RepoRhythm{flow.KindObserve: {{Repo: otherRepo, Rhythm: daily}}}
	e = newPatternEnv(t, ReactorOptions{TaskPolicy: bothConfigured, Repositories: func() ReactorRepositories {
		return rhythmRepos{fixedReactor{e.reactor}, &reviews, others}
	}})
	e.event(store.SourceDispatcher, store.EventJobResult, &store.ItemRef{Repo: otherRepo, Number: 1},
		map[string]any{"outcome": "succeeded"})
	e.fiveConflicts("a.go")
	e.started(1)
	// The rhythm is due while the observation of the pattern runs.
	e.clock.Advance(24 * time.Hour)
	e.started(1)
	e.seen(e.noticed(patternFile)[0].position)
	e.started(2)
	if got := e.observed(); !slices.Equal(got, []string{repo, otherRepo}) {
		t.Fatalf("observed %v", got)
	}
}

func TestAnObservationKnowsWhatWaitedAndWhenItWasIdle(t *testing.T) {
	t.Parallel()
	var blocked []store.BlockedIssue
	e := newPatternEnv(t, ReactorOptions{BlockedOf: func([]string) ([]store.BlockedIssue, []string) { return blocked, nil }})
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

// A pattern's observation is about its pattern: the next one of a rhythm or a
// person looks at its period as if it had not run.
func TestTheObservationOfAPatternMovesNoPeriod(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	e.fiveConflicts("a.go")
	e.started(1)
	e.seen(e.noticed(patternFile)[0].position)
	now := e.clock.Now().Add(time.Hour)
	since, err := ObserveSince(e.ctx, e.store, repo, config.Rhythm{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := now.Add(-7 * 24 * time.Hour); !since.Equal(want) {
		t.Errorf("since %s, want %s", since, want)
	}
	rhythm := config.RepoRhythm{Repo: repo, Rhythm: daily}
	st, err := loadRhythms(e.ctx, e.store, flow.KindObserve)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := st.due(flow.KindObserve, rhythm, now), daily.First(now); !got.Equal(want) {
		t.Errorf("due %s, want %s", got, want)
	}
}

func TestAHeldBackPatternStaysDueAtTheCostLimit(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	e.fiveConflicts("a.go")
	e.started(1)
	// A run past the limit of a run holds the next one back.
	cost := 1000.0
	job := e.take()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: "succeeded", Summary: "Seen.", Result: json.RawMessage(`{"entries":[]}`), Usage: &protocol.Usage{CostUSD: &cost},
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.threeSessions(7)
	e.started(1)
	// A person goes past the limit with a cheap run; then the pattern, still
	// due, starts.
	e.clock.Advance(8 * 24 * time.Hour)
	ref, err := e.observe(true, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	job = e.take()
	if job.Item != ref {
		t.Fatalf("claimed %s", job.Item)
	}
	e.spendJob(job, `{"entries":[]}`)
	e.react()
	e.started(3)
}

// A comment that failed is tried again, and one that was written is not
// written twice.
func TestAFailedCommentOfAPatternIsTriedAgain(t *testing.T) {
	t.Parallel()
	e := newPatternEnv(t, ReactorOptions{})
	e.fiveConflicts("a.go")
	e.started(1)
	e.seen(e.noticed(patternFile)[0].position)
	number := e.created(1)[0].Number
	e.clock.Advance(25 * time.Hour)
	e.fiveConflicts("a.go")
	e.tracker.Fail(errors.New("down"))
	e.react()
	e.tracker.Fail(nil)
	e.started(1)
	e.started(1)
	if got := e.issues.ProposalComments(number); len(got) != 1 {
		t.Fatalf("comments %v", got)
	}
}
