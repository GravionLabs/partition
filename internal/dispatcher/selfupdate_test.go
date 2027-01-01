package dispatcher

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
	"github.com/GravionLabs/partition/internal/webauth"
)

// fakeInstallation stands in for the binary and its processes.
type fakeInstallation struct {
	mu                  sync.Mutex
	running, exchanging bool
	fails               error
	started             []string
	// installed and before are the versions of the binary and of the kept one.
	installed, before string
}

func (f *fakeInstallation) selfUpdate() *SelfUpdate {
	return &SelfUpdate{
		Allowed: true, Command: func(v string) string { return "update to " + v },
		Versions: func(context.Context) (string, string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return cmp.Or(f.installed, "1.0.0"), f.before, nil
		},
		Running:    func() (bool, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.running, nil },
		Exchanging: func() bool { return f.exchanging },
		Start: func(_ context.Context, version string, _ int64) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.fails != nil {
				return f.fails
			}
			f.running, f.started = true, append(f.started, version)
			return nil
		},
	}
}

func (f *fakeInstallation) ends() { f.mu.Lock(); defer f.mu.Unlock(); f.running = false }

// fakeUpdates holds one update and a backup that may run.
type fakeUpdates struct {
	last   store.PartitionUpdate
	backup error
	// started are the versions of every start.
	started []string
}

func (f *fakeUpdates) PartitionUpdateStarted(_ context.Context, version string) (bool, error) {
	return slices.Contains(f.started, version), nil
}

func (f *fakeUpdates) StartPartitionUpdate(_ context.Context, version, from, by string, via store.Via) (store.PartitionUpdate, bool, error) {
	if f.last.Open() {
		return f.last, false, nil
	}
	f.last = store.PartitionUpdate{ID: f.last.ID + 1, Version: version, From: from, By: by, Via: via}
	f.started = append(f.started, version)
	return f.last, true, nil
}

func (f *fakeUpdates) EndPartitionUpdate(_ context.Context, id int64, failure string) (bool, error) {
	if f.last.ID != id || !f.last.Open() {
		return false, nil
	}
	f.last.Result, f.last.Reason = protocol.UpdateDone, failure
	if failure != "" {
		f.last.Result = protocol.UpdateFailed
	}
	return true, nil
}

func (f *fakeUpdates) PartitionUpdate(context.Context) (store.PartitionUpdate, error) {
	return f.last, nil
}

func (f *fakeUpdates) HoldBackup(context.Context, bool) (func(), error) { return func() {}, f.backup }

// foundRelease is a release as GitHub lists it, with the file of signatures.
func foundRelease(t *testing.T, version string) update.Release {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v%[1]s","assets":[{"name":"partition-%[1]s.sigstore.jsonl","browser_download_url":"https://example.com/x"}]}`, version)
	}))
	defer server.Close()
	release, err := (&update.Updater{Releases: server.URL}).Find(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	return release
}

func wantRefusal(t *testing.T, err error, code, says string) {
	t.Helper()
	var refusal *takeRefusal
	switch {
	case code == "" && err == nil:
	case !errors.As(err, &refusal):
		t.Errorf("error %v, want the refusal %q", err, code)
	case refusal.code != code || !strings.Contains(refusal.message, says):
		t.Errorf("refused with %+v, want %q and %q", refusal, code, says)
	}
}

func TestWhoMayUpdatePartitionAndWhere(t *testing.T) {
	t.Parallel()
	admin := webauth.Account{Roles: []string{webauth.RoleAdmin}}
	able := (&fakeInstallation{}).selfUpdate()
	off, unsafe := *able, *able
	off.Allowed, off.Unsafe = false, "no pid file"
	unsafe.Unsafe = "no pid file"
	for name, tc := range map[string]struct {
		u          *SelfUpdate
		own        string
		account    webauth.Account
		code, says string
	}{
		"an admin":                    {u: able, own: "1.0.0", account: admin},
		"an operator":                 {u: able, own: "1.0.0", account: webauth.Account{Roles: []string{webauth.RoleOperator}}, code: protocol.RefusedNoRight},
		"nobody, where it is off":     {u: &off, own: "1.0.0", code: protocol.RefusedNoRight},
		"without update.web":          {u: &off, own: "1.0.0", account: admin, code: protocol.RefusedUpdateOff, says: "update.web"},
		"a dispatcher without a way":  {own: "1.0.0", account: admin, code: protocol.RefusedUpdateOff},
		"a build of its own":          {u: able, own: "dev", account: admin, code: protocol.RefusedNoRelease},
		"one that cannot be put back": {u: &unsafe, own: "1.0.0", account: admin, code: protocol.RefusedUpdateUnsafe, says: "no pid file"},
	} {
		t.Run(name, func(t *testing.T) { wantRefusal(t, mayUpdate(tc.u, tc.own, tc.account), tc.code, tc.says) })
	}
}

