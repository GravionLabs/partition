package dispatcher

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// passCalls are the calls of the functions of a pass: the timers, the items and
// the merge trains, with the reads that find the items.
var passCalls = map[string][]string{
	"pass": {"r.now", "r.now().Sub", "errors.Join", "r.processAll", "r.trainDriver", "r.trainDriver().run", "r.log.Warn", "r.passed.Store"},
	"processAll": {
		"r.fireTimers", "r.store.ItemsBehind", "r.store.OpenRequests", "r.store.OpenWrites", "r.writeWaits", "r.processItem",
		"r.log.Error", "ref.String", "errors.Join", "fmt.Errorf", "slices.Concat", "slices.Contains", "slices.DeleteFunc", "append",
	},
}

// recurringSteps are the calls of the functions of a pass that passCalls does
// not name, in the source of reactor.go.
func recurringSteps(t *testing.T, source string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "reactor.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	seen := 0
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok || f.Recv == nil || passCalls[f.Name.Name] == nil {
			continue
		}
		seen++
		ast.Inspect(f.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if name := gotypes.ExprString(call.Fun); !slices.Contains(passCalls[f.Name.Name], name) {
					found = append(found, f.Name.Name+" calls "+name)
				}
			}
			return true
		})
	}
	if seen != len(passCalls) {
		t.Fatalf("%d of the %d functions of a pass are in the source", seen, len(passCalls))
	}
	return found
}

func TestTheLoopHasNoRecurringStep(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("reactor.go")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, step := range recurringSteps(t, source) {
		t.Errorf("%s: the loop only fires timers and handles items. Add a routine for recurring work, in the file of its work and in routines.go (ADR 0026); only a call that handles items goes into passCalls", step)
	}

	const timers = "r.fireTimers(ctx)"
	if strings.Count(source, timers) != 1 {
		t.Fatalf("%s is not once in reactor.go", timers)
	}
	for _, step := range []string{"r.noteWaits(ctx)", "baseMoves{store: r.store}.run(ctx)", "startRhythms(ctx, r)"} {
		with := strings.Replace(source, timers, "errors.Join("+timers+", "+step+")", 1)
		if got := recurringSteps(t, with); len(got) != 1 {
			t.Errorf("with %s in processAll: %q, want that one", step, got)
		}
	}
}

// due runs a routine by its interval alone, as when the notification of an event
// was lost.
func (e *reactEnv) due(name string) {
	e.t.Helper()
	for _, one := range e.reactor.runner.list {
		if one.name == name {
			if err := e.reactor.runner.runDue(e.ctx, one, false); err != nil {
				e.t.Fatal(err)
			}
			return
		}
	}
	e.t.Fatalf("no routine %s", name)
}

func TestAWaitingMergeLearnsWithinASweepThatItsBaseMoved(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.waiting(7, 12)
	e.due("base-moves")
	e.mergedByHand(99, "main")
	e.clock.Advance(30 * time.Second)
	e.due("base-moves")
	if n := e.events(flow.EventBaseMoved); n != 1 {
		t.Fatalf("%d notes 30 s after the merge, want one", n)
	}

	reads := e.events(flow.EventPullRead)
	// An event wakes the routine before that: the sweep is an hour and the clock
	// stands still.
	e.reactor.sweep = time.Hour
	e.newRoutines()
	ctx, cancel := context.WithCancel(e.ctx)
	ended := make(chan struct{})
	go func() { defer close(ended); e.reactor.Run(ctx) }()
	defer func() { cancel(); <-ended }()
	// The item reads its pull request for each note.
	read := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); e.events(flow.EventPullRead) < want; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%d notes and %d reads, want %d", e.events(flow.EventBaseMoved), e.events(flow.EventPullRead), want)
			}
		}
	}
	read(reads + 1)
	e.mergedByHand(100, "main")
	read(reads + 2)
}

