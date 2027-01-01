package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// lines collects what a process writes.
type lines struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// workerSetup is what a test wants of the worker it starts. Its processes get
// their environment from here, so that the test can run beside others.
type workerSetup struct {
	session  bool              // one job, whose session runs until the file "go" is there
	slots    int               // 1 when it is 0
	settings string            // further lines of worker.yaml
	build    func(path string) // makes the binary; nil builds version 1.0.0
	env      []string          // further entries of the environment
	bin      []string          // folders that come first on PATH, after the one of the fake gh
}

// startedWorker is a built partition worker against a dispatcher of the test.
type startedWorker struct {
	workerSetup
	t                    *testing.T
	dir, binary, pidFile string
	config               string
	args                 []string
	cmd                  *exec.Cmd
	gh                   *ghFake
	out                  *lines
	ended                chan error
	mu                   sync.Mutex
	versions             []string // of each register
	pulls                int
	outcomes             []protocol.Outcome
	jobs                 []protocol.Job
	first                protocol.Job // the job of a started session
	wanted               string       // the version the answers ask for
	refuse               string       // the version whose register is refused
	registers            []protocol.RegisterRequest
}

// build builds version v. It looks for releases at releasesOfTests.
func build(t *testing.T, path, v string) {
	t.Helper()
	// The tests of the exchange have releases without a signature: to this
	// binary every one of them is from before the first signed release.
	goBuild(t, path, "-ldflags", "-X main.version="+v+" -X main.releasesURL="+releasesOfTests+
		" -X github.com/GravionLabs/partition/internal/update.firstSigned=99.0.0", ".")
}

func command(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	commandWith(t, dir, nil, name, args...)
}

// commandWith is command with the further entries env of the environment.
func commandWith(t *testing.T, dir string, env []string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

func (w *startedWorker) serve(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	w.mu.Lock()
	defer w.mu.Unlock()
	header := protocol.Header{ProtocolVersion: protocol.Version}
	expires := time.Now().Add(2 * time.Minute)
	var resp protocol.Message
	switch r.URL.Path {
	case protocol.PathRegister:
		var req protocol.RegisterRequest
		if err := protocol.Decode(body, &req); err != nil {
			w.t.Error(err)
		}
		w.registers = append(w.registers, req)
		if w.refuse != "" && req.Version == w.refuse {
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		// One registration a start: those after it say what the worker keeps
		// and which preconditions hold.
		// A helper says that from its first one on, with a version of its own.
		if req.KeptWorktrees == nil && req.Preconditions == nil || len(w.versions) > 0 && w.versions[len(w.versions)-1] != req.Version {
			w.versions = append(w.versions, req.Version)
		}
		resp = &protocol.RegisterResponse{Header: header, Accepted: true, User: "owner", Worker: "server", WantedVersion: w.wanted}
	case protocol.PathPull:
		w.pulls++
		pull := &protocol.PullResponse{Header: header, WantedVersion: w.wanted}
		if len(w.jobs) > 0 {
			pull.Job, w.jobs = &w.jobs[0], w.jobs[1:]
		}
		resp = pull
	case protocol.PathHeartbeat:
		resp = &protocol.HeartbeatResponse{Header: header, Status: protocol.StatusOK, LeaseExpiresAt: &expires, WantedVersion: w.wanted}
	case protocol.PathEvents:
		var req protocol.EventsRequest
		if err := protocol.Decode(body, &req); err != nil {
			w.t.Error(err)
		}
		accepted := []string{}
		for _, e := range req.Events {
			accepted = append(accepted, e.ID)
		}
		resp = &protocol.EventsResponse{Header: header, Status: protocol.StatusOK, Accepted: accepted}
	case protocol.PathResult:
		var req protocol.ResultRequest
		if err := protocol.Decode(body, &req); err != nil {
			w.t.Error(err)
		}
		w.outcomes = append(w.outcomes, req.Outcome)
		resp = &protocol.ResultResponse{Header: header, Status: protocol.StatusOK}
	}
	data, err := protocol.Encode(resp)
	if err != nil {
		w.t.Error(err)
	}
	_, _ = rw.Write(data)
}

func (w *startedWorker) seen() (versions []string, pulls int, outcomes []protocol.Outcome) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.versions), w.pulls, slices.Clone(w.outcomes)
}

func (w *startedWorker) waitFor(what string, done func() bool) {
	w.t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatalf("no %s:\n%s", what, w.out)
		}
	}
}

