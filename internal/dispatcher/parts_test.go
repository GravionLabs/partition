package dispatcher

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The parts of the API on their own, without a database.

// idleLog is a store in which one item waits for a person and a worker has a
// free slot, and keeps the idle times.
type idleLog struct {
	clock    *fakeClock
	activity store.SessionActivity
	stored   *store.Idle
	opened   int
	started  []time.Time
	ended    []time.Time
}

func (l *idleLog) SessionActivity(context.Context) (store.SessionActivity, error) {
	return l.activity, nil
}

func (l *idleLog) OpenIdle(context.Context) (*store.Idle, error) {
	l.opened++
	return l.stored, nil
}

func (l *idleLog) StartIdle(_ context.Context, idle store.Idle) error {
	l.started = append(l.started, idle.Since)
	return nil
}

func (l *idleLog) EndIdle(_ context.Context, since time.Time) error {
	l.ended = append(l.ended, since)
	return nil
}

func (l *idleLog) ReadState(context.Context, store.Reader, map[string]string, store.InWork) (store.State, error) {
	seen := l.clock.Now()
	return store.State{
		Workers: []store.WorkerState{{User: "owner", Name: "box", Slots: 1, LastSeen: &seen}},
		Items:   []store.ItemState{{Ref: ref(1), Step: flow.StepHandover, FlowName: "default", FlowVersion: latestDefault}},
	}, nil
}

func newIdleTime(open *store.Idle) (*idleTime, *idleLog) {
	log := &idleLog{clock: &fakeClock{now: start}, stored: open}
	flows, set := flow.Builtin(), &fixedRead{users: map[string]string{repo: "owner"}}
	return &idleTime{
		store: log, repositories: func() ReadRepositories { return set }, flows: flows,
		blocked: blockedReads{flows: flows}, now: log.clock.Now, started: start,
	}, log
}

func TestTheIdleTimeBeginsAfterAQuietTimeAndEndsWithASession(t *testing.T) {
	t.Parallel()
	idle, log := newIdleTime(nil)
	look := func(started, ended int) {
		t.Helper()
		if err := idle.followIdle(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(log.started) != started || len(log.ended) != ended {
			t.Fatalf("started %v, ended %v, want %d and %d", log.started, log.ended, started, ended)
		}
	}
	look(0, 0)
	log.clock.Advance(15*time.Minute - time.Second)
	look(0, 0)
	log.clock.Advance(time.Second)
	look(1, 0)
	if !log.started[0].Equal(start) {
		t.Errorf("idle since %s, want %s", log.started[0], start)
	}
	look(1, 0)
	log.activity.Busy = true
	look(1, 1)
	// The quiet time counts anew.
	log.activity.Busy = false
	look(1, 1)
	log.clock.Advance(15*time.Minute - time.Second)
	look(1, 1)
}

func TestAnIdleTimeOfBeforeTheStartIsReadOnceAndNotBegunAgain(t *testing.T) {
	t.Parallel()
	since := start.Add(-time.Hour)
	idle, log := newIdleTime(&store.Idle{Since: since})
	for range 3 {
		if err := idle.followIdle(t.Context()); err != nil {
			t.Fatal(err)
		}
		log.clock.Advance(idleAfter)
	}
	if log.opened != 1 || len(log.started) != 0 || len(log.ended) != 0 {
		t.Errorf("read %d times, started %v, ended %v", log.opened, log.started, log.ended)
	}
	var out protocol.ReadState
	if err := idle.addIdle(t.Context(), &out, store.Reader{All: true}, nil); err != nil {
		t.Fatal(err)
	}
	if out.Idle == nil || !out.Idle.Since.Equal(since) {
		t.Errorf("the state says %+v", out.Idle)
	}
}

// keptRead is a part whose reads of GitHub are kept: read asks it for an
// answer, and made counts the reads of GitHub.
type keptRead struct {
	read func(ctx context.Context, anew bool) error
	made func() int
}

// keptReads makes the parts that keep what they read of GitHub. Each of their
// reads calls before.
func keptReads(clock *fakeClock, stopping context.Context, timeout time.Duration,
	before func(context.Context) error) map[string]keptRead {
	gh := openIssuesOf(1)
	open := &openIssues{github: openBefore{gh, before}, now: clock.Now, timeout: timeout, stopping: stopping}
	list := &gitHubList{before: before}
	list.set(nil, "acme/a")
	reach := &reachable{list: list.read, now: clock.Now, timeout: timeout, stopping: stopping}
	checked := &checkedGitHub{before: before}
	checks := &repositoryChecks{now: clock.Now, timeout: timeout, stopping: stopping}
	return map[string]keptRead{
		"open issues": {
			func(ctx context.Context, anew bool) error {
				_, err := open.listOpen(ctx, repo, anew)
				return err
			},
			func() int { n, _ := gh.reads(); return n },
		},
		"reachable repositories": {
			func(ctx context.Context, anew bool) error {
				_, err := reach.reachableRepositories(ctx, anew)
				return err
			},
			list.count,
		},
		"check of a repository": {
			func(ctx context.Context, anew bool) error {
				read, err := checks.checkedRepository(ctx, checkOf(checked), "key", anew)
				if err == nil && !read.answered {
					err = errors.New("GitHub did not answer")
				}
				return err
			},
			func() int { return checked.count("installation") },
		},
	}
}

// openBefore is openGitHub whose list waits for before with the context of the
// read.
type openBefore struct {
	*openGitHub
	wait func(context.Context) error
}

func (o openBefore) OpenIssues(ctx context.Context, of string) ([]protocol.ReadListedIssue, error) {
	list, err := o.openGitHub.OpenIssues(ctx, of)
	if o.wait != nil {
		err = o.wait(ctx)
	}
	return list, err
}

func checkOf(github RepositoryReader) RepositoryCheck {
	return RepositoryCheck{
		Settings: &config.File{}, Repo: config.Repo{Repo: "acme/api", Base: "main"}, GitHub: github,
		Grant: func(context.Context, string, string) (bool, bool, error) { return true, true, nil },
	}
}

func TestAReadOfGitHubIsKeptForItsTime(t *testing.T) {
	t.Parallel()
	for name, holds := range map[string]time.Duration{
		"open issues": 5 * time.Minute, "reachable repositories": 5 * time.Minute, "check of a repository": time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			clock := &fakeClock{now: start}
			part := keptReads(clock, t.Context(), time.Minute, nil)[name]
			want := func(anew bool, made int) {
				t.Helper()
				if err := part.read(t.Context(), anew); err != nil || part.made() != made {
					t.Fatalf("%d reads of GitHub, want %d: %v", part.made(), made, err)
				}
			}
			want(false, 1)
			clock.Advance(holds - time.Second)
			want(false, 1)
			want(true, 2)
			// The time counts from the read anew.
			clock.Advance(holds - time.Second)
			want(false, 2)
			clock.Advance(time.Second)
			want(false, 3)
		})
	}
}

