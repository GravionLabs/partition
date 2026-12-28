package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/update"
	"github.com/GravionLabs/partition/internal/update/testdata/updatetest"
)

// newFollower is a worker of version that is allowed to follow, with the binary
// at path, without a running process.
func newFollower(t *testing.T, path string, allowed bool) *follower {
	t.Helper()
	dir := t.TempDir()
	return &follower{
		workerExchange: &workerExchange{path: path, pidFile: filepath.Join(dir, "worker.pid"), logger: slog.New(slog.DiscardHandler)},
		allowed:        allowed, tried: update.Tried(filepath.Join(dir, "worker.yaml.tried")),
	}
}

// A release that must not be followed changes nothing, and it is said why.
// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestAWorkerDoesNotFollowEveryRelease(t *testing.T) {
	foreign := updatetest.Release()
	foreign.Repository = "https://github.com/someone/partition"
	for name, tc := range map[string]struct {
		installed, wanted string
		change            func(*fakeRelease)
		off               bool
		want              string
	}{
		"not allowed": {off: true, want: "does not allow"},
		"withdrawn":   {change: func(r *fakeRelease) { r.body = update.WithdrawnMark + "\n" }, want: "withdrawn"},
		"no signature": {change: func(r *fakeRelease) {
			r.signed = func(*updatetest.Sigstore, []byte) []byte { return nil }
		}, want: "no signature"},
		"signature of another repository": {change: func(r *fakeRelease) {
			r.signed = func(s *updatetest.Sigstore, archive []byte) []byte { return s.Attest(t, foreign, archive) }
		}, want: "signature"},
		"signature out of reach":           {change: func(r *fakeRelease) { r.lost = true }, want: "502"},
		"from before the first signed one": {installed: "0.15.0", wanted: "0.16.0", want: "first signed"},
		"older":                            {installed: "1.2.0", want: "not newer"},
		"no such release":                  {wanted: "1.3.0", want: "no release v1.3.0"},
	} {
		t.Run(name, func(t *testing.T) {
			installed, wanted := "1.0.0", "1.1.0"
			if tc.installed != "" {
				installed = tc.installed
			}
			if tc.wanted != "" {
				wanted = tc.wanted
			}
			released := wanted
			if name == "no such release" {
				released = "1.1.0"
			}
			release := good(t, released)
			if tc.change != nil {
				tc.change(&release)
			}
			path := releaseServer(t, installed, released, map[string]fakeRelease{released: release})
			f := newFollower(t, path, !tc.off)
			if err := f.try(context.Background(), wanted); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
			wantFiles(t, path, map[string]string{"partition": installed})
			if tried, err := f.tried.Read(); err != nil || len(tried) != 0 {
				t.Errorf("tried %v, %v", tried, err)
			}
		})
	}
}

// The archive is signed, the binary in it is not: the second check refuses what
// the first one let in, and the version before is put back.
// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestAWorkerChecksTheInstalledBinaryToo(t *testing.T) {
	path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.1.0": good(t, "1.1.0")})
	f := newFollower(t, path, true)
	if err := f.try(context.Background(), "1.1.0"); err == nil || !strings.Contains(err.Error(), "installed partition 1.1.0 does not hold") {
		t.Errorf("err = %v", err)
	}
	wantFiles(t, path, map[string]string{"partition": "1.0.0", "partition.previous": "1.1.0"})
}

// A watching process that ends without a word leaves the version before in
// place, and the version is not tried again.
// Not parallel: it sets environment variables, the version, the address of the releases, the check of signatures and the path of the binary.
func TestAWorkerWhoseWatcherEndsGoesOnAsBefore(t *testing.T) {
	binary := fakeBinary("1.1.0")
	release := good(t, "1.1.0")
	release.signed = func(s *updatetest.Sigstore, archive []byte) []byte {
		return s.Attest(t, updatetest.Release(), archive, []byte(binary))
	}
	path := releaseServer(t, "1.0.0", "1.1.0", map[string]fakeRelease{"1.1.0": release})
	f := newFollower(t, path, true)
	for range 2 {
		if err := f.try(context.Background(), "1.1.0"); err == nil || !strings.Contains(err.Error(), "ended without a result") {
			t.Errorf("err = %v", err)
		}
		wantFiles(t, path, map[string]string{"partition": "1.0.0", "partition.previous": "1.1.0"})
	}
	if v, why := f.last(context.Background()); v != "1.1.0" || !strings.Contains(why, "ended without a result") {
		t.Errorf("last = %q, %q", v, why)
	}
}

