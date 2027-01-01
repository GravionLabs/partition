package dispatcher

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
)

func TestWhichReleaseTheDispatcherStartsByItself(t *testing.T) {
	t.Parallel()
	signed := foundRelease(t, "1.1.0")
	withdrawn := signed
	withdrawn.Withdrawn = true
	failed := store.PartitionUpdate{ID: 1, Version: "1.1.0", Result: protocol.UpdateFailed}
	for name, tc := range map[string]*struct {
		newest  update.Release
		in      fakeInstallation
		updates fakeUpdates
		started bool
		code    string
	}{
		"a newer one":                  {newest: signed, started: true},
		"the one it has":               {newest: foundRelease(t, "1.0.0")},
		"an older one":                 {newest: foundRelease(t, "0.9.0")},
		"a withdrawn one":              {newest: withdrawn, code: protocol.RefusedReleaseWithdrawn},
		"one without a signature":      {newest: update.Release{Version: "1.1.0"}, code: protocol.RefusedNotSigned},
		"one that failed":              {newest: signed, updates: fakeUpdates{last: failed, started: []string{"1.1.0"}}, code: protocol.RefusedNotStarted},
		"a newer one than that":        {newest: foundRelease(t, "1.2.0"), updates: fakeUpdates{last: failed, started: []string{"1.1.0"}}, started: true},
		"one taken back at a shell":    {newest: signed, in: fakeInstallation{before: "1.1.0"}, code: protocol.RefusedNotStarted},
		"another one installed":        {newest: signed, in: fakeInstallation{installed: "1.0.5"}, code: protocol.RefusedNotStarted},
		"while an update by hand goes": {newest: signed, in: fakeInstallation{running: true}, code: protocol.RefusedUpdateRuns},
		"while one is not settled": {newest: signed, updates: fakeUpdates{last: store.PartitionUpdate{ID: 1, Version: "1.1.0"}},
			code: protocol.RefusedUpdateRuns},
		"while a backup runs": {newest: signed, updates: fakeUpdates{backup: store.ErrBackupRunning}, code: protocol.RefusedBackupRuns},
		"while it restarts":   {newest: signed, in: fakeInstallation{exchanging: true}, code: protocol.RefusedRestartRuns},
	} {
		t.Run(name, func(t *testing.T) {
			u := tc.in.selfUpdate()
			u.Auto, u.Allowed = true, false
			started, err := autoStart(t.Context(), &tc.updates, u, tc.newest, "1.0.0")
			wantRefusal(t, err, tc.code, "")
			if started != tc.started || (len(tc.in.started) == 1) != tc.started {
				t.Errorf("started %v, %q", started, tc.in.started)
			}
			if tc.started && (tc.updates.last.By != store.ByDispatcher || tc.updates.last.Via != store.ViaDispatcher) {
				t.Errorf("by %q via %q", tc.updates.last.By, tc.updates.last.Via)
			}
		})
	}
}

// countedReleases gives the newest release and counts the reads.
func countedReleases(release *atomic.Pointer[update.Release], reads *atomic.Int32) *Releases {
	return NewReleases(func(context.Context, string) (update.Release, error) {
		reads.Add(1)
		return *release.Load(), nil
	})
}

