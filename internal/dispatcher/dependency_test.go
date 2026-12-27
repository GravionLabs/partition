package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/store"
)

// ReportAlerts is cut as ReportDependency is.
func (l *lateDependencies) ReportAlerts(ctx context.Context, repo string, r events.AlertReport) ([]events.NamedAlerts, error) {
	named, err := l.Tracker.ReportAlerts(ctx, repo, r)
	if l.cut {
		l.cut = false
		return nil, errors.New("stopped")
	}
	return named, err
}

// lateDependencies is the fake tracker of an environment. With cut set, one
// report is written and then fails, as when the dispatcher stops before its
// record.
type lateDependencies struct {
	*fake.Tracker
	cut bool
}

func (l *lateDependencies) ReportDependency(ctx context.Context, repo string, r events.DependencyReport) (events.DependencyIssue, error) {
	issue, err := l.Tracker.ReportDependency(ctx, repo, r)
	if l.cut {
		l.cut = false
		return events.DependencyIssue{}, errors.New("stopped")
	}
	return issue, err
}

func dependencyOptions(issues *lateDependencies, on bool) ReactorOptions {
	opts := ReactorOptions{Dependencies: issues, DependencyBase: func(string) string { return "main" }}
	if on {
		opts.DependencyRepos = []string{repo}
	}
	return opts
}

func dependencyEnv(t *testing.T, on bool) (*reactEnv, *lateDependencies) {
	t.Helper()
	issues := &lateDependencies{}
	e := newReactEnv(t, dependencyOptions(issues, on))
	issues.Tracker = e.tracker
	return e, issues
}

func (e *reactEnv) observed(typ, key string, payload any) {
	e.t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: key, Type: typ, Payload: data,
	}); err != nil {
		e.t.Fatal(err)
	}
}

// update is pull request 12 of a bot on a head.
func update(head string) events.Pull {
	return events.Pull{Pull: 12, Head: head, HeadRef: "renovate/go-1.x", BaseRef: "main", Author: "renovate[bot]", AuthorType: "Bot"}
}

func (e *reactEnv) head(p events.Pull) {
	e.t.Helper()
	e.observed(events.PullHeadChanged, events.HeadKey(repo, p.Pull, p.Head), p)
}

func (e *reactEnv) checked(pull int, head, conclusion string) {
	e.t.Helper()
	e.observed(events.ChecksCompleted, events.ChecksKey(repo, pull, head, conclusion),
		events.Checks{Pull: pull, Head: head, Conclusion: conclusion, Failed: []events.FailedCheck{{Name: "test"}}})
}

// red is pull request 12 with red checks on a head.
func (e *reactEnv) red(head string) {
	e.t.Helper()
	e.head(update(head))
	e.checked(12, head, events.ConclusionFailure)
}

func (e *reactEnv) baseIs(typ, commit string) {
	e.t.Helper()
	e.observed(typ, events.BaseKey(repo, typ, commit, 0), events.GreenBase{Repo: repo, Branch: "main", Commit: commit})
}