// Between the install and the exchange someone replaces the binary: it is not
// run, not even to ask its version.
// Not parallel: it sets the check of signatures.
func TestTheGuardRefusesAReplacedBinary(t *testing.T) {
	sigstore := updatetest.New(t)
	old := signature
	t.Cleanup(func() { signature = old })
	signature = update.Signature{Trusted: sigstore}
	dir := t.TempDir()
	path, ran := filepath.Join(dir, "partition"), filepath.Join(dir, "ran")
	script := "#!/bin/sh\ntouch '" + ran + "'\necho 'partition 1.1.0'\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f := newFollower(t, path, true)
	f.guard.begin(sigstore.Attest(t, updatetest.Release(), []byte("the release")))
	if _, err := f.exchange().Check(context.Background()); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the replaced binary was run")
	}
	// The exchange was begun, so the guard stays until the worker gave it up.
	f.guard.endUnasked()
	if _, err := f.exchange().Check(context.Background()); err == nil {
		t.Error("the guard ended before the exchange")
	}
	f.guard.end()
	if v, err := f.exchange().Check(context.Background()); err != nil || v != "1.1.0" {
		t.Errorf("an exchange a person asks for: %q, %v", v, err)
	}
}

// The Sigstore of the run, so that the binaries that trust it are built once.
var sigstoreOfTheRun struct {
	once  sync.Once
	store *updatetest.Sigstore
	root  string
}

// followLimitOfTests is short: some tests wait for it to pass.
const followLimitOfTests = "4s"

// buildFollowing builds version v that updates from releasesOfTests and trusts
// the Sigstore of the run. A worker of it gives a new version limit to come up.
func buildFollowing(t *testing.T, path, v, limit string) {
	t.Helper()
	s := &sigstoreOfTheRun
	s.once.Do(func() { s.store = updatetest.New(t); s.root = s.store.Root(t) })
	goBuild(t, path, "-ldflags", "-X main.version="+v+" -X main.releasesURL="+releasesOfTests+" -X main.followLimit="+limit+
		" -X github.com/GravionLabs/partition/internal/update.linkedRoot="+s.root, ".")
}

// signedRelease serves a signed release v whose binary updates from there too,
// and returns the entry of the environment with which a process finds it.
func signedRelease(t *testing.T, v string) string {
	t.Helper()
	next := filepath.Join(t.TempDir(), "partition")
	buildFollowing(t, next, v, followLimitOfTests)
	binary, err := os.ReadFile(next)
	if err != nil {
		t.Fatal(err)
	}
	archive := targz(t, entry{"partition", string(binary)})
	name := "partition-" + v + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	files := map[string][]byte{
		name: archive, name + ".sha256": fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(archive), name),
		"partition-" + v + ".sigstore.jsonl": sigstoreOfTheRun.store.Attest(t, updatetest.Release(), archive, binary),
	}
	var assets []string
	for file := range files {
		assets = append(assets, fmt.Sprintf(`{"name": %q, "browser_download_url": %q}`, file, siteOfTests+"/files/"+file))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/tags/v"+v, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"tag_name": "v%s", "assets": [%s]}`, v, strings.Join(assets, ","))
	})
	mux.HandleFunc("/files/{name}", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(files[r.PathValue("name")]) })
	return releaseSite(t, mux)
}

// startFollowing starts a built worker of version 1.0.0 with one session, that
// may follow; there is a signed release 1.1.0. more changes its setup.
func startFollowing(t *testing.T, more ...func(*workerSetup)) *startedWorker {
	t.Helper()
	setup := workerSetup{session: true, slots: 2, settings: "follow_version: true\n", env: []string{signedRelease(t, "1.1.0")},
		build: func(path string) { buildFollowing(t, path, "1.0.0", followLimitOfTests) }}
	for _, change := range more {
		change(&setup)
	}
	w := startWorker(t, setup)
	w.waitFor("session", func() bool { return w.started("job-1") })
	return w
}

func (w *startedWorker) want(version, refuse string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wanted, w.refuse = version, refuse
}

func (w *startedWorker) lastRegister() protocol.RegisterRequest {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.registers[len(w.registers)-1]
}

func TestABuiltWorkerFollowsTheDispatcherWithoutEndingASession(t *testing.T) {
	t.Parallel()
	w := startFollowing(t)
	w.want("1.1.0", "")
	w.waitFor("the new version beside the session", func() bool { return strings.Contains(w.out.String(), "the new version takes new jobs") })
	w.give("2")
	w.waitFor("a session of the new version", func() bool { return w.started("job-2") })
	w.wantPIDFile("1.0.0")
	w.release("job-1")
	w.wantPIDFile("1.1.0")
	w.release("job-2")
	if o := w.results(2); !slices.Equal(o, []protocol.Outcome{protocol.OutcomeSucceeded, protocol.OutcomeSucceeded}) {
		t.Errorf("outcomes %v:\n%s", o, w.out)
	}
	wantVersion(t, w.binary, "1.1.0")
	wantVersion(t, w.binary+".previous", "1.0.0")
	// The process that watched ended, and so did the helper.
	w.waitFor("no child", func() bool { return len(w.children()) == 0 })
	w.waitFor("the last registration", func() bool { return w.lastRegister().Version == "1.1.0" })
	if r := w.lastRegister(); r.FollowsVersion == nil || !*r.FollowsVersion || r.RefusedVersion != nil {
		t.Errorf("follows %v, refused %v", r.FollowsVersion, r.RefusedVersion)
	}
	if n := strings.Count(w.out.String(), "installing the version"); n != 1 {
		t.Errorf("%d installs:\n%s", n, w.out)
	}
	w.stop(syscall.SIGTERM)
}

