package dispatcher

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/worker"
)

// running is a dispatcher that serves HTTPS and runs its expiry loop, a new
// Server on the store of the env as after a start of the process.
type running struct {
	addr string
	pin  string
	stop func()
}

// startDispatcher starts one on a free port and returns once its expiry has run. The
// calls of the env go to it.
func (e *env) startDispatcher(pair tls.Certificate) running {
	e.t.Helper()
	server, err := New(Options{Store: e.store, Now: e.clock.Now, ExpireEvery: 5 * time.Millisecond})
	if err != nil {
		e.t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		e.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	served := make(chan error, 1)
	go func() { served <- server.Serve(ctx, ln, &tls.Config{Certificates: []tls.Certificate{pair}}) }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-served; err != nil {
			e.t.Error(err)
		}
	}
	e.t.Cleanup(stop)
	ts := httptest.NewServer(server.Handler())
	e.t.Cleanup(ts.Close)
	e.http = ts
	e.await("the expiry", func() bool {
		return e.count(`SELECT count(*) FROM expiry_runs WHERE ran_at = $1`, e.clock.Now()) == 1
	})
	return running{addr: ln.Addr().String(), pin: fmt.Sprintf("sha256:%x", sha256.Sum256(pair.Certificate[0])), stop: stop}
}

// front is the one address of the dispatchers of a test. It stays bound while
// none runs, since another process may take a port that is free for a moment,
// and closes every connection then.
type front struct {
	addr   string
	target atomic.Value // string, empty while no dispatcher runs
}

func newFront(t *testing.T) *front {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f := &front{addr: ln.Addr().String()}
	f.target.Store("")
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.forward(conn)
		}
	}()
	return f
}

func (f *front) forward(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	target := f.target.Load().(string)
	if target == "" {
		return
	}
	backend, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	defer func() { _ = backend.Close() }()
	done := make(chan struct{}, 2)
	pipe := func(to, from net.Conn) {
		_, _ = io.Copy(to, from)
		done <- struct{}{}
	}
	go pipe(backend, conn)
	go pipe(conn, backend)
	<-done
}

func (e *env) await(what string, done func() bool) {
	e.t.Helper()
	for deadline := time.Now().Add(time.Minute); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatalf("waited for %s", what)
		}
	}
}

