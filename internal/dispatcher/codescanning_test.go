package dispatcher

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// lateScanning creates the issue and loses the answer once, as a stop between
// the write and its record does.
type lateScanning struct {
	*fake.Tracker
	lose bool
	// since is that of the last listing of the issues.
	since time.Time
}

func (l *lateScanning) CodeScanningIssues(ctx context.Context, repo string, since time.Time) ([]events.CodeScanningIssue, error) {
	l.since = since
	return l.Tracker.CodeScanningIssues(ctx, repo, since)
}

func (l *lateScanning) ReportCodeScanning(ctx context.Context, repo string, r events.CodeScanningReport) (int, error) {
	n, err := l.Tracker.ReportCodeScanning(ctx, repo, r)
	if l.lose {
		l.lose = false
		return 0, errors.New("stopped")
	}
	return n, err
}

func scanningEnv(t *testing.T, opts ReactorOptions) (*reactEnv, *lateScanning) {
	t.Helper()
	tracker := &lateScanning{}
	opts.CodeScanning = tracker
	if opts.CodeScanningRepos == nil {
		opts.CodeScanningRepos = map[string]config.CodeScanning{repo: {}}
	}
	e := newReactEnv(t, opts)
	tracker.Tracker = e.tracker
	return e, tracker
}

// scanned are alerts of the severity and age.
func (e *reactEnv) scanned(severity string, age time.Duration, numbers ...int) []events.CodeScanningAlert {
	var out []events.CodeScanningAlert
	for _, n := range numbers {
		out = append(out, events.CodeScanningAlert{Number: n, Severity: severity, Rule: "js/sql-injection",
			Path: "secret/place.js", Line: 4, CreatedAt: e.clock.Now().Add(-age)})
	}
	return out
}

func (e *reactEnv) alertsAre(alerts ...[]events.CodeScanningAlert) {
	var read events.CodeScanningAlerts
	for _, a := range alerts {
		read.Alerts = append(read.Alerts, a...)
	}
	e.tracker.SetCodeScanningAlerts(repo, read)
}

func scanningWrites(e *reactEnv) []string {
	var out []string
	for _, w := range e.tracker.Writes() {
		if w.Kind == fake.WriteCodeScanningIssue {
			out = append(out, w.Text)
		}
	}
	return out
}

func expectScanning(t *testing.T, e *reactEnv, want ...string) {
	t.Helper()
	if got := scanningWrites(e); strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Errorf("writes %q, want %q", got, want)
	}
}

func TestDueCodeScanningAlertsGetOneIssue(t *testing.T) {
	e, _ := scanningEnv(t, ReactorOptions{})
	week := 7 * 24 * time.Hour
	e.alertsAre(e.scanned("high", week-2*time.Hour, 1), e.scanned("medium", 2*week, 2))
	e.react()
	// Too young, or below the severity.
	expectScanning(t, e)
	e.clock.Advance(time.Hour)
	e.react()
	expectScanning(t, e)
	e.clock.Advance(time.Hour)
	e.react()
	expectScanning(t, e, repo+" security 1")
	// A second read adds nothing.
	e.hour()
	expectScanning(t, e, repo+" security 1")
	if n := e.tracker.CodeScanningReads(repo); n != 4 {
		t.Errorf("%d reads", n)
	}
	// A later alert waits while the issue is open, then gets the next.
	e.alertsAre(e.scanned("high", 2*week, 1), e.scanned("critical", 2*week, 3))
	e.hour()
	expectScanning(t, e, repo+" security 1")
	e.tracker.CloseIssue(400)
	e.hour()
	expectScanning(t, e, repo+" security 1", repo+" security 3")
	// The log says nothing of where a flaw is.
	if n := e.count(`SELECT count(*) FROM events WHERE payload::text LIKE '%sql%' OR payload::text LIKE '%place%'`); n != 0 {
		t.Errorf("%d events name a rule or a file", n)
	}
}

func TestTheConfiguredSeverityDaysAndLabelCount(t *testing.T) {
	days, label := 1, "flaw"
	e, _ := scanningEnv(t, ReactorOptions{CodeScanningRepos: map[string]config.CodeScanning{
		repo: {Severity: "medium", Days: &days, Label: &label},
	}})
	e.alertsAre(e.scanned("medium", 25*time.Hour, 1), e.scanned("low", 25*time.Hour, 2), e.scanned("", 25*time.Hour, 3),
		e.scanned("high", 22*time.Hour, 4))
	e.react()
	expectScanning(t, e, repo+" flaw 1")
}

func TestCodeScanningAlertsAreReadOnceAnHour(t *testing.T) {
	e, tracker := scanningEnv(t, ReactorOptions{})
	e.react()
	e.react()
	e.clock.Advance(time.Hour - time.Second)
	restarted := newReactOn(t, e.env, ReactorOptions{CodeScanning: tracker, Tracker: e.tracker,
		CodeScanningRepos: map[string]config.CodeScanning{repo: {}}})
	restarted.react()
	if n := e.tracker.CodeScanningReads(repo); n != 1 {
		t.Errorf("%d reads", n)
	}
}

func TestAStopAfterTheWriteOfACodeScanningIssueWritesNoSecond(t *testing.T) {
	for _, closed := range []bool{false, true} {
		e, tracker := scanningEnv(t, ReactorOptions{})
		tracker.lose = true
		e.alertsAre(e.scanned("high", 8*24*time.Hour, 1))
		e.react()
		if closed {
			e.tracker.CloseIssue(400)
		}
		e.hour()
		e.hour()
		expectScanning(t, e, repo+" security 1")
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.CodeScanningReported); n != 1 {
			t.Errorf("closed %v: %d records", closed, n)
		}
	}
}