// wentBack waits until the worker runs as 1.0.0 in another process and
// said why, and checks that it does not try again. It returns the process.
func (w *startedWorker) wentBack() int {
	w.t.Helper()
	pid := 0
	w.waitFor("the version before", func() bool {
		o, err := restart.Read(w.pidFile)
		pid = o.PID
		return err == nil && o.Version == "1.0.0" && o.PID != w.cmd.Process.Pid
	})
	w.waitFor("the report", func() bool {
		r := w.lastRegister()
		return r.Version == "1.0.0" && r.RefusedVersion != nil && r.RefusedVersion.Version == "1.1.0" &&
			strings.Contains(r.RefusedVersion.Reason, "did not come up")
	})
	wantVersion(w.t, w.binary, "1.0.0")
	// It is still asked for.
	_, before, _ := w.seen()
	w.waitFor("another pull", func() bool { _, pulls, _ := w.seen(); return pulls > before })
	time.Sleep(300 * time.Millisecond)
	if n := strings.Count(w.out.String(), "installing the version"); n != 1 {
		w.t.Errorf("%d installs:\n%s", n, w.out)
	}
	if o := w.results(1); !slices.Equal(o, []protocol.Outcome{protocol.OutcomeSucceeded}) {
		w.t.Errorf("outcomes %v:\n%s", o, w.out)
	}
	return pid
}

func (w *startedWorker) stopOther(pid int) {
	w.t.Helper()
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		w.t.Fatal(err)
	}
	w.waitFor("the end of the worker", func() bool { return !restart.Running(pid) })
}

func TestABuiltWorkerGoesBackWithoutAPerson(t *testing.T) {
	t.Parallel()
	w := startFollowing(t)
	w.want("1.1.0", "1.1.0")
	w.waitFor("the exchange", func() bool { return strings.Contains(w.out.String(), "exchange asked for") })
	w.release("job-1")
	pid := w.wentBack()
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	w.stopOther(pid)
}

// The same for a service: its manager stops and starts it, and the process that
// watches is outside of the service.
func TestABuiltWorkerOfAServiceGoesBackWithoutAPerson(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	w := startFollowing(t, func(s *workerSetup) {
		s.env, s.bin = append(s.env, restart.EnvService+"=systemd:w.service"), []string{bin}
	})
	manager := managerScript(t, w)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(manager), "systemctl"))
	if err != nil {
		t.Fatal(err)
	}
	scope := "#!/bin/sh\necho \"$*\" >> '" + manager + ".scope'\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n"
	for name, script := range map[string]string{"systemctl": string(data), "systemd-run": scope} {
		if err := writeProgram(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.want("1.1.0", "1.1.0")
	w.waitFor("the exchange", func() bool { return strings.Contains(w.out.String(), "exchange asked for") })
	w.release("job-1")
	pid := w.wentBack()
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if asked, err := os.ReadFile(manager); err != nil || !strings.Contains(string(asked), "start w.service") {
		t.Errorf("the manager was asked %q, %v", asked, err)
	}
	if asked, err := os.ReadFile(manager + ".scope"); err != nil || !strings.HasPrefix(string(asked), "--user --scope") {
		t.Errorf("the watching process has no scope: %q, %v", asked, err)
	}
	if out, err := os.ReadFile(manager + ".out"); err != nil || strings.Contains(string(out), "installing the version") {
		t.Errorf("the worker its manager started tries again: %s, %v", out, err)
	}
	w.stopOther(pid)
}

// A person stops the worker while it waits for its session: the version before
// is put back, and the next start may try again.
func TestAStopUndoesTheInstall(t *testing.T) {
	t.Parallel()
	w := startFollowing(t)
	w.want("1.1.0", "")
	w.waitFor("the new version", func() bool { return strings.Contains(w.out.String(), "the new version takes new jobs") })
	w.stop(syscall.SIGTERM)
	wantVersion(t, w.binary, "1.0.0")
	if tried, err := update.Tried(w.config + triedSuffix).Read(); err != nil || len(tried) != 0 {
		t.Errorf("tried %v, %v:\n%s", tried, err, w.out)
	}
	if o := w.pidOfWatcher(); o != "" {
		t.Errorf("the watching process %s is left", o)
	}
}

func (w *startedWorker) pidOfWatcher() string {
	for line := range strings.SplitSeq(w.out.String(), "\n") {
		if _, rest, ok := strings.Cut(line, "asked process "); ok {
			pid, _, _ := strings.Cut(rest, " ")
			if n, err := strconv.Atoi(pid); err == nil && n != w.cmd.Process.Pid && restart.Running(n) {
				return pid
			}
		}
	}
	return ""
}