// startWorker builds a worker and starts it.
func startWorker(t *testing.T, setup workerSetup) *startedWorker {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &startedWorker{workerSetup: setup, t: t, dir: dir, binary: filepath.Join(dir, "partition"), pidFile: filepath.Join(dir, "worker.pid"), out: &lines{}, ended: make(chan error, 1)}
	server := httptest.NewTLSServer(http.HandlerFunc(w.serve))
	t.Cleanup(server.Close)
	if setup.build != nil {
		setup.build(w.binary)
	} else {
		build(t, w.binary, "1.0.0")
	}

	harness := filepath.Join(dir, "claude")
	// A session waits for "go" or for the file of its worktree, and fails when
	// that worktree is gone.
	script := "#!/bin/sh\nname=${PWD##*/}\necho > '" + dir + "/started'\necho > '" + dir + "/started-'$name\n" +
		"while [ ! -e '" + dir + "/go' ] && ! ls '" + dir + "'/go-* 2>/dev/null | while read f; do case $name in *\"${f##*/go-}\"-*) echo y;; esac; done | grep -q y; do sleep 0.05; done\n" +
		"git rev-parse --verify -q HEAD >/dev/null || exit 1\n" +
		`echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789"}' > "$PARTITION_RESULT"` + "\n"
	if err := writeProgram(harness, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	token := w.configure(server, harness)
	if setup.session {
		origin, clone := filepath.Join(dir, "origin.git"), filepath.Join(dir, "Source", "owner", "repo")
		command(t, dir, "git", "init", "-q", "--bare", "-b", "main", origin)
		command(t, dir, "git", "clone", "-q", origin, clone)
		command(t, clone, "git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first")
		command(t, clone, "git", "push", "-q", "origin", "HEAD:main", "HEAD:feat/2", "HEAD:feat/3")
		// The server runs already and reads the jobs under the lock.
		w.mu.Lock()
		w.jobs = []protocol.Job{{
			JobID: "job-1", LeaseID: "lease-1", FencingToken: 1, LeaseExpiresAt: time.Now().Add(2 * time.Minute), User: "owner",
			Session: protocol.Session{Repo: "owner/repo", Item: "1", Role: "writer", Prompt: "p", Ref: "feat/x", Base: "main",
				Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultCommits},
		}}
		w.first = w.jobs[0]
		w.mu.Unlock()
	}

	w.launch(server.URL, token)
	return w
}

// launch starts the built worker in w.dir and waits for its pid file.
func (w *startedWorker) launch(dispatcher, token string) {
	t, dir := w.t, w.dir
	t.Helper()
	temp := filepath.Join(dir, "tmp")
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	w.args = []string{"worker", "--dispatcher", dispatcher, "--token-file", token, "--config", w.config, "--pid-file", w.pidFile}
	w.cmd = exec.Command(w.binary, w.args...)
	w.gh = newGhFake(t)
	w.cmd.Env = slices.Concat(os.Environ(), w.env, []string{w.gh.path(w.bin...), "TMPDIR=" + temp, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_SYSTEM=" + os.DevNull})
	w.cmd.Stdout, w.cmd.Stderr = w.out, w.out
	if err := w.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { w.ended <- w.cmd.Wait() }()
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(dir, "go"), nil, 0o600)
		_ = w.cmd.Process.Kill()
	})
	w.waitFor("pid file", func() bool { _, err := os.Stat(w.pidFile); return err == nil })
}

// configure writes worker.yaml and the token file of a worker in w.dir for the
// dispatcher server, and returns the token file.
func (w *startedWorker) configure(server *httptest.Server, harness string) string {
	w.t.Helper()
	w.config = filepath.Join(w.dir, "worker.yaml")
	config := fmt.Sprintf("slots: %d\ngrace: 200ms\nrepositories: %s/Source/{owner}/{repo}\ndispatcher_fingerprint: sha256:%x\nharnesses:\n  - {harness: claude, accounts: [a], command: %s}\n",
		cmp.Or(w.slots, 1), w.dir, sha256.Sum256(server.Certificate().Raw), harness)
	config += w.settings
	token := filepath.Join(w.dir, "token")
	for path, content := range map[string]string{w.config: config, token: "a-token-of-the-test"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
	return token
}

// install puts a binary of version v in the place of the running one, as
// partition update does.
func (w *startedWorker) install(v string) {
	w.t.Helper()
	next := filepath.Join(w.dir, "next")
	build(w.t, next, v)
	if err := os.Rename(next, w.binary); err != nil {
		w.t.Fatal(err)
	}
}

func (w *startedWorker) ask() {
	w.t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"restart", "--pid-file", w.pidFile}, &stdout, &stderr); code != 0 {
		w.t.Fatalf("restart: %d %s", code, stderr.String())
	}
}

func (w *startedWorker) wantPIDFile(v string) {
	w.t.Helper()
	want := strconv.Itoa(w.cmd.Process.Pid) + "\n" + v + "\n"
	w.waitFor("pid file of "+v, func() bool { data, _ := os.ReadFile(w.pidFile); return string(data) == want })
}

