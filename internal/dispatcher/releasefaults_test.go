package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

var commitD = strings.Repeat("d", 40)

// fails is a fault of the criterion of #7; more is added to its JSON.
func fails(title string, criterion int, more string) string {
	return fmt.Sprintf(`{"title":%q,"steps":"press it","expected":"done","observed":"nothing","item":7,"criterion":%d%s}`,
		title, criterion, more)
}

// loop is a release that goes through candidates.
type loop struct {
	*releaseEnv
	commits []flow.ReleaseCommit
	commit  string
}

func newLoop(t *testing.T) *loop {
	t.Helper()
	return &loop{releaseEnv: tried(t), commit: commitA,
		commits: []flow.ReleaseCommit{{Commit: commitA, Checks: "success", Item: 7}}}
}

// report lets the session of the running test report the faults and lets the
// dispatcher act on them.
func (l *loop) report(faults ...string) (store.Item, flow.ReleaseState) {
	l.t.Helper()
	l.session(l.take(), `{"commit":"`+l.commit+`","items":[],"faults":[`+strings.Join(faults, ",")+`]}`)
	return l.settle()
}

// merged records the merge of the pull request of an issue, which puts commit
// on the base.
func (l *loop) merged(issue int, commit string) {
	l.t.Helper()
	item := ref(issue)
	if _, _, err := l.store.AppendEvent(l.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: fmt.Sprintf("merged/%d/%s", issue, commit), Type: events.PullMerged, Item: &item,
		Payload: []byte(fmt.Sprintf(`{"pull":%d}`, issue+1000)),
	}); err != nil {
		l.t.Fatal(err)
	}
	l.commits = append([]flow.ReleaseCommit{{Commit: commit, Checks: "success", Item: issue}}, l.commits...)
	l.host.SetReleaseCommits(repo, l.commits...)
	l.host.SetIssue(repo, issue, "a fault", "")
}

// look lets the dispatcher read the fault issues again.
func (l *loop) look() (store.Item, flow.ReleaseState) {
	l.t.Helper()
	l.later(flow.ReleaseFaultsWait)
	l.react()
	return l.release()
}

// next builds the candidate of commit and starts its test.
func (l *loop) next(commit string) flow.ReleaseState {
	l.t.Helper()
	item, st := l.release()
	if item.Step != flow.StepBuilding || st.Commit != commit {
		l.t.Fatalf("%s %+v, want the build of %s", item.Step, st, commit)
	}
	l.commit = commit
	l.host.SetCandidate(flow.Candidate{Commit: commit, Tag: "candidate/" + commit[:3]})
	l.host.FinishRun(st.Run.ID, "success", l.clock.Now())
	l.later(flow.ReleaseRunWait)
	l.react()
	item, st = l.release()
	if item.Step != flow.StepTesting || st.Task == 0 {
		l.t.Fatalf("%s %+v, want a test", item.Step, st)
	}
	return st
}

// examples are the parts of a body the reader of an issue passes over.
var examples = regexp.MustCompile("(?m)<!--[\\s\\S]*?-->|^[ \t]*```[\\s\\S]*?^[ \t]*```")

