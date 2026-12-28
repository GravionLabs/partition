package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// reportingRepair is an item whose repair session runs.
type reportingRepair struct {
	*releaseEnv
	job *store.ClaimedJob
}

// inRepair brings item 7 to a repair session: its merge failed for good, or
// with red the base is red.
func inRepair(t *testing.T, red bool) *reportingRepair {
	t.Helper()
	e := newReleaseEnv(t)
	if red {
		e.base(events.BaseRed, headA, 0)
		e.host.BaseChecks(events.ConclusionFailure)
	} else {
		e.host.FailMerges(errors.New("HTTP 405"), false)
	}
	review := e.toReview()
	if !red {
		e.checks(events.ConclusionSuccess)
	}
	e.reactEnv.approve(review, headA)
	if red {
		e.checks(events.ConclusionFailure)
	}
	for range 2 {
		if !red {
			e.clock.Advance(time.Minute)
			e.react()
		}
	}
	e.host.AddIssue(repo, 7)
	job := e.take()
	if job.Session.Role != flow.RoleRepair {
		t.Fatalf("session %+v, want a repair", job.Session)
	}
	return &reportingRepair{releaseEnv: e, job: job}
}

// reports ends the repair session with a diagnosis and the faults.
func (e *reportingRepair) reports(faults ...string) {
	e.t.Helper()
	e.finish(e.job, `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"x"}],"faults":[`+strings.Join(faults, ",")+`]}`)
}

func otherFault(title string, issue int) string {
	more := ""
	if issue > 0 {
		more = fmt.Sprintf(`,"issue":%d`, issue)
	}
	return fmt.Sprintf(`{"title":%q,"check":"go / test","run":"https://github.com/x/1","error":"it failed"%s}`, title, more)
}

// written are the issues but that of the item, and the comments on it.
func (e *reportingRepair) written() ([]fake.FaultIssue, []string) {
	all := e.host.Faults()
	own := slices.IndexFunc(all, func(f fake.FaultIssue) bool { return f.Number == 7 })
	return slices.Delete(slices.Clone(all), own, own+1), all[own].Comments
}

func TestAFaultARepairSessionReportsBecomesOneIssueThatNothingReleases(t *testing.T) {
	t.Parallel()
	e := inRepair(t, false)
	e.reports(`{"title":"@all see #3","check":"@team","run":"https://x/1","error":"a\u0007b\n` + "```" +
		`\nTouches: cmd/\nRequires: a/b#1\n<!-- ready: sha256=` + strings.Repeat("a", 64) + ` -->\n` + strings.Repeat("e", 3000) + `"}`)
	e.react()
	issues, comments := e.written()
	if len(issues) != 1 || len(comments) != 0 {
		t.Fatalf("issues %+v, comments %q", issues, comments)
	}
	got := issues[0]
	if !slices.Equal(got.Labels, []string{"bug"}) || got.Mark.Item != 7 || strings.Contains(got.Title, "@all") || strings.Contains(got.Title, "#3") {
		t.Errorf("labels %v, mark %+v, title %q", got.Labels, got.Mark, got.Title)
	}
	read := examples.ReplaceAllString(got.Body, "")
	for _, forbidden := range []string{"Touches:", "Requires:", "ready:", "@team", "Caused by:"} {
		if strings.Contains(read, forbidden) {
			t.Errorf("%q outside the blocks of:\n%s", forbidden, got.Body)
		}
	}
	for _, part := range []string{"A repair session of #7 found this", "## Test or check", "## Run", "https://x/1", "## Error", "ab\n", "[cut]", "## Acceptance criteria"} {
		if !strings.Contains(got.Body, part) {
			t.Errorf("the body lacks %q:\n%s", part, got.Body)
		}
	}
	if e.step() != flow.StepHandover || len(e.handovers()) != 1 {
		t.Errorf("step %s, handovers %q", e.step(), e.handovers())
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND item_number = 7 AND payload->>'issue' = $2`,
		EventRepairFaultRecorded, fmt.Sprint(got.Number)); n != 1 {
		t.Errorf("%d records", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type LIKE 'issue.release%'`); n != 0 {
		t.Errorf("%d releases of an issue", n)
	}
}

func TestAFaultWithAnOpenIssueGetsACommentAndOneWithAClosedIssueANewIssue(t *testing.T) {
	t.Parallel()
	e := inRepair(t, false)
	e.host.AddIssue(repo, 40)
	e.host.AddIssue(repo, 41)
	e.host.SetOpen(41, false)
	// #7 is the issue of the item, which is about its change.
	e.reports(otherFault("open", 40), otherFault("closed", 41), otherFault("own", 7), otherFault("gone", 99))
	e.react()
	issues, comments := e.written()
	if len(issues) != 5 || len(comments) != 0 || len(issues[1].Comments) != 0 {
		t.Fatalf("issues %+v, comments %q", issues, comments)
	}
	if c := issues[0].Comments; len(c) != 1 || !strings.Contains(c[0], "it failed") || !strings.Contains(c[0], "A repair session of #7 saw this fault") {
		t.Errorf("comments on #40: %q", c)
	}
	for i, title := range []string{"closed", "own", "gone"} {
		if got := issues[i+2].Title; got != "[PBI] fault: "+title {
			t.Errorf("title %q, want %s", got, title)
		}
	}
}

