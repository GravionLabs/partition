package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/store"
)

// lateDependencies is the fake tracker of an environment. With cut set, one
// report is written and then fails, as when the dispatcher stops before its
// record.
type lateDependencies struct {
	*fake.Tracker
	cut bool
}

func (l *lateDependencies) ReportAlerts(ctx context.Context, repo string, r events.AlertReport) ([]events.NamedAlerts, error) {
	named, err := l.Tracker.ReportAlerts(ctx, repo, r)
	if l.cut {
		l.cut = false
		return nil, errors.New("stopped")
	}
	return named, err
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

func TestAStoredRepositoryWithoutTheKeyHasNoDependencyIssues(t *testing.T) {
	t.Parallel()
	stored, err := DecodeRepositories([]store.Setting{{
		Scope: store.SettingScope{Repo: repo}, Name: SettingRepository,
		Value: json.RawMessage(`{"on":true,"base":"main","user":"a","flaky_issues":true}`),
	}})
	if err != nil || len(stored.Repos) != 1 || stored.Repos[0].DependencyIssues || !stored.Repos[0].FlakyIssues {
		t.Errorf("%+v, %v", stored.Repos, err)
	}
}

func TestAStoredRemovedKeyIsIgnored(t *testing.T) {
	t.Parallel()
	stored, err := DecodeRepositories([]store.Setting{{
		Scope: store.SettingScope{Repo: repo}, Name: SettingRepository,
		Value: json.RawMessage(`{"on":true,"base":"main","user":"a","dependency_issues":true,` +
			`"code_scanning":{"severity":"high","days":3},"secret_scanning":true}`),
	}})
	if err != nil || len(stored.Repos) != 1 || !stored.Repos[0].DependencyIssues || stored.Repos[0].Off {
		t.Errorf("%+v, %v", stored.Repos, err)
	}
}

// openAlerts are alerts of the age at the start of the test.
func (e *reactEnv) openAlerts(age time.Duration, numbers ...int) {
	read := events.DependencyAlerts{}
	for _, n := range numbers {
		read.Alerts = append(read.Alerts, events.DependencyAlert{Number: n, Package: "lodash", CreatedAt: e.clock.Now().Add(-age)})
	}
	e.tracker.SetDependencyAlerts(repo, read)
}

func (e *reactEnv) hour() {
	e.t.Helper()
	e.clock.Advance(time.Hour)
	e.react()
}

func alertsWrite(numbers string) string { return fake.WriteAlertsIssue + " " + repo + " " + numbers }

func TestAlertsAreReadOnceAnHourAndOnlyWithTheSwitch(t *testing.T) {
	t.Parallel()
	e, issues := dependencyEnv(t, true)
	e.react()
	e.react()
	e.clock.Advance(time.Hour - time.Second)
	e.react()
	// A restart reads no earlier.
	restarted := newReactOn(t, e.env, func() ReactorOptions {
		o := dependencyOptions(issues, true)
		o.Tracker = e.tracker
		return o
	}())
	restarted.react()
	if n := e.tracker.AlertReads(repo); n != 1 {
		t.Fatalf("%d reads", n)
	}
	e.clock.Advance(time.Second)
	e.react()
	if n := e.tracker.AlertReads(repo); n != 2 {
		t.Errorf("%d reads after an hour", n)
	}
	if n := e.tracker.AlertReads("other/repo"); n != 0 {
		t.Errorf("%d reads of another", n)
	}

	off, _ := dependencyEnv(t, false)
	off.react()
	if n := off.tracker.AlertReads(repo); n != 0 {
		t.Errorf("%d reads without the switch", n)
	}
}

func TestARepositoryThatIsSwitchedOffHasItsAlertsNotRead(t *testing.T) {
	t.Parallel()
	file := &config.File{Repos: []config.Repo{{Repo: repo, Base: "main", User: "owner", DependencyIssues: true, Off: true}}}
	issues := &lateDependencies{}
	e := newReactEnv(t, ReactorOptions{Dependencies: issues, Repositories: func() ReactorRepositories { return file }})
	issues.Tracker = e.tracker
	e.react()
	if n := e.tracker.AlertReads(repo); n != 0 {
		t.Errorf("%d reads", n)
	}
}

func TestDueAlertsGetOneIssue(t *testing.T) {
	t.Parallel()
	e, issues := dependencyEnv(t, true)
	e.openAlerts(alertDue-time.Second, 1, 2)
	e.react()
	e.expectFlaky()
	e.hour()
	e.expectFlaky(alertsWrite("1,2"))
	e.hour()
	restarted := newReactOn(t, e.env, func() ReactorOptions {
		o := dependencyOptions(issues, true)
		o.Tracker = e.tracker
		return o
	}())
	e.clock.Advance(time.Hour)
	restarted.react()
	e.expectFlaky(alertsWrite("1,2"))
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.DependencyAlertsReported); n != 1 {
		t.Errorf("%d records", n)
	}
}