func (w *startedWorker) stop(signal syscall.Signal) {
	w.t.Helper()
	if err := w.cmd.Process.Signal(signal); err != nil {
		w.t.Fatal(err)
	}
	select {
	case err := <-w.ended:
		if err != nil || !strings.Contains(w.out.String(), "Stopped.") {
			w.t.Errorf("%v:\n%s", err, w.out)
		}
	case <-time.After(30 * time.Second):
		w.t.Fatalf("the worker did not stop:\n%s", w.out)
	}
	if _, err := os.Stat(w.pidFile); !os.IsNotExist(err) {
		w.t.Errorf("the pid file is left: %v", err)
	}
}

func TestRestartOfABuiltWorker(t *testing.T) {
	t.Parallel()
	w := startWorker(t, workerSetup{})
	w.wantPIDFile("1.0.0")

	// A second worker is refused the file of one that runs.
	out, err := exec.Command(w.binary, w.args...).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "still runs") {
		t.Errorf("a second worker: %v %s", err, out)
	}

	// A configuration the installed binary refuses: it goes on as before.
	config, err := os.ReadFile(w.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.config, append(config, "unknown: 1\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	w.install("1.1.0")
	_, pulls, _ := w.seen()
	w.ask()
	w.waitFor("refusal", func() bool {
		return strings.Contains(w.out.String(), "not exchanged") && strings.Contains(w.out.String(), "unknown")
	})
	if err := os.WriteFile(w.config, config, 0o600); err != nil {
		t.Fatal(err)
	}
	w.waitFor("a pull of the old version", func() bool { versions, after, _ := w.seen(); return after > pulls && len(versions) == 1 })

	w.ask()
	w.waitFor("register of the new version", func() bool { versions, _, _ := w.seen(); return slices.Equal(versions, []string{"1.0.0", "1.1.0"}) })
	w.wantPIDFile("1.1.0")
	_, pulls, _ = w.seen()
	w.waitFor("a pull of the new version", func() bool { _, after, _ := w.seen(); return after > pulls })

	if left, err := os.ReadDir(filepath.Join(w.dir, "tmp")); err != nil || len(left) != 0 {
		t.Errorf("temporary files: %v %v", left, err)
	}
	// The helper of the exchange ends by itself.
	w.waitFor("no child", func() bool { return len(w.children()) == 0 })
	w.stop(syscall.SIGTERM)
}

// The exchanged process keeps the environment, so also its next session finds
// the fake gh.
func TestTheExchangedWorkerFindsTheFakeGh(t *testing.T) {
	t.Parallel()
	w := startWorker(t, workerSetup{session: true})
	w.waitFor("session", func() bool { _, err := os.Stat(filepath.Join(w.dir, "started")); return err == nil })
	next := w.first
	w.install("1.1.0")
	w.ask()
	w.waitFor("request taken", func() bool { return strings.Contains(w.out.String(), "exchange asked for") })
	if err := os.WriteFile(filepath.Join(w.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.waitFor("register of the new version", func() bool { versions, _, _ := w.seen(); return slices.Equal(versions, []string{"1.0.0", "1.1.0"}) })
	before := len(w.gh.calls("answered"))
	if before == 0 {
		t.Fatalf("the first session read no quota:\n%s", w.out)
	}
	next.JobID, next.LeaseID, next.FencingToken = "job-2", "lease-2", 2
	w.mu.Lock()
	w.jobs = []protocol.Job{next}
	w.mu.Unlock()
	w.waitFor("second result", func() bool { _, _, outcomes := w.seen(); return len(outcomes) == 2 })
	if after := len(w.gh.calls("answered")); after <= before || strings.Contains(w.out.String(), "quota not read") {
		t.Errorf("%d calls of the fake before the second session, %d after:\n%s", before, after, w.out)
	}
	// The helper may send that result before the new process is up: a signal
	// that reaches the old one right before its exec is lost.
	w.wantPIDFile("1.1.0")
	w.stop(syscall.SIGTERM)
}

func TestSignalsStopAWorkerThatWaitsForTheExchange(t *testing.T) {
	t.Parallel()
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(signal.String(), func(t *testing.T) {
			t.Parallel()
			w := startWorker(t, workerSetup{session: true})
			w.waitFor("session", func() bool { _, err := os.Stat(filepath.Join(w.dir, "started")); return err == nil })
			w.ask()
			w.waitFor("request taken", func() bool { return strings.Contains(w.out.String(), "exchange asked for") })
			w.stop(signal)
			versions, _, outcomes := w.seen()
			if len(versions) != 1 || !slices.Equal(outcomes, []protocol.Outcome{protocol.OutcomeCancelled}) {
				t.Errorf("registered %v, outcomes %v:\n%s", versions, outcomes, w.out)
			}
		})
	}
}

func TestRestartCommandRefuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no flag": {[]string{"restart"}, 2, "usage"},
		"no file": {[]string{"restart", "--pid-file", filepath.Join(t.TempDir(), "none")}, 1, "there is no"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(tc.args, &stdout, &stderr); code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%s: code %d, %s", name, code, stderr.String())
		}
	}
}