func TestACheckWithOtherSettingsIsReadAnew(t *testing.T) {
	t.Parallel()
	github := &checkedGitHub{}
	checks := &repositoryChecks{now: (&fakeClock{now: start}).Now, timeout: time.Minute, stopping: t.Context()}
	for i, key := range []string{"a", "a", "b"} {
		if _, err := checks.checkedRepository(t.Context(), checkOf(github), key, false); err != nil {
			t.Fatal(err)
		}
		if got, want := github.count("installation"), []int{1, 1, 2}[i]; got != want {
			t.Errorf("request %d: %d reads, want %d", i, got, want)
		}
	}
}

func TestAReadOfGitHubEndsWhenTheServerStops(t *testing.T) {
	t.Parallel()
	for name := range keptReads(nil, nil, 0, nil) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stopping, stop := context.WithCancel(t.Context())
			defer stop()
			reading := make(chan struct{}, 32)
			part := keptReads(&fakeClock{now: start}, stopping, time.Hour, func(ctx context.Context) error {
				reading <- struct{}{}
				<-ctx.Done()
				return ctx.Err()
			})[name]
			done := make(chan error, 1)
			go func() { done <- part.read(t.Context(), false) }()
			<-reading
			stop()
			select {
			case err := <-done:
				if err == nil {
					t.Error("the read that was cut off gave an answer")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the read goes on")
			}
		})
	}
}

// A part has no store here: a handler that read before it asked who sends the
// request would panic.
func TestThePartsAskWhoReadsBeforeTheyRead(t *testing.T) {
	t.Parallel()
	who := &callers{log: slog.New(slog.DiscardHandler)}
	figures, open := &periodFigures{callers: who}, &openIssues{callers: who}
	web := http.NewServeMux()
	figures.periodPersonRoutes(web, nil)
	settings, work := &storedSettings{callers: who}, &runningWork{callers: who}
	issues, workers := &issueRequests{callers: who}, &workerWrites{callers: who}
	for name, handler := range map[string]http.Handler{
		"totals":                   http.HandlerFunc(figures.totals),
		"trends":                   http.HandlerFunc(figures.trends),
		"report":                   http.HandlerFunc(figures.periodReport),
		"activity":                 http.HandlerFunc(figures.activity),
		"item figures":             http.HandlerFunc(figures.itemFigures),
		"setting figures":          figures.settingFiguresHandler(nil),
		"open issues":              http.HandlerFunc(open.openIssues),
		"open issue":               http.HandlerFunc(open.openIssue),
		"reachable repositories":   (&reachable{callers: who}).repositoriesHandler(nil),
		"repository check":         (&repositoryChecks{callers: who}).repositoryCheckHandler(nil),
		"settings":                 settings.settingsHandler(nil),
		"change a setting":         settings.changeSettingHandler(nil),
		"limits":                   settings.limitsHandler(nil),
		"prompts":                  settings.promptsHandler(&WebOptions{}),
		"change a prompt":          settings.changePromptHandler(&WebOptions{}),
		"take over":                work.takeOverHandler(nil),
		"pause":                    work.pauseHandler(nil, true),
		"unpause":                  work.pauseHandler(nil, false),
		"priority":                 work.priorityHandler(nil),
		"slots":                    work.slotsHandler(nil),
		"give back":                work.giveBackHandler(nil),
		"solve":                    work.solveHandler(nil),
		"dismiss a task":           work.dismissTaskHandler(nil),
		"ready":                    issues.readyHandler(nil),
		"refine":                   issues.refineHandler(nil),
		"answers to a refine run":  issues.refineAnswersHandler(nil),
		"questions of refine runs": who.asWriter(nil, issues.writeRefineQuestions),
		"workers":                  workers.workerHandler(nil),
		"kept worktrees":           workers.keptRemoveHandler(nil),
		"removed kept worktrees":   who.authenticated(workers.keptRemoved),
		protocol.PathTotals:        web,
		protocol.PathTrends:        web,
		protocol.PathReport:        web,
		protocol.PathActivity:      web,
		protocol.PathItemFigures:   web,
	} {
		path := "/"
		if handler == http.Handler(web) {
			path = name
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d without a token, want 401", name, rec.Code)
		}
	}
}