func TestAFailedWriteOfACodeScanningIssueIsMadeWithTheNextRead(t *testing.T) {
	e, _ := scanningEnv(t, ReactorOptions{})
	// A batch that was recorded and never written.
	if err := e.reactor.recordAlerts(e.ctx, events.CodeScanningDue, "code-scanning/"+repo+"@old",
		codeScanningRecord{Repo: repo, Batch: "old", Alerts: []int{1}, At: e.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	e.alertsAre(e.scanned("high", 8*24*time.Hour, 1))
	e.react()
	expectScanning(t, e, repo+" security 1")
}

func TestABatchBeforeTheLastIssueIsNotLookedForAgain(t *testing.T) {
	e, tracker := scanningEnv(t, ReactorOptions{})
	// A write of 1 that failed: its batch stays without an issue.
	if err := e.reactor.recordAlerts(e.ctx, events.CodeScanningDue, "code-scanning/"+repo+"@old",
		codeScanningRecord{Repo: repo, Batch: "old", Alerts: []int{1}, At: e.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	e.alertsAre(e.scanned("high", 8*24*time.Hour, 1))
	e.hour()
	if tracker.since.IsZero() {
		t.Error("a batch without an issue is not looked for")
	}
	e.tracker.CloseIssue(400)
	e.alertsAre(e.scanned("high", 8*24*time.Hour, 2))
	e.hour()
	if !tracker.since.IsZero() {
		t.Errorf("looked since %v", tracker.since)
	}
	expectScanning(t, e, repo+" security 1", repo+" security 2")
}

func TestARepositoryThatIsSwitchedOffHasItsCodeScanningAlertsNotRead(t *testing.T) {
	file := &config.File{Repos: []config.Repo{{Repo: repo, Base: "main", User: "owner", CodeScanning: &config.CodeScanning{}, Off: true}}}
	e, _ := scanningEnv(t, ReactorOptions{Repositories: func() ReactorRepositories { return file }})
	e.react()
	if n := e.tracker.CodeScanningReads(repo); n != 0 {
		t.Errorf("%d reads", n)
	}
}

func TestWhatIsMissingForCodeScanningIsLoggedOnce(t *testing.T) {
	logs := &bytes.Buffer{}
	e, _ := scanningEnv(t, ReactorOptions{Logger: slog.New(slog.NewTextHandler(logs, nil))})
	e.tracker.SetCodeScanningAlerts(repo, events.CodeScanningAlerts{Missing: "add the permission"})
	e.react()
	e.hour()
	if n := strings.Count(logs.String(), "add the permission"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, logs)
	}
	expectScanning(t, e)
}

func installationWith(permissions map[string]string, err error) func(context.Context, string) (github.Installation, error) {
	return func(context.Context, string) (github.Installation, error) {
		return github.Installation{Permissions: permissions}, err
	}
}

func TestCodeScanningNeedsItsPermission(t *testing.T) {
	ctx := context.Background()
	for _, level := range []string{"read", "write"} {
		if err := CodeScanningRefusal(ctx, repo, installationWith(map[string]string{"security_events": level}, nil)); err != nil {
			t.Error(err)
		}
	}
	for name, installation := range map[string]func(context.Context, string) (github.Installation, error){
		"no app":        nil,
		"not granted":   installationWith(map[string]string{"issues": "write"}, nil),
		"not installed": installationWith(nil, github.ErrNotFound),
		"not read":      installationWith(nil, errors.New("down")),
		"suspended": func(context.Context, string) (github.Installation, error) {
			return github.Installation{Suspended: true, Permissions: map[string]string{"security_events": "read"}}, nil
		},
	} {
		err := CodeScanningRefusal(ctx, repo, installation)
		if err == nil || !strings.Contains(err.Error(), "permission Code scanning alerts: read") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheWebRefusesCodeScanningWithoutThePermission(t *testing.T) {
	permissions := map[string]string{}
	e := newPeopleEnv(t, Options{Installation: func(context.Context, string) (github.Installation, error) {
		return github.Installation{Permissions: permissions}, nil
	}})
	admin := e.access("guest", "boss")
	set := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))
	with := repoValue(t, "owner", map[string]any{"code_scanning": map[string]any{"severity": "critical"}})
	out := e.refused(admin, repoChange(repo, set.Revision, with), http.StatusBadRequest, "invalid_value")
	if !strings.Contains(out, "permission Code scanning alerts: read") {
		t.Error(out)
	}
	permissions["security_events"] = "read"
	set = e.changed(admin, repoChange(repo, set.Revision, with))
	if r, _ := e.stored(repo); r.CodeScanning == nil || r.CodeScanning.Severity != "critical" {
		t.Errorf("%+v", r.CodeScanning)
	}
	// What is on stays changeable and can be switched off without it.
	delete(permissions, "security_events")
	set = e.changed(admin, repoChange(repo, set.Revision, with))
	e.changed(admin, repoChange(repo, set.Revision, repoValue(t, "owner", nil)))
	if r, _ := e.stored(repo); r.CodeScanning != nil {
		t.Errorf("%+v", r.CodeScanning)
	}
}

func TestTheViewerSeesTheFieldsOfTheCodeScanningRecords(t *testing.T) {
	for _, typ := range []string{events.CodeScanningRead, events.CodeScanningDue, events.CodeScanningReported} {
		got := viewerData(store.StreamEvent{Event: store.Event{
			Source: store.SourceDispatcher, Type: typ,
			Payload: []byte(`{"repo":"o/r","other":"x"}`),
		}})
		if _, ok := got["repo"]; !ok || len(got) != 1 {
			t.Errorf("%s: %v", typ, got)
		}
	}
}
