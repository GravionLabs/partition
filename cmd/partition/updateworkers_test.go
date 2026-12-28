package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
	"github.com/GravionLabs/partition/internal/update"
)

// One command updates the dispatcher and then the worker, which has a binary
// of its own and a session that goes on. The dispatcher is killed in between.
func TestOneCommandUpdatesTheDispatcherAndTheWorker(t *testing.T) {
	t.Parallel()
	site := signedRelease(t, "1.1.0")
	d := startDispatcher(t, "")
	d.env = append(d.env, site)
	d.serves(1)
	buildFollowing(t, d.binary+".updating", "1.0.0", followLimitOfTests)
	if err := os.Rename(d.binary+".updating", d.binary); err != nil {
		t.Fatal(err)
	}
	workerBinary, workerPID := filepath.Join(d.dir, "partition-worker"), filepath.Join(d.dir, "worker.pid")
	buildFollowing(t, workerBinary, "1.0.0", "60s")
	started, workerOut := d.startSessionOf(workerBinary, "follow_version: true\n", "--pid-file", workerPID)
	t.Cleanup(func() {
		// One that went back runs in another process, which nobody else ends.
		if o, err := restart.Read(workerPID); err == nil && o.PID != started.Process.Pid {
			_ = syscall.Kill(o.PID, syscall.SIGKILL)
		}
	})

	u := startUpdate(t, d.binary, d.env, "--version", "1.1.0", "--workers", "--restart", d.pidFile)
	u.end(0)
	u.says("has partition 1.1.0", "asks the workers that allow it for partition 1.1.0")
	if v := pidFileVersion(t, d.pidFile); v != "1.1.0" {
		t.Fatalf("the dispatcher has %s", v)
	}

	// It is started again by hand, on the installed binary.
	args := d.cmd.Args[1:]
	if err := d.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := <-d.ended; err == nil {
		t.Error("the dispatcher ended by itself")
	}
	d.cmd = exec.Command(d.binary, args...)
	d.cmd.Env = append(os.Environ(), d.env...)
	d.cmd.Stdout, d.cmd.Stderr = d.out, d.out
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { d.ended <- d.cmd.Wait() }()
	t.Cleanup(func() { _ = d.cmd.Process.Kill() })

	workerHas := func(v string) func() bool {
		return func() bool { return d.count(`SELECT count(*) FROM workers WHERE version = '`+v+`'`) == 1 }
	}
	soon := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(90 * time.Second); !done(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s:\n%s\n%s", what, d.out, workerOut)
			}
		}
	}
	soon("report of the new version beside the session", workerHas("1.1.0"))
	if v := pidFileVersion(t, workerPID); v != "1.0.0" {
		t.Errorf("the worker did not wait for its session: %s\n%s", v, workerOut)
	}
	if err := os.WriteFile(filepath.Join(d.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	soon("exchange of the worker", func() bool { return pidFileVersion(t, workerPID) == "1.1.0" })
	soon("result", func() bool { return d.count(`SELECT count(*) FROM leases WHERE release = 'completed'`) == 1 })
	if n := d.count(`SELECT count(*) FROM leases`); n != 1 {
		t.Errorf("%d leases, want the one of the session:\n%s", n, workerOut)
	}
	d.stop()
}

// What is refused is refused before the database and the binary are changed.
// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestAnUpdateOfTheWorkersIsRefusedBeforeAnythingChanges(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	withdrawn := good(t, "1.1.0")
	withdrawn.body = update.WithdrawnMark + "\n"
	for name, tc := range map[string]struct {
		installed, url, want string
		release              fakeRelease
	}{
		"withdrawn":       {installed: "1.0.0", url: database, release: withdrawn, want: "release v1.1.0 is withdrawn"},
		"older":           {installed: "1.2.0", url: database, release: good(t, "1.1.0"), want: "older than the installed 1.2.0"},
		"no database":     {installed: "1.0.0", release: good(t, "1.1.0"), want: envDatabaseURL},
		"does not run":    {installed: "1.0.0", url: database, release: good(t, "1.1.0"), want: "there is no"},
		"database is off": {installed: "1.0.0", url: "postgres://partition@127.0.0.1:1/none?connect_timeout=1", release: good(t, "1.1.0"), want: "nothing is changed"},
	} {
		t.Run(name, func(t *testing.T) {
			path := releaseServer(t, tc.installed, "1.1.0", map[string]fakeRelease{"1.1.0": tc.release})
			t.Setenv(envDatabaseURL, tc.url)
			code, _, errOut := updateRun("--version", "1.1.0", "--workers", "--restart", filepath.Join(t.TempDir(), "none.pid"))
			if code != 1 || !strings.Contains(errOut, tc.want) {
				t.Errorf("exit %d, stderr %q, want %q", code, errOut, tc.want)
			}
			wantFiles(t, path, map[string]string{"partition": tc.installed})
		})
	}
	pool, err := store.Connect(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM instance_updates`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d updates stored, %v", n, err)
	}
}

func TestStatusShowsTheWantedVersionAndWhoLacksIt(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	state := protocol.ReadState{ReadAt: now, ReadVersions: protocol.ReadVersions{DispatcherVersion: "1.1.0"}}
	print := func() string {
		var out bytes.Buffer
		if err := printStatus(&out, state); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if out := print(); strings.Contains(out, "Wanted version") {
		t.Errorf("a version nobody asked for:\n%s", out)
	}
	state.Update = &protocol.ReadUpdate{Version: "1.1.0", By: "alice", Since: now.Add(-time.Minute), Stopped: true,
		Lacking: []protocol.ReadLacking{{User: "alice", Name: "laptop", Reason: "the update stopped here: no\x1b network"}}}
	inOrder(t, print(), "Wanted version: 1.1.0, asked for by alice 2030-01-02 09:59Z (1m0s ago)", "STOPPED",
		"alice/laptop", "lacks it: the update stopped here: no network")
	state.Update.Stopped, state.Update.Lacking = false, nil
	inOrder(t, print(), "Wanted version: 1.1.0", "every worker has it")
}
