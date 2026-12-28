package dispatcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// registerAs registers the worker of a token; version is the raw JSON of the
// field, empty for a worker that sends none.
func registerAs(e *env, token, version string) int {
	e.t.Helper()
	if version != "" {
		version = `,"version":` + version
	}
	status, _ := e.post(protocol.PathRegister, token,
		`{"protocol_version":1,"name":"w","tags":[],"harnesses":[{"harness":"claude","accounts":["personal"]}],"slots":1`+version+`}`)
	return status
}

// versionsIn lists the versions of the events of a type, oldest first.
func versionsIn(e *env, typ string) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `
		SELECT coalesce(payload->>'worker', '') || '=' || (payload->>'version')
		FROM events WHERE type = $1 AND source = $2 AND item_repo IS NULL ORDER BY position`, typ, store.SourceDispatcher)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestTheStateShowsTheVersions(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{Version: "0.3.0"})
	for name, version := range map[string]string{"new": `"0.3.0"`, "behind": `"0.2.0"`, "old": ""} {
		if status := registerAs(e, e.token("owner", name, repo), version); status != http.StatusOK {
			t.Fatalf("register %s: %d", name, status)
		}
	}
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, e.http.URL+protocol.PathState, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+read)
	res, err := e.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := protocol.ValidateReadState(body); err != nil {
		t.Fatal(err)
	}
	var state protocol.ReadState
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, w := range state.Workers {
		got = append(got, fmt.Sprintf("%s %q %v", w.Name, w.Version, w.VersionDiffers))
	}
	want := []string{`behind "0.2.0" true`, `new "0.3.0" false`, `old "" false`}
	if state.DispatcherVersion != "0.3.0" || !slices.Equal(got, want) {
		t.Errorf("dispatcher %q, workers %v, want %v", state.DispatcherVersion, got, want)
	}
}

func TestAWorkerVersionIsRecordedOncePerChange(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{Version: "0.3.0"})
	token := e.token("owner", "mac", repo)
	// An old worker first, then an update, a restart, another update, the same
	// again and a return to the old one.
	for _, version := range []string{"", `"0.2.0"`, `"0.2.0"`, `"0.3.0"`, `"0.3.0"`, "", "", `"0.3.0"`} {
		if status := registerAs(e, token, version); status != http.StatusOK {
			t.Fatalf("register %q: %d", version, status)
		}
	}
	want := []string{"mac=0.2.0", "mac=0.3.0", "mac=", "mac=0.3.0"}
	if got := versionsIn(e, store.EventWorkerVersion); !slices.Equal(got, want) {
		t.Errorf("events %v, want %v", got, want)
	}
}

func TestRegisterRefusesAVersionThatIsNoShortText(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "mac", repo)
	for name, version := range map[string]string{
		"empty": `""`, "too long": `"` + strings.Repeat("1", protocol.MaxVersionLength+1) + `"`,
		"newline": `"1\n2"`, "escape": `"\u001b[2J"`, "delete": `"1\u007f"`, "C1": `"1\u009b"`, "a number": "1", "null": "null",
	} {
		if status := registerAs(e, token, version); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if n := e.count(`SELECT count(*) FROM workers WHERE version <> '' OR last_seen IS NOT NULL`); n != 0 {
		t.Errorf("a refused registration was stored")
	}
	if status := registerAs(e, token, `"`+strings.Repeat("ü", protocol.MaxVersionLength)+`"`); status != http.StatusOK {
		t.Errorf("the longest version: %d", status)
	}
	if _, err := New(Options{Store: e.store, Version: "1\n"}); err == nil {
		t.Error("a dispatcher took a version with a control character")
	}
}

func TestEachStartRecordsTheVersionOfTheDispatcher(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{Version: "0.3.0"})
	for range 2 {
		_, _, _, stop := serve(t, e)
		stop()
	}
	want := []string{"=0.3.0", "=0.3.0"}
	if got := versionsIn(e, store.EventDispatcherStarted); !slices.Equal(got, want) {
		t.Errorf("events %v, want %v", got, want)
	}
}
