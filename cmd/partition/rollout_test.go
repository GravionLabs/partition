package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// releases serves a release of version v as the latest one and returns the
// entry of the environment with which a process finds it. build makes its
// binary.
func releases(t *testing.T, v string, build func(path string)) string {
	t.Helper()
	return releaseSite(t, v, release(t, v, build, nil), "/releases/latest")
}

// release returns the folder with the files of a release of version v. A binary
// is packed once for all tests, which only read the folder. attest makes the
// attestation of the archive and the binary; with nil there is none.
func release(t *testing.T, v string, build func(path string), attest func(archive, binary []byte) []byte) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), "partition")
	build(program)
	file, err := os.Open(program)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		t.Fatal(err)
	}
	return once(t, fmt.Sprintf("release\x00%s\x00%x\x00%t", v, sum.Sum(nil), attest != nil), func(dir string) {
		t.Helper()
		binary, err := os.ReadFile(program)
		if err != nil {
			t.Fatal(err)
		}
		archive := targz(t, entry{"partition", string(binary)})
		name := "partition-" + v + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
		files := map[string][]byte{name: archive, name + ".sha256": fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(archive), name)}
		if attest != nil {
			files["partition-"+v+".sigstore.jsonl"] = attest(archive, binary)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for file, content := range files {
			if err := os.WriteFile(filepath.Join(dir, file), content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// siteOfTests is where the built binaries look for releases. No such host
// exists: each test serves its own, as the proxy of the processes it starts. So
// a binary is built once for all tests, and the tests run beside each other.
const (
	siteOfTests     = "http://releases.invalid"
	releasesOfTests = siteOfTests + "/releases"
)

// releaseSite serves the release of version v in the folder dir at paths until
// the test ends, as siteOfTests to the processes that have the entry it returns
// in their environment.
func releaseSite(t *testing.T, v, dir string, paths ...string) string {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var assets []string
	for _, file := range files {
		assets = append(assets, fmt.Sprintf(`{"name": %q, "browser_download_url": %q}`, file.Name(), siteOfTests+"/files/"+file.Name()))
	}
	mux := http.NewServeMux()
	for _, path := range paths {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"tag_name": "v%s", "assets": [%s]}`, v, strings.Join(assets, ","))
		})
	}
	mux.Handle("/files/", http.StripPrefix("/files/", http.FileServer(http.Dir(dir))))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return "HTTP_PROXY=" + server.URL
}

// updating is a running partition update --restart.
type updating struct {
	t     *testing.T
	cmd   *exec.Cmd
	out   *lines
	ended chan error
}

// startUpdate starts it with the further entries env of the environment.
func startUpdate(t *testing.T, binary string, env []string, args ...string) *updating {
	t.Helper()
	u := &updating{t: t, cmd: exec.Command(binary, append([]string{"update", "--allow-unsigned"}, args...)...), out: &lines{}, ended: make(chan error, 1)}
	u.cmd.Env = append(os.Environ(), env...)
	u.cmd.Stdout, u.cmd.Stderr = u.out, u.out
	if err := u.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { u.ended <- u.cmd.Wait() }()
	t.Cleanup(func() { _ = u.cmd.Process.Kill() })
	return u
}

func (u *updating) says(want ...string) {
	u.t.Helper()
	for _, w := range want {
		for deadline := time.Now().Add(60 * time.Second); !strings.Contains(u.out.String(), w); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				u.t.Fatalf("no %q:\n%s", w, u.out)
			}
		}
	}
}

// end waits for the command to end with code.
func (u *updating) end(code int) {
	u.t.Helper()
	select {
	case <-u.ended:
	case <-time.After(60 * time.Second):
		u.t.Fatalf("update did not end:\n%s", u.out)
	}
	if got := u.cmd.ProcessState.ExitCode(); got != code {
		u.t.Fatalf("exit %d, want %d:\n%s", got, code, u.out)
	}
}

func wantVersion(t *testing.T, binary, v string) {
	t.Helper()
	out, err := exec.Command(binary, "version").Output()
	if err != nil || string(out) != "partition "+v+"\n" {
		t.Errorf("%s version = %q, %v; want %s", binary, out, err, v)
	}
}

func pidFileVersion(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	// A process that takes the file over removes it before it writes its own.
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	_, v, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	return v
}

// The dispatcher and the worker of one machine, in the order of the arguments:
// the worker first here, so the dispatcher waits for its session.
func TestUpdateExchangesProcessesInOrder(t *testing.T) {
	t.Parallel()
	site := releases(t, "1.1.0", func(path string) { build(t, path, "1.1.0") })
	d := startDispatcher(t, "")
	d.env = append(d.env, site)
	d.serves(1)
	workerPID := filepath.Join(d.dir, "worker.pid")
	// The worker is one of the installed binary too.
	worker, workerOut := d.startSessionOf(d.binary, "", "--pid-file", workerPID)

	u := startUpdate(t, d.binary, d.env, "--restart", workerPID, d.pidFile)
	u.says("partition 1.1.0 is installed", "waiting for 1 session to end")
	wantVersion(t, d.binary, "1.1.0")

	// Interrupted: nothing is harmed, and it says who has what.
	if err := u.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	u.end(1)
	u.says("interrupted", workerPID+": process "+strconv.Itoa(worker.Process.Pid)+" has partition 1.0.0",
		d.pidFile+": process "+strconv.Itoa(d.cmd.Process.Pid)+" has partition 1.0.0")
	if strings.Contains(d.out.String(), "exchange asked for") {
		t.Errorf("the dispatcher was asked before the worker was done:\n%s", d.out)
	}

	u = startUpdate(t, d.binary, d.env, "--restart", workerPID, d.pidFile)
	u.says("waiting for 1 session to end")
	if pidFileVersion(t, d.pidFile) != "1.0.0" {
		t.Error("the dispatcher did not wait for the worker")
	}
	if err := os.WriteFile(filepath.Join(d.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	u.end(0)
	u.says("All processes have partition 1.1.0.")
	for _, file := range []string{workerPID, d.pidFile} {
		if v := pidFileVersion(t, file); v != "1.1.0" {
			t.Errorf("%s: %s\n%s", file, v, workerOut)
		}
	}
	if n := d.count(`SELECT count(*) FROM leases WHERE release = 'completed'`); n != 1 {
		t.Errorf("%d completed leases:\n%s", n, workerOut)
	}
	d.stop()
}

// A dispatcher whose database was migrated is not put back.
func TestUpdateAfterAMigrationNamesTheBackup(t *testing.T) {
	t.Parallel()
	// The new version does not start on its own schema.
	site := releases(t, "1.1.0", func(path string) {
		buildMigrating(t, path, "1.1.0", "-- compatible: no, a test\nINSERT INTO partition_migrations (version) VALUES (999);")
	})
	d := startDispatcher(t, "backup: {command: 'echo dumped > the.dump'}\n")
	d.env = append(d.env, site)
	d.serves(1)

	u := startUpdate(t, d.binary, d.env, "--restart", d.pidFile)
	u.end(1)
	u.says("did not come up as partition 1.1.0", "the database was migrated", "is not put back", "echo dumped > the.dump",
		d.config, "pg_restore", "partition update --back", "does not run")
	wantVersion(t, d.binary, "1.1.0")
	select {
	case <-d.ended:
	case <-time.After(30 * time.Second):
		t.Fatalf("the dispatcher still runs:\n%s", d.out)
	}
}

// The command is run again after it was interrupted: the dispatcher, which it
// leaves alone then, migrated in the first run.
func TestUpdateAgainAfterAMigrationPutsNothingBack(t *testing.T) {
	t.Parallel()
	site := releases(t, "1.1.0", func(path string) {
		buildMigrating(t, path, "1.1.0", "-- compatible: no, a test\nCREATE TABLE exchange_test ();")
	})
	d := startDispatcher(t, "backup: {command: 'echo dumped > the.dump'}\n")
	d.env = append(d.env, site)
	d.serves(1)
	workerPID := filepath.Join(d.dir, "worker.pid")
	_, workerOut := d.startSessionOf(d.binary, "", "--pid-file", workerPID)

	u := startUpdate(t, d.binary, d.env, "--restart", d.pidFile, workerPID)
	u.says("process "+strconv.Itoa(d.cmd.Process.Pid)+" has partition 1.1.0", "waiting for 1 session to end")
	if err := u.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	u.end(1)

	// The worker refuses once its session ended.
	config := filepath.Join(d.dir, "worker.yaml")
	content, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(content, "unknown: 1\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	u = startUpdate(t, d.binary, d.env, "--restart", d.pidFile, workerPID)
	u.says("waiting for 1 session to end")
	if err := os.WriteFile(filepath.Join(d.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	u.end(1)
	u.says("does not take partition 1.1.0", "the database was migrated", "is not put back", "echo dumped > the.dump", d.config)
	wantVersion(t, d.binary, "1.1.0")
	if out := u.out.String(); strings.Contains(out, "is back") || strings.Contains(out, "partition restart") {
		t.Errorf("the version before is put back or recommended:\n%s\n%s", out, workerOut)
	}
	d.stop()
}

// The same with a migration marked compatible: the version before is put back
// without a backup, and the dispatcher goes on as it on the migrated database.
func TestUpdateGoesBackAfterACompatibleMigration(t *testing.T) {
	t.Parallel()
	site := releases(t, "1.1.0", func(path string) {
		buildMigrating(t, path, "1.1.0", "-- compatible: yes, from 1.0.0\nCREATE TABLE exchange_test ();")
	})
	d := startDispatcher(t, "backup: {command: 'echo dumped > the.dump'}\n")
	d.env = append(d.env, site)
	d.serves(1)
	workerPID := filepath.Join(d.dir, "worker.pid")
	_, workerOut := d.startSessionOf(d.binary, "", "--pid-file", workerPID)

	u := startUpdate(t, d.binary, d.env, "--restart", d.pidFile, workerPID)
	u.says("process "+strconv.Itoa(d.cmd.Process.Pid)+" has partition 1.1.0", "waiting for 1 session to end")
	if err := u.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	u.end(1)

	// The worker refuses once its session ended.
	config := filepath.Join(d.dir, "worker.yaml")
	content, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(content, "unknown: 1\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	u = startUpdate(t, d.binary, d.env, "--restart", d.pidFile, workerPID)
	u.says("waiting for 1 session to end")
	if err := os.WriteFile(filepath.Join(d.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	u.end(1)
	u.says("does not take partition 1.1.0", "partition 1.0.0 is back", "no backup is restored",
		"partition restart --pid-file "+d.pidFile)
	wantVersion(t, d.binary, "1.0.0")
	if out := u.out.String(); strings.Contains(out, "pg_restore") {
		t.Errorf("a backup is named:\n%s\n%s", out, workerOut)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"restart", "--pid-file", d.pidFile}, &stdout, &stderr); code != 0 {
		t.Fatalf("restart: %d %s", code, stderr.String())
	}
	d.wantPIDFile("1.0.0")
	d.says("serving again after the exchange")
	if n := d.count(testTable); n != 1 {
		t.Errorf("the migration is gone: %d tables", n)
	}
	d.stop()
}

// startFakeWorkers starts n built workers of one binary of version 1.0.0 that
// have the further entries env of the environment, each against a dispatcher of
// the test. broken is what that
// does with a register of another version: "" takes it, "ends" refuses it and
// "hangs" does not answer it.
func startFakeWorkers(t *testing.T, n int, broken string, env ...string) []*startedWorker {
	t.Helper()
	var workers []*startedWorker
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "partition")
	build(t, binary, "1.0.0")
	for i := range n {
		w := &startedWorker{workerSetup: workerSetup{env: env}, t: t, dir: t.TempDir(), binary: binary, out: &lines{}, ended: make(chan error, 1)}
		w.pidFile = filepath.Join(w.dir, "worker"+strconv.Itoa(i)+".pid")
		server := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path != protocol.PathRegister || broken == "" {
				w.serve(rw, r)
				return
			}
			body, _ := io.ReadAll(r.Body)
			var req protocol.RegisterRequest
			if err := protocol.Decode(body, &req); err != nil {
				t.Error(err)
			}
			switch {
			case req.Version == "1.0.0":
				r.Body = io.NopCloser(bytes.NewReader(body))
				w.serve(rw, r)
			case broken == "ends":
				rw.WriteHeader(http.StatusBadRequest)
			default: // tried again and again
				rw.WriteHeader(http.StatusInternalServerError)
			}
		}))
		t.Cleanup(server.Close)
		w.launch(server.URL, w.configure(server, "true"))
		workers = append(workers, w)
	}
	return workers
}

func TestUpdateGoesBackWhenAProcessDoesNotComeUp(t *testing.T) {
	t.Parallel()
	site := releases(t, "1.1.0", func(path string) { build(t, path, "1.1.0") })
	for _, broken := range []string{"ends", "hangs"} {
		t.Run(broken, func(t *testing.T) {
			t.Parallel()
			workers := startFakeWorkers(t, 2, broken, site)
			first, second := workers[0], workers[1]
			u := startUpdate(t, first.binary, []string{site}, "--limit", "3s", "--restart", first.pidFile, second.pidFile)
			u.says("did not come up as partition 1.1.0", "partition 1.0.0 is back", "Starting "+first.pidFile+" again")
			select {
			case <-first.ended:
			case <-time.After(30 * time.Second):
				t.Fatalf("the first worker still runs:\n%s", first.out)
			}
			// The command became that worker, in its terminal.
			want := strconv.Itoa(u.cmd.Process.Pid) + "\n1.0.0\n"
			first.waitFor("pid file of the worker started again", func() bool { data, _ := os.ReadFile(first.pidFile); return string(data) == want })
			wantVersion(t, first.binary, "1.0.0")
			if v := pidFileVersion(t, second.pidFile); v != "1.0.0" || strings.Contains(second.out.String(), "exchange asked for") {
				t.Errorf("the second worker was touched: %s\n%s", v, second.out)
			}
			if versions, _, _ := first.seen(); !slices.Equal(versions, []string{"1.0.0", "1.0.0"}) {
				t.Errorf("registered %v:\n%s", versions, u.out)
			}
			if err := u.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			u.end(0)
			u.says("Stopped.")
			second.stop(syscall.SIGTERM)
		})
	}
}

func TestUpdateGoesBackWhenACheckRefuses(t *testing.T) {
	t.Parallel()
	site := releases(t, "1.1.0", func(path string) { build(t, path, "1.1.0") })
	workers := startFakeWorkers(t, 2, "", site)
	first, second := workers[0], workers[1]
	config, err := os.ReadFile(first.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first.config, append(config, "unknown: 1\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	u := startUpdate(t, first.binary, []string{site}, "--restart", first.pidFile, second.pidFile)
	u.end(1)
	u.says("does not take partition 1.1.0", "unknown", "partition 1.0.0 is back", "nothing after "+first.pidFile+" is exchanged")
	wantVersion(t, first.binary, "1.0.0")
	if strings.Contains(second.out.String(), "exchange asked for") {
		t.Errorf("the second worker was asked:\n%s", second.out)
	}
	for _, w := range workers {
		w.wantPIDFile("1.0.0")
		w.stop(syscall.SIGTERM)
		if _, err := os.Stat(w.pidFile + ".state"); err == nil && w == second {
			t.Error("the state of a stopped process is left")
		}
	}
}

func TestUpdateStartsNothingThatDidNotRun(t *testing.T) {
	t.Parallel()
	site := releases(t, "1.1.0", func(path string) { build(t, path, "1.1.0") })
	dir := t.TempDir()
	binary := filepath.Join(dir, "partition")
	build(t, binary, "1.0.0")
	ended := exec.Command("true")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "stale.pid")
	if err := os.WriteFile(stale, []byte(strconv.Itoa(ended.Process.Pid)+"\n1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{stale: "does not run", filepath.Join(dir, "none.pid"): "there is no"} {
		u := startUpdate(t, binary, []string{site}, "--restart", file)
		u.end(1)
		u.says(want)
		wantVersion(t, binary, "1.0.0")
	}
	if _, err := os.Stat(binary + ".previous"); !os.IsNotExist(err) {
		t.Errorf("something was installed on %s: %v", runtime.GOOS, err)
	}
}

func TestUpdateRestartUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--restart"}, {"a.pid"}, {"--restart", "a.pid", "--force"}, {"--restart", "--check", "a.pid"},
		{"--restart", "--back", "a.pid"}, {"--limit", "1s"}, {"--limit", "0s", "--restart", "a.pid"},
		{"--workers"}, {"--workers", "--version", "1.1.0"}, {"--workers", "--restart", "a.pid"},
		{"--workers", "--version", "1.1.0", "--restart", "a.pid", "b.pid"}, {"--workers", "--back"}} {
		if code, _, errOut := updateRun(args...); code != 2 || errOut == "" {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}
