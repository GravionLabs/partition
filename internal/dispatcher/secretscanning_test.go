package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// lateSecrets hands the reads to the tracker of the environment.
type lateSecrets struct{ SecretScanningTracker }

func secretsEnv(t *testing.T, opts ReactorOptions) (*reactEnv, *fakeSender, func()) {
	t.Helper()
	tracker := &lateSecrets{}
	opts.SecretScanning = tracker
	if opts.SecretScanningRepos == nil && opts.Repositories == nil {
		opts.SecretScanningRepos = []string{repo}
	}
	e := newReactEnv(t, opts)
	tracker.SecretScanningTracker = e.tracker
	sender := &fakeSender{}
	n, err := NewNotifier(NotifierOptions{Store: e.store, Sender: sender, Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	once := func() {
		t.Helper()
		if err := n.Once(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	once()
	return e, sender, once
}

func (e *reactEnv) secretsAre(numbers ...int) {
	e.tracker.SetSecretScanningAlerts(repo, events.SecretScanningAlerts{Open: numbers})
}

func TestASecretScanningAlertIsNotifiedOnceAndWritesNoIssue(t *testing.T) {
	e, sender, once := secretsEnv(t, ReactorOptions{})
	expect := func(messages int) {
		t.Helper()
		once()
		if len(sender.sent) != messages {
			t.Fatalf("%d messages, want %d: %+v", len(sender.sent), messages, sender.sent)
		}
		for _, m := range sender.sent {
			link := "https://github.com/" + repo + "/security/secret-scanning"
			want := notify.Message{Text: "partition: secret_scanning " + repo + " " + link,
				Reason: notify.ReasonSecretScanning, Repo: repo, URL: link}
			if m != want {
				t.Errorf("sent %+v", m)
			}
		}
		sender.sent = nil
	}
	e.secretsAre()
	e.react()
	expect(0)
	e.secretsAre(41, 42)
	e.hour()
	// One message for the alerts of one read.
	expect(1)
	// The same alerts, in any order, are not told again.
	e.secretsAre(42, 41)
	e.hour()
	expect(0)
	// A resolved one is not news, a new one is.
	e.secretsAre(42)
	e.hour()
	expect(0)
	e.secretsAre(42, 43)
	e.hour()
	expect(1)
	if writes := e.tracker.Writes(); len(writes) != 0 {
		t.Errorf("writes %+v", writes)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.SecretScanningOpen); n != 3 {
		t.Errorf("%d records", n)
	}
}

func TestSecretScanningAlertsAreReadOnceAnHourAndAFailureChangesNothing(t *testing.T) {
	e, sender, once := secretsEnv(t, ReactorOptions{})
	e.secretsAre(1)
	e.react()
	once()
	e.react()
	if n := e.tracker.SecretScanningReads(repo); n != 1 {
		t.Errorf("%d reads", n)
	}
	e.tracker.Fail(errors.New("down"))
	e.hour()
	once()
	e.tracker.Fail(nil)
	e.hour()
	once()
	if len(sender.sent) != 1 {
		t.Errorf("sent %+v", sender.sent)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.SecretScanningOpen); n != 1 {
		t.Errorf("%d records", n)
	}
}

func TestASwitchedOffRepositoryHasItsSecretScanningAlertsNotRead(t *testing.T) {
	file := &config.File{Repos: []config.Repo{{Repo: repo, Base: "main", User: "owner", SecretScanning: true, Off: true}}}
	e, _, _ := secretsEnv(t, ReactorOptions{Repositories: func() ReactorRepositories { return file }})
	e.react()
	if n := e.tracker.SecretScanningReads(repo); n != 0 {
		t.Errorf("%d reads", n)
	}
}

func TestWhatIsMissingForSecretScanningIsLoggedOnce(t *testing.T) {
	logs := &bytes.Buffer{}
	e, _, _ := secretsEnv(t, ReactorOptions{Logger: slog.New(slog.NewTextHandler(logs, nil))})
	e.tracker.SetSecretScanningAlerts(repo, events.SecretScanningAlerts{Missing: "add the permission"})
	e.react()
	e.hour()
	if n := strings.Count(logs.String(), "add the permission"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, logs)
	}
}

func TestSecretScanningNeedsItsPermission(t *testing.T) {
	ctx := context.Background()
	for _, level := range []string{"read", "write"} {
		if err := SecretScanningRefusal(ctx, repo, installationWith(map[string]string{"secret_scanning_alerts": level}, nil)); err != nil {
			t.Error(err)
		}
	}
	for name, installation := range map[string]func(context.Context, string) (github.Installation, error){
		"no app":        nil,
		"not granted":   installationWith(map[string]string{"security_events": "read"}, nil),
		"not installed": installationWith(nil, github.ErrNotFound),
		"not read":      installationWith(nil, errors.New("down")),
	} {
		err := SecretScanningRefusal(ctx, repo, installation)
		if err == nil || !strings.Contains(err.Error(), "permission Secret scanning alerts: read") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheWebRefusesSecretScanningWithoutThePermissionAndTheStateCountsTheAlerts(t *testing.T) {
	permissions := map[string]string{}
	live := &config.File{Repos: []config.Repo{{Repo: repo, User: "owner", SecretScanning: true}}}
	e := newPeopleEnv(t, Options{Repositories: func() ReadRepositories { return live }, Installation: func(context.Context, string) (github.Installation, error) {
		return github.Installation{Permissions: permissions}, nil
	}})
	admin := e.access("guest", "boss")
	set := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))
	with := repoValue(t, "owner", map[string]any{"secret_scanning": true})
	out := e.refused(admin, repoChange(repo, set.Revision, with), http.StatusBadRequest, "invalid_value")
	if !strings.Contains(out, "permission Secret scanning alerts: read") {
		t.Error(out)
	}
	permissions["secret_scanning_alerts"] = "read"
	set = e.changed(admin, repoChange(repo, set.Revision, with))
	if r, _ := e.stored(repo); !r.SecretScanning {
		t.Errorf("%+v", r)
	}
	// What is on stays changeable without the permission.
	delete(permissions, "secret_scanning_alerts")
	e.changed(admin, repoChange(repo, set.Revision, with))

	if err := (&Reactor{store: e.store}).recordAlerts(e.ctx, events.SecretScanningOpen, repo+"#0/open/x",
		secretScanningRecord{Repo: repo, Alerts: []int{5, 9}, New: 2}); err != nil {
		t.Fatal(err)
	}
	// A new repository starts switched off; its alerts are not read, and no
	// count of it is shown.
	reader := store.Reader{All: true}
	users := map[string]string{repo: "owner"}
	for off, want := range map[bool]int{true: 0, false: 2} {
		file := &config.File{Repos: []config.Repo{{Repo: repo, User: "owner", SecretScanning: true, Off: off}}}
		got, err := secretAlerts(context.Background(), e.store, reader, file, users)
		if err != nil || (want == 0) != (len(got) == 0) || (want > 0 && (got[0].Open != want || got[0].Repo != repo)) {
			t.Errorf("off %v: %+v %v", off, got, err)
		}
		// Another user sees nothing.
		if got, err := secretAlerts(context.Background(), e.store, store.Reader{User: "guest"}, file, users); err != nil || len(got) != 0 {
			t.Errorf("guest: %+v %v", got, err)
		}
	}
	// The state of the server says it.
	resp, body := e.request(http.MethodGet, protocol.PathState, "Bearer "+admin)
	var state protocol.ReadState
	if err := json.Unmarshal([]byte(body), &state); resp.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("state: %d %s %v", resp.StatusCode, body, err)
	}
	got := state.SecretAlerts
	if len(got) != 1 || got[0].Open != 2 || got[0].Repo != repo {
		t.Errorf("%+v", got)
	}
}

func TestTheViewerSeesNoNumberOfASecretScanningAlert(t *testing.T) {
	for _, typ := range []string{events.SecretScanningRead, events.SecretScanningOpen} {
		got := viewerData(store.StreamEvent{Event: store.Event{
			Source: store.SourceDispatcher, Type: typ,
			Payload: []byte(`{"repo":"o/r","alerts":[7]}`),
		}})
		if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, []string{"repo"}) {
			t.Errorf("%s: %v", typ, got)
		}
	}
}