func (e *reactEnv) records() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1`, events.DependencyReported)
}

func TestARedDependencyUpdateGetsOneIssue(t *testing.T) {
	e, issues := dependencyEnv(t, true)
	e.head(update("a"))
	e.react()
	e.expectFlaky()
	e.checked(12, "a", events.ConclusionFailure)
	e.react()
	e.react()
	// The same event again, and a restart of the loop.
	e.checked(12, "a", events.ConclusionFailure)
	restarted := newReactOn(t, e.env, func() ReactorOptions {
		o := dependencyOptions(issues, true)
		o.Tracker = e.tracker
		return o
	}())
	restarted.react()
	e.expectFlaky("dependency_issue 12 red a")
	e.none()
	if n := e.count(`SELECT count(*) FROM items`); n != 0 {
		t.Errorf("%d items", n)
	}
}

func TestOnlyUpdatesOfABotCount(t *testing.T) {
	for name, change := range map[string]func(*events.Pull){
		"a person":       func(p *events.Pull) { p.AuthorType, p.Author = "User", "alice" },
		"another branch": func(p *events.Pull) { p.HeadRef = "feat/1-renovate" },
		"a fork":         func(p *events.Pull) { p.Fork = true },
		"another base":   func(p *events.Pull) { p.BaseRef = "release/next" },
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := dependencyEnv(t, true)
			p := update("a")
			change(&p)
			e.head(p)
			e.checked(12, "a", events.ConclusionFailure)
			e.react()
			e.expectFlaky()
			if n := e.records(); n != 0 {
				t.Errorf("%d records", n)
			}
		})
	}
	t.Run("dependabot", func(t *testing.T) {
		e, _ := dependencyEnv(t, true)
		p := update("a")
		p.HeadRef = "dependabot/npm/x"
		e.head(p)
		e.checked(12, "a", events.ConclusionFailure)
		e.react()
		e.expectFlaky("dependency_issue 12 red a")
	})
}

// An event of before the author was logged is left to the tracker, and its
// answer is kept.
func TestAnUpdateWithoutAuthorIsDecidedByTheTracker(t *testing.T) {
	e, _ := dependencyEnv(t, true)
	e.tracker.NotADependency(repo, 12)
	p := update("a")
	p.Author, p.AuthorType = "", ""
	e.head(p)
	e.checked(12, "a", events.ConclusionFailure)
	e.react()
	n := e.records()
	p.Head = "b"
	e.head(p)
	e.checked(12, "b", events.ConclusionFailure)
	e.react()
	e.expectFlaky()
	if got := e.records(); got != n {
		t.Errorf("asked again: %d records, then %d", n, got)
	}
}

func TestAGreenOrUncheckedUpdateGetsNoIssue(t *testing.T) {
	e, _ := dependencyEnv(t, true)
	e.head(update("a"))
	e.checked(12, "a", events.ConclusionSuccess)
	e.react()
	// The failure was that of the head before.
	e.head(update("b"))
	e.react()
	e.expectFlaky()
}

func TestWithoutTheSwitchThereIsNoDependencyIssue(t *testing.T) {
	e, _ := dependencyEnv(t, false)
	e.red("a")
	e.react()
	e.expectFlaky()
}

func TestAStopAfterTheIssueWasWrittenMakesNoSecondOne(t *testing.T) {
	e, issues := dependencyEnv(t, true)
	issues.cut = true
	e.red("a")
	e.react()
	e.clock.Advance(closeRetry)
	e.react()
	e.react()
	e.expectFlaky("dependency_issue 12 red a")
}

func TestAnIssueWhoseRecordWasCutOffStillLearnsTheEnd(t *testing.T) {
	e, issues := dependencyEnv(t, true)
	issues.cut = true
	e.red("a")
	e.react()
	e.observed(events.PullMerged, events.MergedKey(repo, 12), update("a"))
	e.clock.Advance(closeRetry)
	e.react()
	e.react()
	e.expectFlaky("dependency_issue 12 red a", "dependency_comment 12 merged a")
}

func TestARedBaseHoldsTheIssueBack(t *testing.T) {
	e, _ := dependencyEnv(t, true)
	e.baseIs(events.BaseRed, "c1")
	e.red("a")
	e.react()
	e.expectFlaky()
	e.baseIs(events.BaseGreen, "c2")
	e.react()
	e.expectFlaky("dependency_issue 12 red a")
}

func TestANewRedHeadAndTheEndAreComments(t *testing.T) {
	for name, c := range map[string]struct {
		end  func(e *reactEnv)
		want string
	}{
		"green": {func(e *reactEnv) { e.checked(12, "b", events.ConclusionSuccess) }, "green"},
		"merged": {func(e *reactEnv) {
			e.observed(events.PullMerged, events.MergedKey(repo, 12), update("b"))
		}, "merged"},
		"closed": {func(e *reactEnv) {
			e.observed(events.PullClosed, events.ClosedKey(repo, 12, "b"), update("b"))
		}, "closed"},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := dependencyEnv(t, true)
			e.red("a")
			e.react()
			e.red("b")
			e.react()
			c.end(e)
			e.react()
			e.react()
			// A second end says nothing more.
			e.observed(events.PullClosed, events.ClosedKey(repo, 12, "z"), update("b"))
			e.react()
			e.expectFlaky("dependency_issue 12 red a", "dependency_comment 12 red b", "dependency_comment 12 "+c.want+" b")
		})
	}
}

func TestACommentOnADependencyIssueThatIsNotDueWaits(t *testing.T) {
	e, _ := dependencyEnv(t, true)
	e.red("a")
	e.react()
	e.tracker.HoldDependencyComments(e.clock.Now().Add(time.Hour))
	e.red("b")
	e.react()
	e.tracker.HoldDependencyComments(time.Time{})
	e.react()
	e.expectFlaky("dependency_issue 12 red a")
	e.clock.Advance(time.Hour)
	e.react()
	e.expectFlaky("dependency_issue 12 red a", "dependency_comment 12 red b")
}

func TestAClosedDependencyIssueGetsNothingAndNoSuccessor(t *testing.T) {
	e, _ := dependencyEnv(t, true)
	e.red("a")
	e.react()
	e.tracker.CloseIssue(200)
	e.red("b")
	e.react()
	e.react()
	e.expectFlaky("dependency_issue 12 red a")
}

func TestAFailedDependencyIssueIsTriedAgainWithGrowingWaits(t *testing.T) {
	e, _ := dependencyEnv(t, true)
	e.tracker.Fail(errors.New("down"))
	e.red("a")
	e.react() // react fails the test when the loop returns an error
	e.clock.Advance(closeRetry)
	e.react()
	e.tracker.Fail(nil)
	// The second wait is twice the first.
	e.clock.Advance(closeRetry)
	e.react()
	e.expectFlaky()
	e.clock.Advance(closeRetry)
	e.react()
	e.expectFlaky("dependency_issue 12 red a")
}

func TestEveryRedUpdateGetsItsOwnIssue(t *testing.T) {
	e, _ := dependencyEnv(t, true)
	for _, n := range []int{12, 13} {
		p := update("h" + strconv.Itoa(n))
		p.Pull = n
		e.head(p)
		e.checked(n, p.Head, events.ConclusionFailure)
	}
	e.react()
	if got := e.flakyWrites(); !slices.Equal(got, []string{"dependency_issue 12 red h12", "dependency_issue 13 red h13"}) {
		t.Errorf("%q", got)
	}
}

func TestAStoredRepositoryWithoutTheKeyHasNoDependencyIssues(t *testing.T) {
	stored, err := DecodeRepositories([]store.Setting{{
		Scope: store.SettingScope{Repo: repo}, Name: SettingRepository,
		Value: json.RawMessage(`{"on":true,"base":"main","user":"a","flaky_issues":true}`),
	}})
	if err != nil || len(stored.Repos) != 1 || stored.Repos[0].DependencyIssues || !stored.Repos[0].FlakyIssues {
		t.Errorf("%+v, %v", stored.Repos, err)
	}
}

func TestTheViewerSeesTheFieldsOfADependencyRecord(t *testing.T) {
	got := viewerData(store.StreamEvent{Event: store.Event{
		Source: store.SourceDispatcher, Type: events.DependencyReported,
		Payload: json.RawMessage(`{"repo":"o/r","pull":12,"head":"a","news":"red","issue":3,"other":"x"}`),
	}})
	for _, key := range []string{"repo", "pull", "head", "news", "issue"} {
		if _, ok := got[key]; !ok {
			t.Errorf("%s is missing: %v", key, got)
		}
	}
	if _, ok := got["other"]; ok {
		t.Errorf("%v", got)
	}
}