func TestAnAlertIsNotToldAgainAndLaterOnesWaitForTheNextIssue(t *testing.T) {
	t.Parallel()
	e, _ := dependencyEnv(t, true)
	e.openAlerts(alertDue, 1)
	e.react()
	e.openAlerts(alertDue+2*time.Hour, 1, 2)
	e.hour()
	e.expectFlaky(alertsWrite("1"))
	// Closed, the fix waiting for the release: only the new one is told.
	e.tracker.CloseIssue(300)
	e.hour()
	e.expectFlaky(alertsWrite("1"), alertsWrite("2"))
	e.tracker.CloseIssue(301)
	e.hour()
	e.expectFlaky(alertsWrite("1"), alertsWrite("2"))
}

func TestAStopAfterTheAlertsIssueWasWrittenMakesNoSecondOne(t *testing.T) {
	t.Parallel()
	e, issues := dependencyEnv(t, true)
	issues.cut = true
	e.openAlerts(alertDue, 1)
	e.react()
	e.tracker.CloseIssue(300)
	e.hour()
	e.hour()
	e.expectFlaky(alertsWrite("1"))
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.DependencyAlertsReported); n != 1 {
		t.Errorf("%d records", n)
	}
}

func TestAFailedReadOfAlertsIsTriedAfterAnHourAndStopsNothing(t *testing.T) {
	t.Parallel()
	e, _ := dependencyEnv(t, true)
	e.openAlerts(alertDue, 1)
	e.tracker.Fail(errors.New("down"))
	e.react() // react fails the test when the loop returns an error
	e.tracker.Fail(nil)
	e.react()
	e.expectFlaky()
	e.hour()
	e.expectFlaky(alertsWrite("1"))
}

func TestWhatIsMissingForAlertsIsLoggedOncePerStart(t *testing.T) {
	t.Parallel()
	logs := &bytes.Buffer{}
	issues := &lateDependencies{}
	opts := dependencyOptions(issues, true)
	opts.Logger = slog.New(slog.NewTextHandler(logs, nil))
	e := newReactEnv(t, opts)
	issues.Tracker = e.tracker
	e.tracker.SetDependencyAlerts(repo, events.DependencyAlerts{Missing: "add the permission"})
	e.react()
	e.hour()
	if n := strings.Count(logs.String(), "add the permission"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, logs)
	}
	restarted := newReactOn(t, e.env, func() ReactorOptions {
		o := opts
		o.Tracker = e.tracker
		return o
	}())
	issues.Tracker = restarted.tracker
	restarted.tracker.SetDependencyAlerts(repo, events.DependencyAlerts{Missing: "add the permission"})
	e.clock.Advance(time.Hour)
	restarted.react()
	if n := strings.Count(logs.String(), "add the permission"); n != 2 {
		t.Errorf("after a restart logged %d times", n)
	}
}

func TestTheViewerSeesTheFieldsOfTheAlertRecords(t *testing.T) {
	t.Parallel()
	for typ, keys := range map[string][]string{
		events.DependencyAlertsRead:     {"repo", "at"},
		events.DependencyAlertsReported: {"repo", "issue", "alerts"},
	} {
		got := viewerData(store.StreamEvent{Event: store.Event{
			Source: store.SourceDispatcher, Type: typ,
			Payload: json.RawMessage(`{"repo":"o/r","at":"2026-12-24T00:00:00Z","issue":3,"alerts":[1],"other":"x"}`),
		}})
		for _, key := range keys {
			if _, ok := got[key]; !ok {
				t.Errorf("%s: %s is missing: %v", typ, key, got)
			}
		}
		if _, ok := got["other"]; ok {
			t.Errorf("%v", got)
		}
	}
}
