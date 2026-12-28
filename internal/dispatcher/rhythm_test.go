package dispatcher

import (
	"context"
	"errors"
	"net/http"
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
	opts := ReactorOptions{TaskPolicy: configured, Rhythms: e.gh}
	opts.Repositories = func() ReactorRepositories { return rhythmRepos{fixedReactor{e.reactor}, &e.list, e.others} }
	e.reactEnv = newReactEnv(t, opts)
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

func (e *rhythmEnv) notes(code string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = 'rhythm.noted' AND payload->>'code' = $1`, code)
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

func TestAReviewStartsOnceWhenItsRhythmIsDue(t *testing.T) {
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
	if n := e.at(first.Add(time.Hour)); n != 1 {
		t.Fatalf("%d reviews an hour later", n)
	}
	e.reviewed(1)
	// Counted from the end of that one.
	next := monthly.After(e.clock.Now())
	e.gh.heads[repo] = headB
	if n := e.at(next.Add(-time.Minute)); n != 1 {
		t.Fatalf("%d reviews before the next is due", n)
	}
	if n := e.at(next); n != 2 {
		t.Fatalf("%d reviews when the next is due", n)
	}
}

func TestARhythmCountsFromAReviewStartedByHand(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	e.react()
	if _, err := e.review(false, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.reviewed(1)
	ended := e.clock.Now()
	e.gh.heads[repo] = headB
	if n := e.at(monthly.After(ended).Add(-time.Minute)); n != 1 {
		t.Fatalf("%d reviews before four weeks passed", n)
	}
	if n := e.at(monthly.After(ended)); n != 2 {
		t.Fatalf("%d reviews after four weeks", n)
	}
}

func TestARhythmReviewThatFailedIsNotStartedAgainAtOnce(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	e.react()
	began := monthly.First(start)
	e.at(began)
	e.end(e.take(), protocol.OutcomeFailed)
	if n := e.at(began.Add(day)); n != 1 {
		t.Fatalf("%d reviews the day after a failed one", n)
	}
	if n := e.at(monthly.After(began)); n != 2 {
		t.Fatalf("%d reviews a rhythm after a failed one", n)
	}
}

func TestOneMissedStartIsMadeUpFor(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	// The rhythm was seen, then nothing ran for twenty weeks.
	e.react()
	late := start.Add(140 * day)
	if n := e.at(late); n != 1 {
		t.Fatalf("%d reviews after a stop", n)
	}
	e.reviewed(1)
	e.gh.heads[repo] = headB
	if n := e.at(late.Add(time.Hour)); n != 1 {
		t.Fatalf("%d reviews after the one made up for", n)
	}
}

func TestARhythmStartsNothingWhileSomethingHoldsItBack(t *testing.T) {
	t.Parallel()
	due := func(e *rhythmEnv) time.Time { return monthly.First(start) }
	for name, test := range map[string]struct {
		code, reason string
		hold         func(e *rhythmEnv) time.Time
	}{
		"the instance is paused": {protocol.RhythmPaused, "the instance is paused", func(e *rhythmEnv) time.Time {
			if _, _, err := e.store.Pause(e.ctx, "", "why", "owner"); err != nil {
				e.t.Fatal(err)
			}
			return due(e)
		}},
		"the repository is paused": {protocol.RhythmPaused, "the repository is paused", func(e *rhythmEnv) time.Time {
			if _, _, err := e.store.Pause(e.ctx, repo, "why", "owner"); err != nil {
				e.t.Fatal(err)
			}
			return due(e)
		}},
		"a review is open": {protocol.RhythmOpen, "still runs", func(e *rhythmEnv) time.Time {
			if _, err := e.review(false, e.clock.Now()); err != nil {
				e.t.Fatal(err)
			}
			return due(e)
		}},
		"a limit of the reviews": {protocol.RhythmCostLimit, "more than $25.00 a run", func(e *rhythmEnv) time.Time {
			if _, err := e.review(false, e.clock.Now()); err != nil {
				e.t.Fatal(err)
			}
			e.react()
			e.reviewed(30)
			return monthly.After(e.clock.Now())
		}},
		"the cost limit of the day": {protocol.RhythmDailyLimit, "cost limit of the day", func(e *rhythmEnv) time.Time {
			at := due(e)
			e.to(at.Add(-time.Hour))
			e.run(e.clock.Now(), `{"entries":[]}`, 2)
			e.setLimit(1)
			return at
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRhythmEnv(t)
			e.react()
			e.gh.heads[repo] = headB
			at := test.hold(e)
			before := len(e.tasks())
			for range 3 {
				e.at(at)
				at = at.Add(time.Minute)
			}
			reviews := 0
			for _, task := range e.tasks() {
				if _, ok := rhythmStarted(task); ok {
					reviews++
				}
			}
			if reviews != 0 {
				t.Fatalf("%d reviews started, %d before", reviews, before)
			}
			if n := e.notes(test.code); n != 1 {
				t.Errorf("the reason is recorded %d times", n)
			}
			if got := e.status(); got.Code != test.code || !strings.Contains(got.Reason, test.reason) {
				t.Errorf("status %+v", got)
			}
		})
	}
}

func TestARhythmSkipsABaseThatWasReviewed(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	e.react()
	// By hand: its commit is read while it runs.
	if _, err := e.review(false, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.reviewed(1)
	due := monthly.After(e.clock.Now())
	for range 3 {
		if n := e.at(due); n != 1 {
			t.Fatalf("%d reviews of an unchanged base", n)
		}
		due = due.Add(time.Minute)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'rhythm.noted' AND payload->>'note' = 'skipped'`); n != 1 {
		t.Errorf("the skip is recorded %d times", n)
	}
	skippedAt := due.Add(-3 * time.Minute)
	got := e.status()
	if !got.NextDue.Equal(monthly.After(skippedAt)) || !strings.Contains(got.Skipped, "main has no commit since") {
		t.Errorf("status %+v", got)
	}
	// The next time the base has moved on.
	e.gh.heads[repo] = headB
	if n := e.at(got.NextDue); n != 2 {
		t.Fatalf("%d reviews once the base moved", n)
	}
}