// The events name the dispatcher, and what failed is not started again, also by
// a dispatcher that is made anew on the same database; a newer release is.
func TestAFailedUpdateIsNotStartedAgainAfterARestart(t *testing.T) {
	t.Parallel()
	var release atomic.Pointer[update.Release]
	var reads atomic.Int32
	first, second := foundRelease(t, "1.1.0"), foundRelease(t, "1.2.0")
	release.Store(&first)
	options := func(in *fakeInstallation) Options {
		u := in.selfUpdate()
		u.Auto, u.Allowed = true, false
		return Options{Version: "1.0.0", SelfUpdate: u, Releases: countedReleases(&release, &reads)}
	}
	in := &fakeInstallation{}
	e := newEnv(t, options(in))
	if wait, err := e.server.autoUpdate(e.ctx); err != nil || wait != autoEvery || !slices.Equal(in.started, []string{"1.1.0"}) {
		t.Fatalf("%v, %v, started %q", wait, err, in.started)
	}
	// While it goes on GitHub is not asked, and it looks again soon.
	asked := reads.Load()
	wait, err := e.server.autoUpdate(e.ctx)
	wantRefusal(t, err, protocol.RefusedUpdateRuns, "")
	if wait != autoRetry || reads.Load() != asked || len(in.started) != 1 {
		t.Errorf("while one goes on: %v, %d reads, %q", wait, reads.Load()-asked, in.started)
	}
	last, err := e.store.PartitionUpdate(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.EndPartitionUpdate(e.ctx, last.ID, "it did not come up"); err != nil {
		t.Fatal(err)
	}
	web := &webEnv{env: e}
	for _, typ := range []string{store.EventUpdateStarted, store.EventUpdateEnded} {
		if got := web.payloads(typ); len(got) != 1 || got[0]["by"] != store.ByDispatcher || got[0]["via"] != "dispatcher" {
			t.Errorf("%s: %v", typ, got)
		}
	}

	again := &fakeInstallation{}
	restarted := envOn(t, e.url, options(again))
	_, err = restarted.server.autoUpdate(e.ctx)
	wantRefusal(t, err, protocol.RefusedNotStarted, "started before")
	if len(again.started) != 0 {
		t.Errorf("started again: %q", again.started)
	}
	release.Store(&second)
	if _, err := restarted.server.autoUpdate(e.ctx); err != nil || !slices.Equal(again.started, []string{"1.2.0"}) {
		t.Errorf("the newer one: %v, %q", err, again.started)
	}
}

// With update.auto the releases are looked at at least once an hour, and a
// reason not to start is logged once; without it nothing is looked at or
// started.
func TestTheDispatcherLooksForReleases(t *testing.T) {
	t.Parallel()
	for name, auto := range map[string]bool{"with update.auto": true, "without it": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var release atomic.Pointer[update.Release]
			var reads atomic.Int32
			withdrawn := foundRelease(t, "1.1.0")
			withdrawn.Withdrawn, withdrawn.Reason = true, "it loses leases"
			release.Store(&withdrawn)
			in := &fakeInstallation{}
			u := in.selfUpdate()
			u.Auto = auto
			e := newEnv(t, Options{Version: "1.0.0", SelfUpdate: u, ExpireEvery: time.Millisecond, Releases: countedReleases(&release, &reads)})
			ctx, cancel := context.WithCancel(e.ctx)
			done := make(chan struct{})
			go func() { defer close(done); e.server.runAutoUpdate(ctx) }()
			defer func() { cancel(); <-done }()
			if !auto {
				<-done
				if reads.Load() != 0 || len(in.started) != 0 {
					t.Errorf("%d reads, started %q", reads.Load(), in.started)
				}
				return
			}
			reaches := func(n int32) {
				t.Helper()
				for deadline := time.Now().Add(20 * time.Second); reads.Load() < n; time.Sleep(time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("%d reads, want %d", reads.Load(), n)
					}
				}
			}
			reaches(1)
			e.clock.Advance(time.Hour)
			reaches(2)
			cancel()
			<-done
			if got := e.log.lines("partition does not update itself now", "it loses leases"); len(got) != 1 {
				t.Errorf("logged %q", got)
			}
		})
	}
}

// Where it cannot be updated nothing is started, and the log and the state name
// the reason once.
func TestWhereTheDispatcherDoesNotUpdateItself(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ own, unsafe, why string }{
		"without a pid file": {own: "1.0.0", unsafe: "the dispatcher was started without --pid-file", why: "--pid-file"},
		"a build of its own": {own: "dev", why: "build of its own"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var release atomic.Pointer[update.Release]
			var reads atomic.Int32
			newer := foundRelease(t, "1.1.0")
			release.Store(&newer)
			in := &fakeInstallation{}
			u := in.selfUpdate()
			u.Auto, u.Unsafe = true, tc.unsafe
			e := newEnv(t, Options{Version: tc.own, SelfUpdate: u, Releases: countedReleases(&release, &reads)})
			e.server.runAutoUpdate(e.ctx) // It returns at once.
			if got := e.log.lines("partition does not update itself", tc.why); len(got) != 1 || len(in.started) != 0 || reads.Load() != 0 {
				t.Errorf("logged %q, started %q, %d reads", got, in.started, reads.Load())
			}
			var state protocol.ReadState
			if err := e.server.addUpdate(e.ctx, &state, everyone); err != nil {
				t.Fatal(err)
			}
			if got := state.PartitionUpdate.AutoRefused; !strings.Contains(got, tc.why) {
				t.Errorf("state says %q", got)
			}
			state = protocol.ReadState{}
			if err := e.server.addUpdate(e.ctx, &state, store.Reader{User: "guest"}); err != nil {
				t.Fatal(err)
			}
			if got := state.PartitionUpdate.AutoRefused; got != "" {
				t.Errorf("another user reads %q", got)
			}
		})
	}
}
