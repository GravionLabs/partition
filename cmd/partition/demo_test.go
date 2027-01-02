package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
	"github.com/jackc/pgx/v5/pgxpool"
)

// demoConfig is the configuration of the demo as its first start writes it,
// with a certificate for the proxy beside it.
func demoConfig(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../deploy/demo/partition.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, sub := range []string{"config", "tls"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := dispatcher.WriteCert("proxy", filepath.Join(dir, "tls/proxy.crt"), filepath.Join(dir, "tls/proxy.key"), time.Now()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config/partition.yaml")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(data), "__PORT__", "8449")), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func demoStore(t *testing.T) (*pgxpool.Pool, *store.Store) {
	t.Helper()
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	pool, err := store.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return pool, s
}

func runDemo(args ...string) (int, string) {
	var out, errOut strings.Builder
	code := run(append([]string{"demo"}, args...), &out, &errOut)
	return code, out.String() + errOut.String()
}

// Not parallel: it sets environment variables.
func TestDemoLoadBringsInOneMomentOfADelivery(t *testing.T) {
	config := demoConfig(t)
	pool, s := demoStore(t)
	ctx := context.Background()
	account := filepath.Join(t.TempDir(), "account")
	if err := os.WriteFile(account, []byte("sub-of-demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A day that began ten minutes ago: what is finished still counts as of it.
	start := time.Now()
	if code, out := runDemo("load", "--config", config, "--account-file", account, "--since-midnight", "10m"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}

	if user, err := s.AccountUser(ctx, "sub-of-demo"); err != nil || user != demo.User {
		t.Errorf("the account is linked to %q, %v", user, err)
	}
	reader := store.Reader{User: demo.User, All: true}
	users := map[string]string{demo.Shop: demo.User, demo.Mobile: demo.User}
	state, err := s.ReadState(ctx, reader, users, store.InWork{})
	if err != nil {
		t.Fatal(err)
	}
	steps := map[string]int{}
	for _, i := range state.Items {
		steps[i.Step]++
		if i.Title == "" {
			t.Errorf("%s has no title", i.Ref)
		}
	}
	if steps[flow.StepMerged] != 5 || steps[flow.StepHandover] != 2 || len(state.Leases) != 3 || len(state.WaitingJobs) != 3 {
		t.Errorf("steps %v, %d leases, %d waiting jobs", steps, len(state.Leases), len(state.WaitingJobs))
	}
	var done, failed, running store.TaskState
	for _, task := range state.Tasks {
		switch {
		case task.Step == flow.StepDone:
			done = task
		case task.Step == flow.StepFailed:
			failed = task
		case task.Lease != nil:
			running = task
		}
	}
	if len(state.Tasks) != 5 || len(done.Wrote) != 1 || done.EndedAt == nil || failed.Reason == "" || failed.EndedAt == nil ||
		running.Lease == nil || running.RequestedAt == nil {
		t.Errorf("tasks %+v", state.Tasks)
	}
	for _, w := range state.Workers {
		if w.LastSeen == nil || w.LastSeen.Before(start) || w.Used != w.Slots {
			t.Errorf("worker %+v", w)
		}
	}
	for _, l := range state.Leases {
		if l.ExpiresAt.Before(start.AddDate(1, 0, 0)) {
			t.Errorf("the lease of %s ends at %s", l.Item, l.ExpiresAt)
		}
	}
	totals, err := report.ReadTotals(ctx, s, reader, users, start.Add(-10*time.Minute), time.Now().Add(time.Minute), "")
	if err != nil {
		t.Fatal(err)
	}
	if totals.Merged != 4 || totals.MergedByHand != 1 || totals.Handovers != 3 || totals.MedianLead == nil || totals.Cost.USD == nil || totals.DoubleTakes != 0 {
		t.Errorf("figures of the day: %+v", totals)
	}
	// The dashboard shows findings by kind.
	// The reviews of the finished items began before the day of this demo.
	period, err := report.Read(ctx, s, start.Add(-24*time.Hour), time.Now().Add(time.Minute), "")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []protocol.FindingKind
	for _, k := range period.Rates.NewFindings {
		kinds = append(kinds, k.Kind)
	}
	if want := []protocol.FindingKind{protocol.KindCriterionMissed, protocol.KindTestMissing}; !slices.Equal(kinds, want) {
		t.Errorf("kinds of the findings: %v, want %v", kinds, want)
	}
	// One release waits for an approval, and each repository has an ended one.
	// The state has the two newest of each.
	// None is left to the flow, so the waiting one stays in its step.
	releases := map[string]string{}
	for _, r := range state.Releases {
		releases[r.Ref.Repo] += r.Step + " "
		if r.StepChangedAt == nil {
			t.Errorf("%s has no time of its step", r.Ref)
		}
	}
	if releases[demo.Shop] != "approval released " || releases[demo.Mobile] != "failed stopped " {
		t.Errorf("releases: %v", releases)
	}
	behind, err := s.ItemsBehind(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range behind {
		if ref.Kind == store.KindRelease {
			t.Errorf("%s is left to the flow", ref)
		}
	}
	// The item a person merged after its handover has the events of a real one.
	person := store.ItemRef{Repo: demo.Shop, Number: 103}
	logged, err := s.EventsAfter(ctx, person, 0)
	if err != nil {
		t.Fatal(err)
	}
	var trail []string
	for _, ev := range logged {
		switch ev.Type {
		case events.PullMerged, events.ItemWithdrawn, events.ItemClosed:
			trail = append(trail, ev.Source+" "+ev.Type)
		case flow.EventStepChanged:
			var p struct{ From, To string }
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.From == flow.StepHandover || p.To == flow.StepHandover {
				trail = append(trail, p.From+" to "+p.To)
			}
		case flow.EventMergeDone:
			t.Error("the dispatcher merged the item of a person")
		}
	}
	want := []string{"merge to handover", "github pull_request.merged", "github item.withdrawn", "github item.closed", "handover to merged"}
	if !slices.Equal(trail, want) {
		t.Errorf("events of %s: %v, want %v", person, trail, want)
	}
	blocked, err := demo.Blocked(ctx, s)
	if err != nil || len(blocked) != 3 {
		t.Errorf("blocked issues: %+v, %v", blocked, err)
	}

	// The intake has a proposal and an issue without a mark, each with its
	// title, as the dispatcher of the demo serves it.
	intake, err := demo.LoadIntake(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	stored, _, err := loadSettings(config, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	repos, err := dispatcher.NewStoredRepositories(ctx, s, stored, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	server, err := dispatcher.New(dispatcher.Options{
		Store: s, Held: intake.HeldOf, SeenProposal: intake.SeenProposal, OpenIssues: intake,
		Repositories: func() dispatcher.ReadRepositories { return repos.Current() },
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.CreateReadToken(ctx, demo.User, true)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, protocol.PathIntake, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	answer := httptest.NewRecorder()
	server.Handler().ServeHTTP(answer, request)
	var listed protocol.ReadIntake
	if err := json.Unmarshal(answer.Body.Bytes(), &listed); err != nil || answer.Code != http.StatusOK {
		t.Fatalf("intake: %d %s", answer.Code, answer.Body)
	}
	var entries []string
	for _, i := range listed.Issues {
		if i.Title == "" || i.CreatedAt == nil {
			t.Errorf("%s#%d has no title or age", i.Repo, i.Number)
		}
		entries = append(entries, fmt.Sprintf("%s#%d %s", i.Repo, i.Number, i.Code))
	}
	wantIntake := []string{"acme/field-service-mobile-app#47 blocked", "acme/shop#115 blocked", "acme/shop#116 proposal", "acme/shop#117 no_mark", "acme/shop#120 blocked"}
	if !slices.Equal(entries, wantIntake) || len(listed.UnreadRepos) != 0 {
		t.Errorf("intake: %v, unread %v", entries, listed.UnreadRepos)
	}

	// The open issues are those partition does not have, and the text of an
	// issue of the intake is there to be handed over. One repository refines.
	get := func(path string, out any) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		answer := httptest.NewRecorder()
		server.Handler().ServeHTTP(answer, request)
		if err := json.Unmarshal(answer.Body.Bytes(), out); err != nil || answer.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, answer.Code, answer.Body)
		}
	}
	for repo, want := range map[string][]int{demo.Shop: {118, 119, 121}, demo.Mobile: {48}} {
		var open protocol.ReadOpenIssues
		get(protocol.PathOpenIssues+"?repo="+repo, &open)
		var numbers []int
		for _, i := range open.Issues {
			numbers = append(numbers, i.Number)
		}
		if !slices.Equal(numbers, want) || open.Refinement != (repo == demo.Shop) {
			t.Errorf("open issues of %s: %v, refinement %t", repo, numbers, open.Refinement)
		}
	}
	var refined protocol.ReadOpenIssue
	get(fmt.Sprintf("%s?repo=%s&number=121", protocol.PathOpenIssue, demo.Shop), &refined)
	if r := refined.Refined; r == nil || r.TitleChanges == "" || !strings.Contains(r.BodyChanges, "-Customers want a receipt.") {
		t.Errorf("#121: %+v", r)
	}
	for _, number := range []int{116, 117, 118} {
		var text protocol.ReadOpenIssue
		get(fmt.Sprintf("%s?repo=%s&number=%d", protocol.PathOpenIssue, demo.Shop, number), &text)
		if text.Title == "" || text.Body == "" {
			t.Errorf("#%d: %+v", number, text)
		}
	}

	// The dispatcher of the demo has no tracker and no code host; it finds
	// nothing to do, so it never asks for one and starts no session.
	count := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM events`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	settings, gh, err := loadSettings(config, slog.New(slog.DiscardHandler))
	if err != nil || gh != nil {
		t.Fatalf("GitHub %v, %v", gh, err)
	}
	reactor, err := dispatcher.NewReactor(dispatcher.ReactorOptions{Store: s, Route: settings.Route}, dispatcher.RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reactor.ProcessAll(ctx); err != nil {
		t.Fatal(err)
	}
	if after := count(); after != before {
		t.Errorf("the reaction loop added %d events", after-before)
	}

	// Again: refused, and with --once left as it is.
	if code, out := runDemo("load", "--config", config); code != 1 || !strings.Contains(out, "only fills an empty one") {
		t.Errorf("a second load: exit %d: %s", code, out)
	}
	if code, out := runDemo("load", "--config", config, "--once"); code != 0 || !strings.Contains(out, "already") {
		t.Errorf("a second load with --once: exit %d: %s", code, out)
	}
	if after := count(); after != before {
		t.Errorf("a refused load added %d events", after-before)
	}
}

// With a fixed clock the demo is loaded relative to it, not to the machine.
// Not parallel: it sets environment variables.
func TestDemoLoadGoesByTheFixedClock(t *testing.T) {
	config := demoConfig(t)
	pool, _ := demoStore(t)
	t.Setenv(demo.EnvClock, "yesterday")
	if code, out := runDemo("load", "--config", config); code != 1 || !strings.Contains(out, demo.EnvClock) {
		t.Errorf("no time: exit %d: %s", code, out)
	}
	t.Setenv(demo.EnvClock, "2026-01-15T14:00:00Z")
	if code, out := runDemo("load", "--config", config); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var newest time.Time
	if err := pool.QueryRow(context.Background(), `SELECT max(created_at) FROM events`).Scan(&newest); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC); !newest.Equal(want) {
		t.Errorf("the newest event is of %s, want %s", newest.UTC(), want)
	}
}

// Not parallel: it sets environment variables.
func TestDemoLoadRefusesADatabaseThatHoldsAnything(t *testing.T) {
	config := demoConfig(t)
	ref := store.ItemRef{Repo: "owner/name", Number: 1}
	for name, fill := range map[string]func(ctx context.Context, s *store.Store) error{
		"an event": func(ctx context.Context, s *store.Store) error {
			_, _, err := s.AppendEvent(ctx, store.NewEvent{Source: "github", Key: "k", Type: "item.accepted", Item: &ref})
			return err
		},
		"an item": func(ctx context.Context, s *store.Store) error {
			return s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
				return s.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: flow.StepNew})
			})
		},
		"a user": func(ctx context.Context, s *store.Store) error { return s.CreateUser(ctx, "alice") },
	} {
		t.Run(name, func(t *testing.T) {
			pool, s := demoStore(t)
			ctx := context.Background()
			if err := fill(ctx, s); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"load", "--config", config}, {"load", "--config", config, "--once"}} {
				if code, out := runDemo(args...); code != 1 || !strings.Contains(out, "only fills an empty one") {
					t.Errorf("%v: exit %d: %s", args, code, out)
				}
			}
			var workers int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM workers`).Scan(&workers); err != nil || workers != 0 {
				t.Errorf("%d workers, %v", workers, err)
			}
		})
	}
}

// Not parallel: it sets environment variables.
func TestDemoLoadNeedsItsConfiguration(t *testing.T) {
	for _, args := range [][]string{nil, {"load"}, {"drop"}} {
		if code, out := runDemo(args...); code != 2 || !strings.Contains(out, "usage") {
			t.Errorf("%v: exit %d: %s", args, code, out)
		}
	}
	// A configuration with a github section is not that of the demo.
	config := demoConfig(t)
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(data, "github: {app_id: \"1\", app_key_file: key.pem}\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envDatabaseURL, "")
	if code, _ := runDemo("load", "--config", config); code != 1 {
		t.Errorf("exit %d", code)
	}
}

func TestCertInitKeepLeavesAPairThatIsThere(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	args := []string{"cert", "init", "--keep", "--host", "localhost",
		"--cert", filepath.Join(dir, "a.crt"), "--key", filepath.Join(dir, "a.key")}
	var first, second, errOut strings.Builder
	if code := run(args, &first, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if code := run(args, &second, &errOut); code != 0 || first.String() != second.String() {
		t.Errorf("exit %d, %q then %q: %s", code, first.String(), second.String(), errOut.String())
	}
}

// The time grid of the control room has something to show in the demo.
// Not parallel: it sets environment variables.
func TestTheDemoHasTheActivityOfYesterdayAndToday(t *testing.T) {
	config := demoConfig(t)
	pool, s := demoStore(t)
	ctx := context.Background()
	settings, _, err := loadSettings(config, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	midnight := now.Truncate(24 * time.Hour)
	if err := demo.Load(ctx, pool, settings, demo.Options{Now: now, SinceMidnight: now.Sub(midnight)}); err != nil {
		t.Fatal(err)
	}
	repos, err := dispatcher.NewStoredRepositories(ctx, s, settings, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	yesterday := midnight.Add(-24 * time.Hour)
	reader := store.Reader{User: demo.User}
	users := repos.Current().Users()
	period, err := report.ReadPeriod(ctx, s, reader, users, yesterday, now, now, "")
	if err != nil {
		t.Fatal(err)
	}
	evs, err := s.ReadActivity(ctx, store.ActivityQuery{
		Reader: reader, RepoUsers: users, Since: yesterday, ReleaseWaits: flow.ReleaseWaitSteps(),
	})
	if err != nil {
		t.Fatal(err)
	}
	activity, err := period.Activity(evs)
	if err != nil {
		t.Fatal(err)
	}
	if len(activity.Merges) == 0 {
		t.Error("no merge")
	}
	kinds := map[string]bool{}
	for _, span := range activity.Spans {
		kinds[span.Kind] = true
	}
	for _, kind := range []string{protocol.SpanBaseRed, protocol.SpanHandover, protocol.SpanIdle} {
		if !kinds[kind] {
			t.Errorf("no span %s in %+v", kind, activity.Spans)
		}
	}
}