func TestAMoveOfTheBaseIsNotedOnceByRunsAtTheSameTime(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.waiting(7, 12)
	e.mergedByHand(99, "main")
	var all sync.WaitGroup
	for range 4 {
		one := baseMoves{store: e.store, flows: e.reactor.flows}
		all.Go(func() {
			if err := one.run(e.ctx); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if n := e.events(flow.EventBaseMoved); n != 1 {
		t.Errorf("%d notes of one merge", n)
	}
}

// The patterns and the rhythms look at the running observations before each
// starts one, and only one runs in the instance.
func TestAPatternAndARhythmAtTheSameTimeStartOneObservation(t *testing.T) {
	t.Parallel()
	m, rhythms := newMemoryPatterns(t), newMemoryRhythms(t)
	rhythms.memoryStore = m.memoryStore
	rhythms.schedule.store, rhythms.schedule.limits = m, m.limits()
	rhythms.schedule.startTask, rhythms.schedule.now = m.startTask, m.clock.Now
	rhythms.schedule.observing = m.watch.observing
	rhythms.others[flow.KindObserve] = []config.RepoRhythm{{Repo: otherRepo, Rhythm: daily}}
	rhythms.at(flow.KindObserve, start)
	m.to(start.Add(day))
	m.session(store.ItemRef{Repo: otherRepo, Number: 1}, nil)
	m.conflicts(repo, "a.go", 5)

	// The rhythm comes due while the pattern is between its look and its start.
	// Nothing says that it waits, so it gets a moment to go ahead.
	input, rhythm := m.watch.input, make(chan error, 1)
	m.watch.input = func(ctx context.Context, repo string, since, now time.Time, lines []string) (string, error) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			rhythm <- rhythms.schedule.runKind(ctx, flow.KindObserve, rhythmKinds[flow.KindObserve], rhythms.settings())
		}()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
		return input(ctx, repo, since, now, lines)
	}
	if err := m.watch.run(t.Context(), m.repos); err != nil {
		t.Fatal(err)
	}
	if err := <-rhythm; err != nil {
		t.Fatal(err)
	}
	if len(m.tasks) != 1 || m.tasks[0].Ref.Repo != repo {
		t.Errorf("%d observations, want that of the pattern", len(m.tasks))
	}
}

// loopRepos has a rhythm of project reviews and switches the breakdowns on.
type loopRepos struct{ rhythmRepos }

func (loopRepos) BreakdownLabel(string) string { return "partition:breakdown" }
func (loopRepos) BreakdownIssues(string) bool  { return true }

// The race detector watches all routines beside the loop. Those of waits, moved
// bases, patterns, rhythms and proposals have work, and so have most others.
func TestAllRoutinesRunBesideTheLoop(t *testing.T) {
	t.Parallel()
	blocked, list := &blockedSource{}, []config.RepoRhythm{{Repo: repo, Rhythm: monthly}}
	var e *movedEnv
	opts := repairOff()
	of := RoutineOptions{
		BlockedOf: blocked.of, PatternRepos: []string{repo}, ProposalRepos: []string{repo}, ReleaseRepos: []string{repo},
		Rhythms: &rhythmGitHub{heads: map[string]string{repo: headA}},
	}
	opts.LearnRepos, of.BreakdownRepos = []string{repo}, []string{repo}
	opts.ReleasePolicy = releaseOptions().ReleasePolicy
	opts.Repositories = func() ReactorRepositories {
		return loopRepos{rhythmRepos{fixedReactor{e.reactor, e.routineOpts}, &list, nil}}
	}
	e = newMovedEnv(t, opts, of)
	e.routineOpts.Plans, e.routineOpts.Breakdowns, e.reactor.releaseHost = e.tracker, e.tracker, e.host
	e.routineOpts.Proposals = e.writes
	e.newRoutines()
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	if _, err := e.pool.Exec(e.ctx, `UPDATE workers SET slots = 20`); err != nil {
		t.Fatal(err)
	}
	// Item 8 waits for its checks, item 7 is handed over and taken back.
	e.waiting(8, 13)
	e.accept()
	e.react()
	e.withdraw()
	e.react()
	e.react()
	if e.step() != flow.StepHandover || !e.labeled() {
		t.Fatalf("item 7 in step %s, labeled %t", e.step(), e.labeled())
	}
	blocked.blockers = []string{repo + "#8"}
	reads := e.events(flow.EventPullRead)

	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	ended := make(chan struct{})
	go func() { defer close(ended); e.reactor.Run(ctx) }()
	e.work()
	e.mergedByHand(99, "main")
	for i := range 5 {
		item := ref(20 + i)
		payload, err := json.Marshal(map[string]any{"outcome": "succeeded", "result": map[string]any{"conflict_files": []string{"a.go"}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
			Source: store.SourceDispatcher, Key: "conflicted/" + item.String(), Type: store.EventJobResult, Item: &item, Payload: payload,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.tracker.RequestPlan(e.ctx, planned, "a", 1); err != nil {
		t.Fatal(err)
	}
	if err := e.tracker.RequestBreakdown(e.ctx, feature, 1); err != nil {
		t.Fatal(err)
	}

	tasks := func(kind string) int {
		return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = $1`, kind)
	}
	until := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not after 30 s: %s\n%s", what, e.log)
			}
			e.clock.Advance(20 * time.Millisecond)
			job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1})
			if err != nil {
				t.Fatal(err)
			}
			if job != nil && job.Session.Role == flow.KindObserve {
				position := e.count(`SELECT max(position)::int FROM events WHERE type = $1`, EventPatternNoticed)
				e.finish(job, `{"entries":[`+entryJSON("improvement", "the list", "two items change one list", int64(position))+`]}`)
			}
		}
	}
	until("the wait of item 7 is noted", func() bool { return e.events(EventIssueWaiting) == 1 })
	until("item 7 loses its label", func() bool { return !e.labeled() })
	until("item 8 is told of its base and its pull request read", func() bool { return e.events(flow.EventPullRead) == reads+1 })
	until("the observation of the pattern gives a proposal", func() bool { return e.events(events.ProposalWritten) == 1 })
	until("the rhythm is noted", func() bool { return e.events(EventRhythm) >= 1 })
	e.clock.Advance(day)
	until("the rhythm starts a review", func() bool { return tasks(flow.KindProjectReview) == 1 })
	until("the flaky check and the alert are reported", func() bool {
		return e.events(events.FlakyReported) == 2 && e.events(events.DependencyAlertsReported) == 1
	})
	until("the other tasks start", func() bool {
		return e.redTasks() == 1 && e.syncTasks() == 1 && tasks(flow.KindPlan) == 1 && tasks(flow.KindBreakdown) == 1
	})
	// The end cancels what runs, which is an error in the log.
	log := e.log.String()
	cancel()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop does not end")
	}

	if moved, seen, written := e.events(flow.EventBaseMoved), tasks(flow.KindObserve), len(e.writes.Created()); moved != 1 || seen != 1 || written == 0 {
		t.Errorf("%d notes of the moved base, %d observations, %d proposals", moved, seen, written)
	}
	if n := e.wrote(fake.WriteResume); n != 1 {
		t.Errorf("the label of item 7 was removed %d times", n)
	}
	if strings.Contains(log, "level=ERROR") {
		t.Errorf("the log: %s", log)
	}
}