func TestWhichReleaseIsTaken(t *testing.T) {
	t.Parallel()
	signed := foundRelease(t, "1.1.0")
	withdrawn := signed
	withdrawn.Withdrawn, withdrawn.Reason = true, "it loses leases"
	for name, tc := range map[string]struct {
		newest      update.Release
		wanted, own string
		code, says  string
	}{
		"the newest":                  {newest: signed, wanted: "1.1.0", own: "1.0.0"},
		"one that is no longer":       {newest: signed, wanted: "1.0.5", own: "1.0.0", code: protocol.RefusedNotNewest, says: "1.1.0"},
		"a newer one that is not out": {newest: signed, wanted: "9.9.9", own: "1.0.0", code: protocol.RefusedNotNewest},
		"the one it has":              {newest: signed, wanted: "1.1.0", own: "1.1.0", code: protocol.RefusedNotNewest, says: "not newer"},
		"an older one":                {newest: signed, wanted: "1.1.0", own: "1.2.0", code: protocol.RefusedNotNewest, says: "not newer"},
		"a withdrawn one":             {newest: withdrawn, wanted: "1.1.0", own: "1.0.0", code: protocol.RefusedReleaseWithdrawn, says: "it loses leases"},
		"one without a signature":     {newest: update.Release{Version: "1.1.0"}, wanted: "1.1.0", own: "1.0.0", code: protocol.RefusedNotSigned},
	} {
		t.Run(name, func(t *testing.T) { wantRefusal(t, takeRelease(tc.newest, tc.wanted, tc.own), tc.code, tc.says) })
	}
}

func TestWhatIsInTheWayOfAnUpdate(t *testing.T) {
	t.Parallel()
	open := store.PartitionUpdate{ID: 1, Version: "1.1.0", By: "bob"}
	for name, tc := range map[string]struct {
		running, exchanging bool
		fails               error
		updates             fakeUpdates
		code, says          string
		// state is that of the last update afterwards, empty without one.
		state string
	}{
		"nothing":                   {state: protocol.UpdateGoesOn},
		"an update by hand":         {running: true, code: protocol.RefusedUpdateRuns},
		"a restart":                 {exchanging: true, code: protocol.RefusedRestartRuns},
		"a backup":                  {updates: fakeUpdates{backup: store.ErrBackupRunning}, code: protocol.RefusedBackupRuns},
		"one that is not settled":   {updates: fakeUpdates{last: open}, code: protocol.RefusedUpdateRuns, says: "bob", state: protocol.UpdateGoesOn},
		"a process that ends early": {fails: errors.New("no systemd"), code: protocol.RefusedNotStarted, says: "no systemd", state: protocol.UpdateFailed},
	} {
		t.Run(name, func(t *testing.T) {
			in := &fakeInstallation{running: tc.running, exchanging: tc.exchanging, fails: tc.fails}
			err := beginUpdate(t.Context(), &tc.updates, in.selfUpdate(), "1.1.0", "1.0.0", "alice", store.ViaWeb)
			wantRefusal(t, err, tc.code, tc.says)
			if got := in.started; (len(got) == 1) != (tc.code == "") {
				t.Errorf("started %q", got)
			}
			got := ""
			if last := readPartitionUpdate(tc.updates.last, in.selfUpdate(), nil, everyone).Last; last != nil {
				got = last.State
			}
			if got != tc.state {
				t.Errorf("state %q, want %q", got, tc.state)
			}
		})
	}
}

func TestAnUpdateThatEndedWithoutAWordIsSettled(t *testing.T) {
	t.Parallel()
	in := &fakeInstallation{running: true}
	updates := &fakeUpdates{last: store.PartitionUpdate{ID: 4, Version: "1.1.0"}}
	if ended, err := settleUpdate(t.Context(), updates, in.selfUpdate(), "1.0.0"); err != nil || ended.ID != 0 || !updates.last.Open() {
		t.Fatalf("while it runs: %+v, %v", ended, err)
	}
	in.ends()
	if ended, err := settleUpdate(t.Context(), updates, in.selfUpdate(), "1.0.0"); err != nil || ended.ID != 4 || !strings.Contains(updates.last.Reason, "without a word") {
		t.Errorf("%+v, %v, reason %q", ended, err, updates.last.Reason)
	}
	if ended, err := settleUpdate(t.Context(), updates, in.selfUpdate(), "1.0.0"); err != nil || ended.ID != 0 {
		t.Errorf("a second time: %+v, %v", ended, err)
	}
	updates.last = store.PartitionUpdate{ID: 5, Version: "1.1.0"}
	if _, err := settleUpdate(t.Context(), updates, in.selfUpdate(), "1.1.0"); err != nil || !strings.Contains(updates.last.Reason, "the workers may not") {
		t.Errorf("the dispatcher has the version: %v, reason %q", err, updates.last.Reason)
	}
}