func TestReviewsOfARhythmRunOneAtATimeInTheOrderTheyBecameDue(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	e.token("owner", "mac2", otherRepo)
	// The other one, whose name comes first, is due later.
	e.list = []config.RepoRhythm{
		{Repo: otherRepo, Rhythm: config.Rhythm{EveryWeeks: 4, At: "03:00", TimeZone: "UTC"}},
		{Repo: repo, Rhythm: monthly},
	}
	e.react()
	late := start.Add(3 * day)
	if n := e.at(late); n != 1 {
		t.Fatalf("%d reviews at once", n)
	}
	if got := e.tasks()[0].Ref.Repo; got != repo {
		t.Fatalf("the first is of %s", got)
	}
	if n := e.notes(protocol.RhythmWaiting); n != 1 {
		t.Errorf("waiting is recorded %d times", n)
	}
	e.reviewed(1)
	if n := e.at(late.Add(time.Hour)); n != 2 || e.tasks()[1].Ref.Repo != otherRepo {
		t.Fatalf("after the first ended: %+v", e.tasks())
	}
}

func TestARhythmThatCannotReadGitHubTriesAgainLater(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	e.react()
	e.gh.err = errors.New("down")
	at := monthly.First(start)
	e.at(at)
	reads := e.gh.reads
	e.at(at.Add(time.Second))
	if e.gh.reads != reads {
		t.Errorf("read again at once")
	}
	if n := e.notes(protocol.RhythmUnread); n != 1 {
		t.Errorf("recorded %d times", n)
	}
	e.gh.err = nil
	if n := e.at(at.Add(2 * time.Minute)); n != 1 {
		t.Fatalf("%d reviews once GitHub answers", n)
	}
}

func TestARhythmSetAnewCountsFromThen(t *testing.T) {
	t.Parallel()
	e := newRhythmEnv(t)
	e.react()
	list := e.list
	e.list = nil
	e.react()
	later := start.Add(60 * day)
	e.to(later)
	e.list = list
	e.react()
	if n := len(e.tasks()); n != 0 {
		t.Fatalf("%d reviews at once", n)
	}
	if got := e.status(); !got.NextDue.Equal(monthly.First(later)) {
		t.Errorf("due %s, want %s", got.NextDue, monthly.First(later))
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