func serverPair(t *testing.T) tls.Certificate {
	t.Helper()
	certPEM, keyPEM, err := GenerateCert("127.0.0.1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func TestAJobWhoseLeaseWasSparedIsNotHandedToAnotherWorker(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	other := e.worker("owner", "server", 1, repo)
	pair := serverPair(t)
	first := e.startDispatcher(pair)
	e.enqueue(1)
	job := e.pull(mac, 1)
	first.stop()
	e.clock.Advance(10 * time.Minute)
	e.startDispatcher(pair)

	if got := e.pull(other, 1); got != nil {
		t.Errorf("the second worker got %+v", got)
	}
	var beat protocol.HeartbeatResponse
	if status := e.call(protocol.PathHeartbeat, mac, protocol.HeartbeatRequest{Header: header, Lease: leaseOf(job)}, &beat); status != http.StatusOK || beat.Status != protocol.StatusOK {
		t.Errorf("heartbeat after the start: %d %+v", status, beat)
	}
	if got := types(e.item(1)); len(got) != 1 || got[0] != store.EventJobLeased {
		t.Errorf("events = %v", got)
	}
}

func TestASparedLeaseOfAWorkerThatDoesNotReportExpires(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	other := e.worker("owner", "server", 1, repo)
	pair := serverPair(t)
	first := e.startDispatcher(pair)
	e.enqueue(1)
	job := e.pull(mac, 1)
	first.stop()
	e.clock.Advance(10 * time.Minute)
	second := e.startDispatcher(pair)

	live := func() int { return e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`) }
	ran := func() {
		e.await("the expiry", func() bool {
			return e.count(`SELECT count(*) FROM expiry_runs WHERE ran_at = $1`, e.clock.Now()) == 1
		})
	}
	e.clock.Advance(store.SparingTime - time.Second)
	ran()
	if live() != 1 {
		t.Fatal("the lease ended within the sparing time")
	}
	e.clock.Advance(time.Second)
	ran()
	e.await("the end of the lease", func() bool { return live() == 0 })
	second.stop()
	if got := types(e.item(1)); len(got) != 2 || got[1] != store.EventJobLeaseLost {
		t.Errorf("events = %v", got)
	}
	// The job goes on as today: the flow enqueues the session again.
	e.startDispatcher(pair)
	e.enqueue(1)
	if got := e.pull(other, 1); got == nil || got.JobID == job.JobID {
		t.Errorf("the second worker got %+v", got)
	}
}

// A real worker runs a session, the dispatcher stops for longer than the lease
// time and starts again, and the session ends by itself.
//
// Not parallel: it sets environment variables.
func TestASessionSurvivesAnOutageOfTheDispatcher(t *testing.T) {
	e := newEnv(t, Options{})
	token := e.token("owner", "mac", repo)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	origin, seed := filepath.Join(root, "origin.git"), filepath.Join(root, "seed")
	for _, args := range [][]string{
		{"init", "-q", "--bare", "-b", "main", origin},
		{"init", "-q", "-b", "main", seed},
		{"-C", seed, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first"},
		{"-C", seed, "push", "-q", origin, "main"},
		{"clone", "-q", origin, filepath.Join(root, filepath.FromSlash(repo))},
		// The job works on main, which the clone must not have checked out.
		{"-C", filepath.Join(root, filepath.FromSlash(repo)), "switch", "-q", "--detach"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	started, release := filepath.Join(root, "started"), filepath.Join(root, "release")
	harness := filepath.Join(root, "claude")
	script := fmt.Sprintf("#!/bin/sh\ncat >/dev/null\ntouch '%s'\nwhile [ ! -e '%s' ]; do sleep 0.02; done\necho '%s' > \"$PARTITION_RESULT\"\n", started, release, prResult)
	if err := os.WriteFile(harness, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	pair := serverPair(t)
	address := newFront(t)
	first := e.startDispatcher(pair)
	address.target.Store(first.addr)
	configPath := filepath.Join(root, "worker.yaml")
	yaml := fmt.Sprintf(`name: mac
slots: 1
repositories: %q
dispatcher_fingerprint: %q
harnesses:
  - harness: claude
    accounts: [personal]
    command: %q
    tiers:
      standard: {model: tier-model}
`, filepath.Join(root, "{owner}", "{repo}"), first.pin, harness)
	if err := os.WriteFile(configPath, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := worker.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(logs.String())
		}
	})
	w, err := worker.New(worker.Options{Dispatcher: "https://" + address.addr, Token: token, Config: config,
		Logger: slog.New(slog.NewTextHandler(logs, nil))})
	if err != nil {
		t.Fatal(err)
	}
	e.enqueue(7)
	ctx, cancel := context.WithCancel(e.ctx)
	ran := make(chan error, 1)
	now := make(chan struct{})
	go func() { ran <- w.Run(ctx, now) }()
	defer func() {
		cancel()
		close(now)
		if err := <-ran; err != nil {
			t.Error(err)
		}
	}()
	e.await("the session", func() bool { _, err := os.Stat(started); return err == nil })

	address.target.Store("")
	first.stop()
	e.clock.Advance(10 * time.Minute)
	address.target.Store(e.startDispatcher(pair).addr)
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.await("the result", func() bool {
		return e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventJobResult) == 1
	})
	for eventType, want := range map[string]int{store.EventJobLeased: 1, store.EventJobResult: 1, store.EventJobLeaseLost: 0, store.EventJobResultRefused: 0} {
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, eventType); n != want {
			t.Errorf("%s events = %d, want %d", eventType, n, want)
		}
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE state = 'completed'`); n != 1 {
		t.Errorf("completed jobs = %d", n)
	}
}