func TestWhatTheStateSaysOfAnUpdateOfPartition(t *testing.T) {
	t.Parallel()
	newer := &protocol.ReadNewestRelease{Version: "1.1.0", Newer: true}
	able := (&fakeInstallation{}).selfUpdate()
	off := *able
	off.Allowed = false
	guest := store.Reader{User: "owner"}

	if got := readPartitionUpdate(store.PartitionUpdate{}, able, newer, everyone); !got.Offered || got.Refused != "" || got.Command != "" || got.Last != nil {
		t.Errorf("a newer release: %+v", got)
	}
	if got := readPartitionUpdate(store.PartitionUpdate{}, able, &protocol.ReadNewestRelease{Version: "1.0.0"}, everyone); got.Offered {
		t.Errorf("no newer release: %+v", got)
	}
	if got := readPartitionUpdate(store.PartitionUpdate{}, &off, newer, everyone); got.Offered || got.Refused != updateOff || got.Command != "update to 1.1.0" {
		t.Errorf("without update.web: %+v", got)
	}
	if got := readPartitionUpdate(store.PartitionUpdate{}, &off, newer, guest); got.Refused != "" || got.Command != "" {
		t.Errorf("to another user: %+v", got)
	}
	last := store.PartitionUpdate{ID: 1, Version: "1.1.0", From: "1.0.0", By: "alice"}
	if got := readPartitionUpdate(last, able, newer, everyone); got.Offered || got.Last.State != protocol.UpdateGoesOn || got.Last.Ended != nil {
		t.Errorf("while one goes on: %+v", got)
	}
	last.Result, last.Reason, last.Ended = protocol.UpdateFailed, "why", time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	if got := readPartitionUpdate(last, able, newer, everyone); !got.Offered || got.Last.State != protocol.UpdateFailed || got.Last.Reason != "why" || got.Last.Ended == nil {
		t.Errorf("after one that failed: %+v", got.Last)
	}
	if got := readPartitionUpdate(last, able, newer, guest); got.Last.By != "alice" || got.Last.Reason != "" {
		t.Errorf("the failed one to another user: %+v", got.Last)
	}
}

// Two people start the update at the same moment: one process is started, for
// one of them, and while it goes on the workers are not asked by another way.
func TestTwoStartsOfAnUpdateOfPartitionGiveOne(t *testing.T) {
	t.Parallel()
	in, release := &fakeInstallation{}, foundRelease(t, "1.1.0")
	e := newPeopleEnv(t, Options{Version: "1.0.0", SelfUpdate: in.selfUpdate(), Releases: NewReleases(
		func(context.Context, string) (update.Release, error) { return release, nil })})
	const body = `{"version":"1.1.0"}`
	before := e.events()
	status, answer := e.write(e.access("owner", "hand"), protocol.PathUpdatePartition, body)
	e.outcome("an operator", status, answer, http.StatusForbidden, protocol.RefusedNoRight, before)
	admin := e.access("owner", "boss")
	for name, bad := range map[string]string{"no version": `{}`, "a flag": `{"version":"--back"}`, "a path": `{"version":"1.1.0","path":"/tmp/x"}`, "an address": `{"version":"https://example.com"}`} {
		status, answer := e.write(admin, protocol.PathUpdatePartition, bad)
		e.outcome(name, status, answer, http.StatusBadRequest, protocol.RefusedInvalid, before)
	}

	statuses := make([]int, 2)
	var both sync.WaitGroup
	for i := range statuses {
		both.Go(func() {
			var answer string
			statuses[i], answer = e.write(admin, protocol.PathUpdatePartition, body)
			if statuses[i] == http.StatusOK {
				if err := protocol.ValidateUpdatePartitionResponse([]byte(answer)); err != nil {
					t.Error(err)
				}
			} else if !strings.Contains(answer, `"error":"update_runs"`) {
				t.Errorf("answer %s", answer)
			}
		})
	}
	both.Wait()
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{http.StatusOK, http.StatusConflict}) || !slices.Equal(in.started, []string{"1.1.0"}) {
		t.Errorf("statuses %v, started %q", statuses, in.started)
	}
	if got := e.payloads(store.EventUpdateStarted); len(got) != 1 || got[0]["by"] != "owner" || got[0]["via"] != "web" || got[0]["from"] != "1.0.0" || got[0]["version"] != "1.1.0" {
		t.Errorf("events %v", got)
	}
	status, answer = e.write(admin, protocol.PathUpdateWorkers, `{}`)
	if status != http.StatusConflict || !strings.Contains(answer, `"error":"update_runs"`) {
		t.Errorf("the update of the workers: %d %s", status, answer)
	}
}