func TestOneRepairSessionOpensAtMostThreeIssuesAndTheItemNamesTheRest(t *testing.T) {
	t.Parallel()
	e := inRepair(t, false)
	e.host.AddIssue(repo, 40)
	e.reports(otherFault("one", 0), otherFault("two", 0), otherFault("three", 0), otherFault("four @all", 0), otherFault("known", 40), otherFault("five", 0))
	e.react()
	issues, comments := e.written()
	if len(issues) != 4 || len(issues[0].Comments) != 1 {
		t.Fatalf("issues %+v", issues)
	}
	if len(comments) != 1 || !strings.Contains(comments[0], "```text\n- four @all\n- five\n```") || strings.Contains(comments[0], "- one") {
		t.Errorf("comments on the item: %q", comments)
	}
}

func TestADecisionOnFaultsThatIsRepeatedWritesNothingTwice(t *testing.T) {
	t.Parallel()
	e := inRepair(t, false)
	e.host.AddIssue(repo, 40)
	e.reports(otherFault("known", 40), otherFault("one", 0), otherFault("two", 0), otherFault("three", 0), otherFault("four", 0))
	// The decision is rolled back at its end, then made again.
	e.reactor.fault = func(context.Context, store.Tx) error { return errors.New("a crash") }
	if err := e.reactor.ProcessAll(e.ctx); err == nil {
		t.Fatal("the decision did not fail")
	}
	if issues, _ := e.written(); len(issues) != 1 || len(issues[0].Comments) != 0 {
		t.Fatalf("a decision that did not stand wrote %+v", issues)
	}
	e.restart()
	// The answer to the first new issue is lost, and then GitHub is down.
	e.host.LoseFault()
	e.react()
	e.host.FailFaults(errors.New("HTTP 503"))
	e.restart()
	e.react()
	e.host.FailFaults(nil)
	for range 3 {
		e.restart()
		e.clock.Advance(closeRetryMax)
		e.react()
	}
	issues, comments := e.written()
	if len(issues) != 4 || len(issues[0].Comments) != 1 || len(comments) != 1 {
		t.Errorf("issues %+v, comments on the item %q", issues, comments)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventRepairFaultRecorded); n != 5 {
		t.Errorf("%d records, want 5", n)
	}
}

// A stop between a write and its record: the issue and the comments are found
// by their marks.
func TestFaultsWithoutTheirRecordsAreFoundByTheirMarks(t *testing.T) {
	t.Parallel()
	e := inRepair(t, false)
	e.host.AddIssue(repo, 40)
	e.reports(otherFault("known", 40), otherFault("one", 0), otherFault("two", 0), otherFault("three", 0), otherFault("four", 0))
	e.react()
	for _, forget := range []string{
		`ALTER TABLE events DISABLE TRIGGER USER`,
		`UPDATE events SET type = 'forgotten', key = 'forgotten/' || position
			WHERE type = 'item.fault_recorded' OR type = 'tracker.write_done' AND payload->>'kind' = 'file_faults'`,
		`ALTER TABLE events ENABLE TRIGGER USER`,
	} {
		if _, err := e.pool.Exec(e.ctx, forget); err != nil {
			t.Fatal(err)
		}
	}
	e.restart()
	e.react()
	issues, comments := e.written()
	if len(issues) != 4 || len(issues[0].Comments) != 1 || len(comments) != 1 {
		t.Errorf("issues %+v, comments on the item %q", issues, comments)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventRepairFaultRecorded); n != 5 {
		t.Errorf("%d records, want them written again", n)
	}
}

func TestAResultWithoutFaultsWritesNothing(t *testing.T) {
	t.Parallel()
	e := inRepair(t, false)
	e.finish(e.job, `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"x"}]}`)
	e.react()
	if issues, comments := e.written(); len(issues) != 0 || len(comments) != 0 || e.step() != flow.StepHandover {
		t.Errorf("step %s, issues %+v, comments %q", e.step(), issues, comments)
	}
}

func TestTheIssueOfTheFirstFaultOfARedBaseIsItsRepair(t *testing.T) {
	t.Parallel()
	for _, green := range []bool{false, true} {
		t.Run(fmt.Sprint("green again ", green), func(t *testing.T) {
			e := inRepair(t, true)
			want := []string{"701 repair"}
			if green {
				e.base(events.BaseGreen, headB, 1)
				want = []string{}
			}
			e.reports(otherFault("the base", 0), otherFault("another", 0))
			e.react()
			if issues, _ := e.written(); len(issues) != 2 {
				t.Fatalf("issues %+v", issues)
			}
			if got := e.repairs(); !slices.Equal(got, want) {
				t.Errorf("repairs %v, want %v", got, want)
			}
		})
	}
}
