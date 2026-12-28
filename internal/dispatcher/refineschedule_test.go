package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

// failingSource is a source that cannot be read.
type failingSource struct {
	RefineSource
	calls int
}

func (f *failingSource) LabeledIssues(context.Context, string, string) ([]github.RefineIssue, error) {
	f.calls++
	return nil, errors.New("no answer")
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
	e.reactEnv = newReactOn(t, base, ReactorOptions{
		Repositories: func() ReactorRepositories { return repos.Current() }, Refine: e,
	})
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

func at(text string) func(*config.Repo) {
	return func(r *config.Repo) { r.RefineAt = &text }
}

func onLabel(r *config.Repo) { r.RefineOnLabel = true }

func TestARefineRunStartsOnceADayAtItsTime(t *testing.T) {
	t.Parallel()
	// 12:00 in Berlin is 11:00 UTC in January.
	e := newScheduleEnv(t, at("12:00 Europe/Berlin"))
	e.wantShow("Next run: 2030-01-02 12:00 CET, by refine_at")
	e.to(0, 10, 59)
	e.source = issues{labeled(3, "pbi")}
	if e.runs() != 0 {
		t.Fatal("started before its time")
	}
	e.to(0, 11, 0)
	if e.runs() != 1 || e.refineTasks() != 1 {
		t.Fatalf("%d runs, %d tasks", e.runs(), e.refineTasks())
	}
	e.wantShow("Next run: none while run 1 is open.", "The next time of refine_at is 2030-01-03 12:00 CET")
	e.discard()
	// Another issue the same day waits for the next one.
	e.source = issues{labeled(3, "pbi"), labeled(4, "pbi")}
	e.to(0, 20, 0)
	if e.runs() != 1 {
		t.Fatal("a second run of the day")
	}
	e.wantShow("Next run: 2030-01-03 12:00 CET")
	e.to(1, 11, 0)
	if e.runs() != 2 {
		t.Fatal("no run the next day")
	}
}

func (e *scheduleEnv) refineTasks() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = 'refine'`)
}

func TestADayWithoutAnIssueToTakeStartsNoRunLater(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, at("11:00 UTC"))
	e.to(0, 11, 0)
	e.source = issues{labeled(3, "pbi")}
	e.to(0, 12, 0)
	if e.runs() != 0 || e.events(EventRefineSkipped) != 1 {
		t.Fatalf("%d runs, %d skipped", e.runs(), e.events(EventRefineSkipped))
	}
	e.to(1, 11, 0)
	if e.runs() != 1 {
		t.Fatal("no run the next day")
	}
}

func TestAMissedTimeOfTheSameDayIsMadeUpForOnceAndMissedDaysAreNot(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, at("11:00 UTC"), labeled(3, "pbi"))
	// The dispatcher is stopped over three times of refine_at.
	e.to(2, 17, 0)
	if e.runs() != 1 {
		t.Fatalf("%d runs", e.runs())
	}
	e.discard()
	e.source = issues{labeled(4, "pbi")}
	e.to(2, 23, 0)
	if e.runs() != 1 {
		t.Fatal("made up twice")
	}
	// Stopped until before the time of a later day: nothing is made up.
	e.to(5, 10, 0)
	if e.runs() != 1 {
		t.Fatal("a missed day was made up")
	}
}

func TestATimeSetAfterItPassedStartsTheNextDay(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, at("09:00 UTC"), labeled(3, "pbi"))
	e.react()
	if e.runs() != 0 {
		t.Fatal("a time before refine_at was set started a run")
	}
	e.wantShow("Next run: 2030-01-03 09:00 UTC")
	e.to(1, 9, 0)
	if e.runs() != 1 {
		t.Fatal("no run")
	}
}

func TestLabelsSetOneAfterTheOtherGoIntoOneRun(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, func(r *config.Repo) { onLabel(r); at("12:00 UTC")(r) })
	e.wantShow("Next run: 2030-01-02 12:00 UTC, by refine_at", "A refine label set before then starts one")
	e.change(func(r *config.Repo) { r.RefineAt = nil })
	e.wantShow("Next run: 10 minutes after the next refine label is set.")
	e.source = issues{labeled(3, "pbi")}
	e.to(0, 10, 1)
	e.label(3)
	e.to(0, 10, 9)
	e.source = append(e.source, labeled(4, "pbi"))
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
	e.to(0, 12, 0)
	if e.runs() != 1 {
		t.Fatalf("%d runs", e.runs())
	}
}

func TestALabelThatIsNotTakenIsDoneWith(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, onLabel, labeled(3, "feature"))
	e.to(0, 10, 1)
	e.label(3)
	e.to(0, 10, 20)
	e.react()
	if e.runs() != 0 || e.events(EventRefineSkipped) != 1 {
		t.Fatalf("%d runs, %d skipped", e.runs(), e.events(EventRefineSkipped))
	}
	e.source = issues{labeled(3, "pbi")}
	e.to(0, 11, 0)
	if e.runs() != 0 {
		t.Fatal("started without a new label")
	}
}

func TestALabelThatARunOfAPersonCoversStartsNothing(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, onLabel, labeled(3, "pbi"))
	e.to(0, 10, 1)
	e.label(3)
	e.to(0, 10, 2)
	if _, err := StartRefine(e.ctx, e.store, e, e.repos.Current(), repo, nil); err != nil {
		t.Fatal(err)
	}
	e.discard()
	e.to(0, 11, 0)
	if e.runs() != 1 {
		t.Fatalf("%d runs", e.runs())
	}
}

func TestADiscardedRunIsNotStartedAgainForAnIssueItLeftOut(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, onLabel, labeled(3, "pbi"), labeled(4, "feature"))
	e.to(0, 10, 1)
	e.label(3)
	e.label(4)
	e.to(0, 10, 11)
	e.discard()
	e.to(0, 11, 0)
	if e.runs() != 1 {
		t.Fatalf("%d runs", e.runs())
	}
}

func TestARunOfNamedIssuesLeavesTheLabelsOfTheOthers(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, onLabel, labeled(3, "pbi"), labeled(9, "pbi"))
	e.to(0, 10, 1)
	e.label(3)
	e.to(0, 10, 2)
	if _, err := StartRefine(e.ctx, e.store, e, e.repos.Current(), repo, []int{9}); err != nil {
		t.Fatal(err)
	}
	e.discard()
	e.to(0, 10, 11)
	if e.runs() != 2 {
		t.Fatalf("%d runs", e.runs())
	}
}

// blockers are what holds every start back, and how each ends.
var blockers = []struct {
	name, says    string
	start, finish func(*scheduleEnv)
}{
	{"an open run", "run 1 is open", func(e *scheduleEnv) {
		if _, err := StartRefine(e.ctx, e.store, e, e.repos.Current(), repo, []int{9}); err != nil {
			e.t.Fatal(err)
		}
		e.react()
	}, func(e *scheduleEnv) { e.discard() }},
	{"a pause of the instance", "the instance is paused",
		func(e *scheduleEnv) { e.pause("") }, func(e *scheduleEnv) { e.unpause("") }},
	{"a pause of the repository", "the repository is paused",
		func(e *scheduleEnv) { e.pause(repo) }, func(e *scheduleEnv) { e.unpause(repo) }},
	{"the cost limit", "the cost limit of the day is reached", func(e *scheduleEnv) {
		if err := e.tracker.Accept(e.ctx, ref(20)); err != nil {
			e.t.Fatal(err)
		}
		e.react()
		e.finishCosting(e.take(), `{}`, 3)
		e.setLimit(1)
	}, func(e *scheduleEnv) { e.setLimit(100) }},
	{"refine_issues off", "refine_issues is off",
		func(e *scheduleEnv) { e.change(func(r *config.Repo) { r.RefineIssues = false }) },
		func(e *scheduleEnv) { e.change(func(r *config.Repo) { r.RefineIssues = true }) }},
	{"a repository that is switched off", "the repository is switched off",
		func(e *scheduleEnv) { e.change(func(r *config.Repo) { r.Off = true }) },
		func(e *scheduleEnv) { e.change(func(r *config.Repo) { r.Off = false }) }},
}

func TestARunByLabelThatIsHeldBackStartsOnceThatIsOver(t *testing.T) {
	t.Parallel()
	for _, b := range blockers {
		t.Run(b.name, func(t *testing.T) {
			e := newScheduleEnv(t, onLabel, labeled(3, "pbi"), labeled(9, "pbi"))
			b.start(e)
			before := e.runs()
			e.to(0, 10, 1)
			e.label(3)
			e.to(0, 10, 30)
			if e.runs() != before {
				t.Fatalf("%d runs while held back", e.runs()-before)
			}
			e.wantShow("Next run: none while "+b.says+".", "A run by label is waiting")
			b.finish(e)
			e.react()
			if e.runs() != before+1 {
				t.Fatalf("%d runs after", e.runs()-before)
			}
		})
	}
}

func TestARunByTimeThatIsHeldBackWaitsForItsNextDay(t *testing.T) {
	t.Parallel()
	for _, b := range blockers {
		t.Run(b.name, func(t *testing.T) {
			e := newScheduleEnv(t, at("11:00 UTC"), labeled(3, "pbi"), labeled(9, "pbi"))
			b.start(e)
			before := e.runs()
			e.to(0, 11, 0)
			e.wantShow("Next run: none while " + b.says + ".")
			b.finish(e)
			e.to(0, 12, 0)
			if e.runs() != before {
				t.Fatalf("%d runs the same day", e.runs()-before)
			}
			e.to(1, 11, 0)
			if e.runs() != before+1 {
				t.Fatalf("%d runs the next day", e.runs()-before)
			}
		})
	}
}

func TestALabelSetBeforeRunsStartAfterLabelsStartsNothingByItself(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, func(*config.Repo) {}, labeled(3, "pbi"), labeled(4, "pbi"))
	e.label(3)
	e.wantShow("Next run: none by itself; refine_at is not set and refine_on_label is off.")
	e.to(0, 10, 5)
	e.change(onLabel)
	// The reader records an old label only once refine_on_label is on.
	e.to(0, 10, 6)
	e.labelAt(3, start)
	e.to(0, 11, 0)
	if e.runs() != 0 {
		t.Fatal("an old label started a run")
	}
	// Another change keeps the baseline; switching off and on moves it.
	e.label(4)
	e.change(func(r *config.Repo) { r.CloseIssues = true })
	e.to(0, 11, 1)
	e.change(func(r *config.Repo) { r.RefineOnLabel = false })
	e.to(0, 11, 2)
	e.change(onLabel)
	e.to(0, 12, 0)
	if e.runs() != 0 {
		t.Fatal("a label from before the switch started a run")
	}
	e.label(4)
	e.to(0, 12, 10)
	if e.runs() != 1 {
		t.Fatal("no run for a new label")
	}
}

func TestARunThatCannotBeReadIsTriedAgainLater(t *testing.T) {
	t.Parallel()
	e := newScheduleEnv(t, at("11:00 UTC"), labeled(3, "pbi"))
	failing := &failingSource{}
	e.reactor.refine = failing
	e.clock.Advance(time.Hour)
	for range 3 {
		if err := e.reactor.ProcessAll(e.ctx); err != nil && !strings.Contains(err.Error(), "no answer") {
			t.Fatal(err)
		}
	}
	if failing.calls != 1 || e.events(EventRefineSkipped) != 0 {
		t.Fatalf("%d reads, %d skipped", failing.calls, e.events(EventRefineSkipped))
	}
	e.reactor.refine = e
	e.clock.Advance(closeRetry)
	e.react()
	if e.runs() != 1 {
		t.Fatal("the run of the day was lost")
	}
}
