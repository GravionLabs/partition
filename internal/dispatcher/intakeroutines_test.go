package dispatcher

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// intakeRepos switches on what the routines plans, breakdowns, accept and
// refine work on.
type intakeRepos struct{ ReactorRepositories }

func (intakeRepos) BreakdownLabel(string) string { return "partition:breakdown" }
func (intakeRepos) BreakdownIssues(string) bool  { return true }

// The parts together, which the race detector watches: a refine run from its
// start to its collecting issue and its release by the label, beside a planning
// task and a breakdown. The sweep is an hour and the clock stands still, so only
// the events wake the routines.
func TestARefineRunGoesOnByEventsBesideTheOtherRoutines(t *testing.T) {
	t.Parallel()
	to := &fake.Refinements{Issues: map[int]events.RefinedIssue{3: {Open: true}, 5: {Open: true}}}
	for _, n := range []int{1, 2} {
		i := labeled(n, "pbi")
		to.Issues[n] = events.RefinedIssue{Title: i.Title, Body: i.Body, Open: true, Labels: i.Labels}
	}
	file, err := new(config.File).WithStored(config.Stored{Repos: []config.Repo{
		{Repo: repo, Base: "main", User: "owner", RefineIssues: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	log := &logBuffer{}
	e := &releaseLabelEnv{shownEnv: &shownEnv{refineEnv: &refineEnv{file: file, source: issues{labeled(1, "pbi"), labeled(2, "pbi")}}, to: to}}
	e.reactEnv = newRoutineEnv(t, ReactorOptions{TaskPolicy: configured, Refinements: to, Sweep: time.Hour, LearnRepos: []string{repo},
		Logger: slog.New(slog.NewTextHandler(log, nil))}, RoutineOptions{BreakdownRepos: []string{repo}})
	e.routineOpts.Plans, e.routineOpts.Breakdowns = e.tracker, e.tracker
	e.on = &labelHost{e: e}
	e.releasing()
	e.connect()
	with := e.reactor.repositories.current
	e.reactor.repositories.current = func() ReactorRepositories { return intakeRepos{with()} }

	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	ended := make(chan struct{})
	go func() { defer close(ended); e.reactor.Run(ctx) }()

	if _, err := StartRefine(e.ctx, e.store, e.source, file, repo, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.tracker.RequestPlan(e.ctx, planned, "a", 1); err != nil {
		t.Fatal(err)
	}
	if err := e.tracker.RequestBreakdown(e.ctx, feature, 1); err != nil {
		t.Fatal(err)
	}
	refined := 0
	until := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not after 15 s: %s\n%s", what, log)
			}
			job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1})
			if err != nil {
				t.Fatal(err)
			}
			if job == nil {
				continue
			}
			switch job.Session.Role {
			case flow.KindRefine:
				number := 1
				if strings.Contains(job.Session.Prompt, "#2") {
					number = 2
				}
				refined++
				e.finish(job, refinement(t, number, "b"))
			case flow.KindBreakdown:
				e.finish(job, twoIssues(t))
			default:
				e.finish(job, answered)
			}
		}
	}
	until("the collecting issue is written", func() bool { return e.events(EventRefineShown) == 1 })
	e.set(77, nil)
	until("the label releases the run and comes off", func() bool { return e.events(EventAcceptedClosed) == 1 })
	until("the run ends", func() bool { return e.events(EventRefineClosed) == 1 })
	until("the plan is closed", func() bool { return e.events(EventPlanClosed) == 1 })
	until("the breakdown is closed", func() bool { return e.events(EventBreakdownClosed) == 1 })
	// The end cancels what runs, which is an error in the log.
	said := log.String()
	cancel()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop does not end")
	}

	if refined != 2 || len(to.Created) != 1 || len(to.Parts) != 2 {
		t.Errorf("%d refine sessions, %d collecting issues, issues of the breakdown %v", refined, len(to.Created), to.Parts)
	}
	if e.releasedOf(1) != 1 || e.releasedOf(2) != 1 || e.events(events.IssueReleaseMarked) != 2 {
		t.Errorf("writes %q", to.Log)
	}
	if strings.Contains(said, "level=ERROR") {
		t.Errorf("the log: %s", said)
	}
}

// finishedBetween finishes the open releases at a read of the issue #1, as the
// routine accept may while a refine run is between the state of a release and
// its write.
type finishedBetween struct {
	*fake.Refinements
	reactor *Reactor
	now     bool
}

func (f *finishedBetween) RefinedIssue(ctx context.Context, repo string, number int) (events.RefinedIssue, error) {
	if f.now && number == 1 {
		if err := f.reactor.issueReleases.finishReleases(ctx); err != nil {
			return events.RefinedIssue{}, err
		}
	}
	return f.Refinements.RefinedIssue(ctx, repo, number)
}

func TestAReleaseThatAcceptFinishesMeanwhileIsNotWrittenAgain(t *testing.T) {
	t.Parallel()
	e := releaseShown(t, nil, 1)
	between := &finishedBetween{Refinements: e.to, reactor: e.reactor}
	e.reactor.refinements = between
	e.newRoutines()
	// The record of the release is there and its mark is not.
	e.to.Fail = func() error {
		if e.events(events.IssueReleased) > 0 {
			return errors.New("down")
		}
		return nil
	}
	e.answer(1, "/release #1")
	if e.events(events.IssueReleased) != 1 || e.events(events.IssueReleaseMarked) != 0 {
		t.Fatal("not between the record and the mark")
	}
	e.to.Fail, between.now = nil, true
	e.clock.Advance(closeRetryMax)
	if err := e.refiner().releaseRefines(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.events(events.IssueReleased) != 1 || e.events(events.IssueReleaseMarked) != 1 || e.events(EventRefineReleased) != 1 {
		t.Errorf("%d releases, %d marks, %d released issues of the run", e.events(events.IssueReleased),
			e.events(events.IssueReleaseMarked), e.events(EventRefineReleased))
	}
}
