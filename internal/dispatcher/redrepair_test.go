package dispatcher

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/jackc/pgx/v5"
)

// repairs are the base.repair events, as "number via".
func (e *reactEnv) repairs() []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT (payload->>'number') || ' ' || (payload->>'via') FROM events
		WHERE type = $1 ORDER BY position`, events.BaseRepair)
	if err != nil {
		e.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func repairNamed(issue string) string {
	return `{"verdict":"changes","commit":"` + headA + `","findings":[{"text":"x"}],"repair_issue":` + issue + `}`
}

func TestTheAnswerOfTheTaskOfARedBaseNamesItsRepair(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, issue string
		want        []string
	}{
		{"by number", `"#41"`, []string{"41 red-base"}},
		{"with the repository", `"` + repo + `#41"`, []string{"41 red-base"}},
		{"of another repository", `"other/repo#41"`, []string{}},
		{"no issue", `"soon"`, []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{RedBaseRepos: []string{repo}})
			e.base(events.BaseRed, headA, 0)
			e.react()
			e.finish(e.take(), repairNamed(tt.issue))
			e.react()
			e.react()
			if got := e.repairs(); !slices.Equal(got, tt.want) {
				t.Errorf("repairs %v, want %v", got, tt.want)
			}
		})
	}
}

func TestThePromptAsksForTheRepairAndTheStateSaysIt(t *testing.T) {
	t.Parallel()
	e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{RedBaseRepos: []string{repo}})
	e.base(events.BaseRed, headA, 0)
	e.react()
	if job := e.take(); !strings.Contains(job.Session.Prompt, "repair_issue") {
		t.Errorf("the prompt does not ask for the issue: %s", job.Session.Prompt)
	}
	if !readWaitingJob(store.WaitingJob{RepairsRedBase: true}).RepairsRedBase {
		t.Error("the state does not say it")
	}
}

func TestTheTaskOfARedPhaseThatIsOverNamesNoRepair(t *testing.T) {
	t.Parallel()
	e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{RedBaseRepos: []string{repo}})
	red := e.base(events.BaseRed, headA, 0)
	e.react()
	job := e.take()
	green := e.base(events.BaseGreen, headA, red)
	e.base(events.BaseRed, headB, green)
	e.finish(job, repairNamed(`41`))
	e.react()
	if got := e.repairs(); len(got) != 0 {
		t.Errorf("repairs %v", got)
	}
}

func TestARepairSessionOfTheBaseNamesItsRepair(t *testing.T) {
	t.Parallel()
	e := twoWaiting(t)
	e.base(events.BaseRed, headA, 0)
	e.checksOf(12, events.ConclusionFailure)
	e.react()
	e.finish(e.take(), repairNamed(`"#41"`))
	e.react()
	if got := e.repairs(); !slices.Equal(got, []string{"41 repair"}) {
		t.Errorf("repairs %v", got)
	}
}

func TestTheRepairSessionOfARedPhaseThatIsOverNamesNoRepair(t *testing.T) {
	t.Parallel()
	e := twoWaiting(t)
	red := e.base(events.BaseRed, headA, 0)
	e.checksOf(12, events.ConclusionFailure)
	e.react()
	job := e.take()
	green := e.base(events.BaseGreen, headA, red)
	e.base(events.BaseRed, headB, green)
	e.finish(job, repairNamed(`41`))
	e.react()
	if got := e.repairs(); len(got) != 0 {
		t.Errorf("repairs %v", got)
	}
}

// The session of an item may see a red base before the log has its phase.
func TestARepairSessionStartedBeforeTheRedPhaseIsSeenNamesItsRepair(t *testing.T) {
	t.Parallel()
	e := twoWaiting(t)
	e.checksOf(12, events.ConclusionFailure)
	e.react()
	job := e.take()
	e.base(events.BaseRed, headA, 0)
	e.finish(job, repairNamed(`41`))
	e.react()
	if got := e.repairs(); !slices.Equal(got, []string{"41 repair"}) {
		t.Errorf("repairs %v", got)
	}
}

func TestARedBaseThatLastsIsToldOnceAndThenItsEnd(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	base := func(typ, commit string, after int64) int64 {
		t.Helper()
		data, err := json.Marshal(events.GreenBase{Repo: repo, Branch: "release/next", Commit: commit})
		if err != nil {
			t.Fatal(err)
		}
		position, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
			Source: events.SourceGitHub, Key: events.BaseKey(repo, typ, commit, after), Type: typ, Payload: data,
		})
		if err != nil {
			t.Fatal(err)
		}
		return position
	}

	// A short red phase is not told, nor its end.
	red := base(events.BaseRed, headA, 0)
	e.clock.Advance(9 * time.Minute)
	e.expect()
	green := base(events.BaseGreen, headA, red)
	e.clock.Advance(time.Hour)
	e.expect()

	red = base(events.BaseRed, headB, green)
	e.clock.Advance(10 * time.Minute)
	e.once()
	link := "https://github.com/" + repo + "/tree/release/next"
	if len(e.sender.sent) != 1 || e.sender.sent[0] != notify.Base(notify.ReasonBaseRed, repo, "release/next") ||
		e.sender.sent[0].URL != link {
		t.Fatalf("sent %+v", e.sender.sent)
	}
	e.sender.take()
	e.restart()
	e.expect()
	base(events.BaseGreen, headB, red)
	e.restart()
	e.expect("base_green 0")
	e.restart()
	e.expect()
}