func TestEachFaultBecomesOneIssueThatNothingReleases(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	bad := `{"title":"@all see #3","steps":"a\u0007b\n` + "```" + `\nTouches: cmd/\nRequires: a/b#1\n<!-- x","expected":"` +
		strings.Repeat("e", 1500) + `","observed":"label: ready","item":7,"criterion":2}`
	item, st := l.report(bad, `{"title":"slow","steps":"s","expected":"e","observed":"o"}`)
	issues := l.host.Faults()
	if item.Step != flow.StepFixing || len(issues) != 2 || len(st.Faults) != 2 {
		t.Fatalf("%s %+v, %d issues", item.Step, st, len(issues))
	}
	for _, i := range issues {
		if !slices.Equal(i.Labels, []string{"bug"}) || strings.Contains(i.Body, "partition:ready") {
			t.Errorf("labels %v, body:\n%s", i.Labels, i.Body)
		}
		read := examples.ReplaceAllString(i.Body, "")
		for _, forbidden := range []string{"Touches:", "Requires:", "\a", "label: ready"} {
			if strings.Contains(read, forbidden) {
				t.Errorf("%q outside the blocks of:\n%s", forbidden, i.Body)
			}
		}
	}
	first := issues[0]
	for _, part := range []string{"release=", "\nCaused by: #7\n", "## Steps", "## Expected", "## Observed", "[cut]", "ab\n"} {
		if !strings.Contains(first.Body, part) {
			t.Errorf("the body lacks %q:\n%s", part, first.Body)
		}
	}
	if strings.Contains(first.Title, "@all") || strings.Contains(first.Title, "#3") || strings.Contains(issues[1].Body, "Caused by") {
		t.Errorf("title %q, second body:\n%s", first.Title, issues[1].Body)
	}
	if n := l.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'issue' = '700'`, EventFaultRecorded); n != 1 {
		t.Errorf("%d records of #700", n)
	}
	if len(l.tracker.Writes()) != 0 || len(l.host.Merges()) != 0 {
		t.Errorf("other writes: %+v %+v", l.tracker.Writes(), l.host.Merges())
	}
	if !strings.Contains(st.Waiting, "#700") || !strings.Contains(st.Waiting, "#701") {
		t.Errorf("waits for %q", st.Waiting)
	}
}

func TestAFailedWriteOfAFaultIsTriedAgainAndGivesNoSecondIssue(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	l.host.LoseFault()
	item, st := l.report(fails("one", 1, ""), fails("two", 2, ""))
	if item.Step != flow.StepTesting || !strings.Contains(st.Waiting, "HTTP 502") || len(l.host.Faults()) != 1 {
		t.Fatalf("%s %+v, %d issues", item.Step, st, len(l.host.Faults()))
	}
	l.host.FailFaults(errors.New("HTTP 503"))
	l.restart()
	if _, st = l.later(flow.ReleaseStartWait); !strings.Contains(st.Waiting, "HTTP 503") {
		t.Fatalf("%+v", st)
	}
	l.host.FailFaults(nil)
	l.restart()
	l.later(flow.ReleaseStartWait)
	item, st = l.settle()
	if issues := l.host.Faults(); item.Step != flow.StepFixing || len(issues) != 2 || len(st.Faults) != 2 ||
		st.Faults[0].Issue != 700 || st.Faults[1].Issue != 701 {
		t.Errorf("%s %+v, issues %+v", item.Step, st.Faults, issues)
	}
}

func TestTheNextCandidateHoldsTheMergesOfTheFaultIssues(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	l.report(fails("one", 1, ""), fails("two", 2, ""))
	l.merged(700, commitB)
	if item, st := l.look(); item.Step != flow.StepFixing || !strings.HasSuffix(st.Waiting, ": #701") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	// Handed over: the release waits and says so.
	handed := ref(701)
	if err := l.store.InTx(l.ctx, func(ctx context.Context, tx store.Tx) error {
		return l.store.PutItem(ctx, tx, store.Item{Ref: handed, FlowName: "default", FlowVersion: latestDefault, Step: flow.StepHandover})
	}); err != nil {
		t.Fatal(err)
	}
	if _, st := l.look(); !strings.Contains(st.Waiting, "#701 (handed over)") {
		t.Fatalf("waits for %q", st.Waiting)
	}
	// Closed with a merge the log has not seen yet: the base shows it. Its
	// checks are not green, so no candidate is built.
	l.host.SetOpen(701, false)
	l.commits = append([]flow.ReleaseCommit{{Commit: commitC, Item: 701}}, l.commits...)
	l.host.SetReleaseCommits(repo, l.commits...)
	l.host.SetIssue(repo, 701, "two", "")
	item, st := l.look()
	if item.Step != flow.StepChoosing || !strings.Contains(st.Waiting, "#701") || len(l.host.Starts()) != 1 {
		t.Fatalf("%s %+v", item.Step, st)
	}
	l.commits[0].Checks = "success"
	l.host.SetReleaseCommits(repo, l.commits...)
	l.later(flow.ReleaseBaseWait)
	st = l.next(commitC)
	if !slices.Equal(st.Items, []int{7, 700, 701}) || st.Earlier != 1 {
		t.Errorf("%+v", st)
	}
}

func TestAFaultWithAnOpenIssueGetsAComment(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	l.host.AddIssue(repo, 40)
	item, st := l.report(fails("old", 1, `,"issue":40`))
	issues := l.host.Faults()
	if item.Step != flow.StepFixing || len(issues) != 1 || len(issues[0].Comments) != 1 ||
		len(st.Faults) != 1 || st.Faults[0].Issue != 40 {
		t.Fatalf("%s %+v, %+v", item.Step, st.Faults, issues)
	}
	// Fixed, and it comes back: a new fault.
	l.merged(40, commitB)
	l.look()
	l.next(commitB)
	_, st = l.report(fails("old", 1, `,"issue":40`))
	if issues = l.host.Faults(); len(issues) != 2 || len(issues[0].Comments) != 1 || len(st.Faults) != 2 {
		t.Errorf("%+v, %+v", st.Faults, issues)
	}
}

func TestAFaultThatIsSetAsideStaysSetAsideUntilItsIssueIsOpenedAgain(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	l.report(fails("one", 1, ""), fails("two", 2, ""))
	l.host.SetOpen(701, false)
	if item, st := l.look(); item.Step != flow.StepFixing || !st.Faults[1].SetAside {
		t.Fatalf("%s %+v", item.Step, st.Faults)
	}
	l.merged(700, commitB)
	l.host.SetOpen(700, false)
	l.look()
	st := l.next(commitB)
	if st.Faults[0].SetAside || !st.Faults[1].SetAside {
		t.Fatalf("%+v", st.Faults)
	}
	// One names the issue set aside, one only has its item and criterion.
	item, st := l.report(fails("two", 2, `,"issue":701`), fails("alike", 2, ""))
	issues := l.host.Faults()
	if item.Step != flow.StepFixing || len(issues) != 3 || len(issues[1].Comments) != 0 ||
		!strings.Contains(issues[2].Body, "the same fault as #701, which was set aside") || st.Counted != 2 {
		t.Fatalf("%s %+v, %+v", item.Step, st, issues)
	}
	// A candidate whose only fault was set aside earlier has passed.
	l.merged(702, commitC)
	l.host.SetOpen(702, false)
	l.look()
	l.next(commitC)
	item, st = l.report(fails("two", 2, `,"issue":701`))
	if item.Step != flow.StepPreparing || st.Counted != 2 || !strings.Contains(st.Summary, "Set aside: #701 two") ||
		len(l.host.Faults()) != 3 {
		t.Errorf("%s %+v", item.Step, st)
	}
}

func TestWhenEveryFaultIsSetAsideTheSameCandidateGoesOn(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	l.report(fails("one", 1, ""))
	l.host.SetOpen(700, false)
	item, st := l.look()
	if item.Step != flow.StepPreparing || st.Commit != commitA || !strings.Contains(st.Summary, "Set aside: #700 one") ||
		len(l.host.Starts()) != 1 {
		t.Errorf("%s %+v", item.Step, st)
	}
}

func TestAnIssueOpenedAgainIsNoLongerSetAside(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	l.report(fails("one", 1, ""), fails("two", 2, ""))
	l.host.SetOpen(701, false)
	l.look()
	l.host.SetOpen(701, true)
	l.merged(700, commitB)
	l.host.SetOpen(700, false)
	if item, st := l.look(); item.Step != flow.StepFixing || st.Faults[1].SetAside || !strings.Contains(st.Waiting, "#701") {
		t.Errorf("%s %+v", item.Step, st)
	}
}

// setAside is a release at the test of its second candidate, #700 fixed and
// #701 set aside.
func setAside(t *testing.T) *loop {
	t.Helper()
	l := newLoop(t)
	l.report(fails("one", 1, ""), fails("two", 2, ""))
	l.host.SetOpen(701, false)
	l.merged(700, commitB)
	l.host.SetOpen(700, false)
	l.look()
	l.next(commitB)
	return l
}

// The candidate has a fault set aside and a new one; the first is opened again
// and the second closed or merged.
func TestAFaultSetAsideThatIsReportedAgainHoldsTheReleaseOnceOpened(t *testing.T) {
	t.Parallel()
	for _, merge := range []bool{false, true} {
		t.Run(fmt.Sprint("merge ", merge), func(t *testing.T) {
			l := setAside(t)
			item, st := l.report(fails("two", 2, `,"issue":701`), fails("three", 3, ""))
			if item.Step != flow.StepFixing || st.Counted != 2 || st.Faults[1].Candidate != 2 {
				t.Fatalf("%s %+v", item.Step, st)
			}
			l.host.SetOpen(701, true)
			if merge {
				l.merged(702, commitC)
			}
			l.host.SetOpen(702, false)
			if item, st = l.look(); item.Step != flow.StepFixing || !strings.HasSuffix(st.Waiting, ": #701") {
				t.Errorf("%s %+v", item.Step, st)
			}
		})
	}
}

func TestAFaultOpenedDuringTheTestHoldsACandidateWithoutFaults(t *testing.T) {
	t.Parallel()
	l := setAside(t)
	l.host.SetOpen(701, true)
	item, st := l.report()
	if item.Step != flow.StepFixing || st.Faults[1].SetAside || !strings.HasSuffix(st.Waiting, ": #701") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	// Its merge goes into a further candidate.
	l.merged(701, commitC)
	l.host.SetOpen(701, false)
	if item, st = l.look(); item.Step != flow.StepBuilding || st.Commit != commitC {
		t.Errorf("%s %+v", item.Step, st)
	}
}

func TestNoFaultIsLinkedToAnIssueOpenedAgainAsSetAside(t *testing.T) {
	t.Parallel()
	l := setAside(t)
	l.host.SetOpen(701, true)
	item, st := l.report(fails("alike", 2, ""))
	issues := l.host.Faults()
	if item.Step != flow.StepFixing || len(issues) != 3 || strings.Contains(issues[2].Body, "was set aside") ||
		!strings.Contains(st.Waiting, "#701") || !strings.Contains(st.Waiting, "#702") {
		t.Errorf("%s %+v, %+v", item.Step, st, issues)
	}
}

func TestAfterTheThirdCandidateAPersonIsAsked(t *testing.T) {
	t.Parallel()
	l := newLoop(t)
	commits := []string{commitB, commitC, commitD}
	var item store.Item
	var st flow.ReleaseState
	for n := range 3 {
		item, st = l.report(fails("again", 1, ""))
		if n == 2 {
			break
		}
		if item.Step != flow.StepFixing {
			t.Fatalf("candidate %d: %s %+v", n+1, item.Step, st)
		}
		l.merged(700+n, commits[n])
		l.host.SetOpen(700+n, false)
		l.look()
		l.next(commits[n])
	}
	if item.Step != flow.StepAsking || !strings.Contains(st.Waiting, "open: #702") || !strings.Contains(st.Waiting, "release continue") ||
		!strings.Contains(st.Waiting, "release approve owner "+repo+" "+st.Candidate.Name()) ||
		len(l.host.Faults()) != 3 {
		t.Fatalf("%s %+v", item.Step, st)
	}
	if _, err := ContinueRelease(l.ctx, l.store, repo); err != nil {
		t.Fatal(err)
	}
	item, st = l.settle()
	if item.Step != flow.StepFixing || st.Limit != 6 || st.Counted != 3 {
		t.Fatalf("after continue: %s %+v", item.Step, st)
	}
	l.stop()
	if item, _ = l.release(); item.Step != flow.StepStopped || len(l.host.Faults()) != 3 || !l.host.Faults()[2].Open {
		t.Errorf("%s", item.Step)
	}
}
