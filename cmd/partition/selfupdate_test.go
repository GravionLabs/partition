package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
)

func TestWhichDispatcherIsNotUpdatedByTheWebApp(t *testing.T) {
	t.Parallel()
	systemd, launchd := restart.Service{Manager: restart.Systemd, Name: "d.service"}, restart.Service{Manager: restart.Launchd, Name: "d"}
	for name, tc := range map[string]struct {
		service  restart.Service
		noPID    bool
		pid      int
		parent   int
		goos     string
		env      map[string]string
		noScopes bool
		want     string
	}{
		"in a terminal":                      {},
		"in a terminal that systemd started": {env: map[string]string{"SYSTEMD_EXEC_PID": "7"}},
		"in a terminal of macOS":             {goos: "darwin", env: map[string]string{"XPC_SERVICE_NAME": "application.com.apple.Terminal.1"}, parent: 1},
		"a unit":                             {service: systemd, env: map[string]string{"SYSTEMD_EXEC_PID": "42"}},
		"an agent of launchd":                {service: launchd, goos: "darwin", env: map[string]string{"XPC_SERVICE_NAME": "d"}, parent: 1},
		"without a pid file":                 {noPID: true, want: "--pid-file"},
		"in a container":                     {pid: 1, want: "container"},
		"a unit without systemd-run":         {service: systemd, noScopes: true, want: "systemd-run"},
		"a unit that names no service":       {env: map[string]string{"SYSTEMD_EXEC_PID": "42"}, want: restart.EnvService},
		"an agent that names no service":     {goos: "darwin", env: map[string]string{"XPC_SERVICE_NAME": "d"}, parent: 1, want: restart.EnvService},
	} {
		t.Run(name, func(t *testing.T) {
			in := installation{pidFile: "dispatcher.pid", service: tc.service}
			if tc.noPID {
				in.pidFile = ""
			}
			pid := 42
			if tc.pid != 0 {
				pid = tc.pid
			}
			look := func(string) (string, error) {
				if tc.noScopes {
					return "", errors.New("not found")
				}
				return "/usr/bin/systemd-run", nil
			}
			got := in.unsafe(func(k string) string { return tc.env[k] }, pid, tc.parent, tc.goos, look)
			if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTheCommandForAPerson(t *testing.T) {
	t.Parallel()
	for pidFile, want := range map[string]string{
		"":                    "partition update --version 1.1.0",
		"/run/dispatcher.pid": "partition update --version 1.1.0 --workers --restart /run/dispatcher.pid",
		"my dir/it's.pid":     `partition update --version 1.1.0 --workers --restart 'my dir/it'\''s.pid'`,
	} {
		if got := (installation{pidFile: pidFile}).command("1.1.0"); got != want {
			t.Errorf("%q: %s", pidFile, got)
		}
	}
}

func TestTheOutputOfAnUpdateHasNoSecretInTheLog(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	out := &logLines{log: slog.New(slog.NewTextHandler(&log, nil)), clean: logs.NewFilter("hunter2hunter2").Clean}
	for _, part := range []string{"cannot reach hunter2", "hunter2 at db\n\nsecond ", "line\n"} {
		if n, err := io.WriteString(out, part); err != nil || n != len(part) {
			t.Fatal(n, err)
		}
	}
	got := log.String()
	if strings.Count(got, "\n") != 2 || strings.Contains(got, "hunter2") || !strings.Contains(got, "at db") || !strings.Contains(got, "second line") {
		t.Errorf("log:\n%s", got)
	}
}

// The variable of the dispatcher alone starts nothing.
func TestAnUpdateThatWasNotStartedIsRefused(t *testing.T) {
	t.Parallel()
	d := prepareDispatcher(t, "", func(path string) { build(t, path, "1.0.0") })
	cmd := exec.Command(d.binary, "update", "--version", "1.1.0", "--workers", "--restart", d.pidFile)
	cmd.Env = append(append(os.Environ(), d.env...), envUpdateStarted+"=7")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "update 7 to partition 1.1.0 does not go on") {
		t.Errorf("%v\n%s", err, out)
	}
	wantVersion(t, d.binary, "1.0.0")
}

// webDispatcher is a built dispatcher with the web app.
type webDispatcher struct {
	*startedDispatcher
	issuer *webauthtest.Issuer
	web    string
	client *http.Client
}

// startWebDispatcher starts version 1.0.0 that updates from site, the entry
// of the environment of signedReleaseOf, with the web app, update.web and an
// admin.
func startWebDispatcher(t *testing.T, site string) *webDispatcher {
	t.Helper()
	return startWebDispatcherWith(t, site, "web: true")
}

// startWebDispatcherWith is startWebDispatcher with the section update given.
func startWebDispatcherWith(t *testing.T, site, updating string) *webDispatcher {
	t.Helper()
	issuer := webauthtest.New(t)
	sections := fmt.Sprintf("update: {%s}\nbackup: {command: 'echo dumped >> backups'}\nweb: {issuer: %q, audience: %s, client_id: app, keys_url: %q, "+
		"ca_file: %q, roles_claim: roles, admin_role: boss, operator_role: hand}\n", updating, issuer.URL, webauthtest.Audience, issuer.KeysURL, issuer.CAFile())
	d := &webDispatcher{issuer: issuer, startedDispatcher: prepareDispatcher(t, sections,
		func(path string) { buildFollowing(t, path, "1.0.0", followLimitOfTests) },
		[]string{"user", "link", "owner", "a-owner"})}
	d.env = append(d.env, site)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d.web = ln.Addr().String()
	_ = ln.Close()
	// The certificate is that of the listener of the workers, made for the test.
	d.client = &http.Client{Timeout: 25 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	d.launch("--web-listen", d.web, "--web-cert", filepath.Join(d.dir, "d.crt"), "--web-key", filepath.Join(d.dir, "d.key"))
	d.serves(1)
	t.Cleanup(func() {
		// One that went back runs in another process, which nobody else ends.
		if o, err := restart.Read(d.pidFile); err == nil && o.PID != d.cmd.Process.Pid {
			_ = syscall.Kill(o.PID, syscall.SIGKILL)
		}
	})
	return d
}

// call sends a request as the admin; status 0 is no answer.
func (d *webDispatcher) call(method, path, body string) (status int, answer string) {
	d.t.Helper()
	req, err := http.NewRequest(method, "https://"+d.web+path, strings.NewReader(body))
	if err != nil {
		d.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+d.issuer.Token("a-owner", time.Now(), map[string]any{"roles": []string{"boss"}}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func (d *webDispatcher) state() (s protocol.ReadState) {
	d.t.Helper()
	if status, body := d.call(http.MethodGet, protocol.PathState, ""); status == http.StatusOK {
		if err := json.Unmarshal([]byte(body), &s); err != nil {
			d.t.Fatal(err)
		}
	}
	return s
}

// start starts the update as the page does.
func (d *webDispatcher) start(v string) {
	d.t.Helper()
	d.waitFor("the offer", func() bool { u := d.state().PartitionUpdate; return u != nil && u.Offered })
	if status, body := d.call(http.MethodPost, protocol.PathUpdatePartition, `{"version":"`+v+`"}`); status != http.StatusOK {
		d.t.Fatalf("the start: %d %s\n%s", status, body, d.out)
	}
}

// ended waits until the state says how the update ended.
func (d *webDispatcher) endsAs(version, state string) *protocol.ReadPartitionUpdateRun {
	d.t.Helper()
	var last *protocol.ReadPartitionUpdateRun
	d.waitFor("the end as "+state, func() bool {
		s := d.state()
		if s.PartitionUpdate == nil || s.PartitionUpdate.Last == nil || s.DispatcherVersion != version {
			return false
		}
		last = s.PartitionUpdate.Last
		return last.State != protocol.UpdateGoesOn
	})
	if last.State != state || last.Version != "1.1.0" || last.From != "1.0.0" || last.By != "owner" || last.Ended == nil {
		d.t.Errorf("ended as %+v\n%s", last, d.out)
	}
	return last
}

// The web app starts the update: the dispatcher backs up, migrates and is
// exchanged, and then the worker follows, whose session goes on.
func TestTheWebAppUpdatesTheDispatcherAndTheWorker(t *testing.T) {
	t.Parallel()
	site := signedReleaseOf(t, "1.1.0", func(path string) {
		buildMigrating(t, path, "1.1.0", "-- compatible: yes, from 1.0.0\nCREATE TABLE exchange_test ();", followingFlags(t, "1.1.0", followLimitOfTests))
	})
	d := startWebDispatcher(t, site)
	workerBinary, workerPID := filepath.Join(t.TempDir(), "partition"), filepath.Join(d.dir, "worker.pid")
	buildFollowing(t, workerBinary, "1.0.0", "60s")
	started, workerOut := d.startSessionOf(workerBinary, "follow_version: true\n", "--pid-file", workerPID)
	t.Cleanup(func() {
		if o, err := restart.Read(workerPID); err == nil && o.PID != started.Process.Pid {
			_ = syscall.Kill(o.PID, syscall.SIGKILL)
		}
	})
	d.start("1.1.0")
	if status, body := d.call(http.MethodPost, protocol.PathUpdatePartition, `{"version":"1.1.0"}`); status == http.StatusOK {
		t.Errorf("a second start is taken: %s", body)
	}
	d.endsAs("1.1.0", protocol.UpdateDone)
	d.wantPIDFile("1.1.0")
	if n := d.count(testTable); n != 1 {
		t.Errorf("not migrated: %d tables", n)
	}
	if data, err := os.ReadFile(filepath.Join(d.dir, "backups")); err != nil || string(data) != "dumped\n" {
		t.Errorf("backups %q, %v", data, err)
	}
	// The log leaves out the password of the test database, which is a word of it.
	d.says("1.1.0 is installed", "The dispatcher asks the workers that allow it for")
	if n := d.count(`SELECT count(*) FROM events WHERE type = 'update.requested' AND payload->>'by' = 'owner' AND payload->>'via' = 'web'`); n != 1 {
		t.Errorf("%d requests of the person", n)
	}
	// The worker hears of it with a heartbeat, every 30 s.
	for deadline := time.Now().Add(90 * time.Second); d.count(`SELECT count(*) FROM workers WHERE version = '1.1.0'`) != 1; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no new version beside the session:\n%s\n%s", d.out, workerOut)
		}
	}
	if err := os.WriteFile(filepath.Join(d.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d.waitFor("the exchange of the worker", func() bool { return pidFileVersion(t, workerPID) == "1.1.0" })
	if n := d.count(`SELECT count(*) FROM leases`); n != 1 {
		t.Errorf("%d leases, want the one of the session:\n%s", n, workerOut)
	}
	d.stop()
}

// With update.auto nobody starts it: the dispatcher does, as the web app would,
// is exchanged, and then the workers are asked.
func TestADispatcherUpdatesItself(t *testing.T) {
	t.Parallel()
	site := signedReleaseOf(t, "1.1.0", func(path string) { buildFollowing(t, path, "1.1.0", followLimitOfTests) })
	d := startWebDispatcherWith(t, site, "auto: true")
	var last *protocol.ReadPartitionUpdateRun
	d.waitFor("the update by itself", func() bool {
		s := d.state()
		if s.DispatcherVersion != "1.1.0" || s.PartitionUpdate == nil || s.PartitionUpdate.Last == nil {
			return false
		}
		last = s.PartitionUpdate.Last
		return last.State != protocol.UpdateGoesOn
	})
	if last.State != protocol.UpdateDone || last.By != store.ByDispatcher {
		t.Errorf("ended as %+v\n%s", last, d.out)
	}
	d.wantPIDFile("1.1.0")
	if n := d.count(`SELECT count(*) FROM events WHERE type IN ('update.started', 'update.ended') AND payload->>'via' = 'dispatcher'`); n != 2 {
		t.Errorf("%d events of the dispatcher", n)
	}
	if n := d.count(`SELECT count(*) FROM events WHERE type = 'update.requested' AND payload->>'via' = 'dispatcher'`); n != 1 {
		t.Errorf("%d requests of the workers", n)
	}
	d.stop()
}

// buildBroken builds version v whose dispatcher ends at once.
func buildBroken(t *testing.T, path, v string) {
	t.Helper()
	flags := followingFlags(t, v, followLimitOfTests)
	cached(t, path, "broken\x00"+flags, func(out string) {
		dir := t.TempDir()
		file, overlay := filepath.Join(dir, "broken.go"), filepath.Join(dir, "overlay.json")
		at, err := filepath.Abs("broken.go")
		if err != nil {
			t.Fatal(err)
		}
		// The overlay adds a file to the package.
		replaced, err := json.Marshal(map[string]map[string]string{"Replace": {at: file}})
		if err != nil {
			t.Fatal(err)
		}
		source := "package main\n\nimport \"os\"\n\nfunc init() {\n\tif len(os.Args) > 1 && os.Args[1] == \"dispatch\" {\n\t\tos.Exit(3)\n\t}\n}\n"
		for name, content := range map[string][]byte{file: []byte(source), overlay: replaced} {
			if err := os.WriteFile(name, content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		runBuild(t, out, "-overlay", overlay, "-ldflags", flags, ".")
	})
}

// A version that does not come up is taken back with the dispatcher away, and
// the page then says why.
func TestTheUpdateOfTheWebAppGoesBackWithoutAPerson(t *testing.T) {
	t.Parallel()
	d := startWebDispatcher(t, signedReleaseOf(t, "1.1.0", func(path string) { buildBroken(t, path, "1.1.0") }))
	d.start("1.1.0")
	last := d.endsAs("1.0.0", protocol.UpdateFailed)
	if !strings.Contains(last.Reason, "did not come up") || !strings.Contains(last.Reason, "partition 1.0.0 was put back") {
		t.Errorf("reason %q", last.Reason)
	}
	wantVersion(t, d.binary, "1.0.0")
	if o, err := restart.Read(d.pidFile); err != nil || o.PID == d.cmd.Process.Pid || !restart.Running(o.PID) {
		t.Errorf("pid file %+v, %v", o, err)
	}
	if n := d.count(`SELECT count(*) FROM instance_updates`); n != 0 {
		t.Errorf("the workers are asked: %d", n)
	}
}

// The same for the user service: its manager stops it and starts the version
// before, and the update is outside of the service.
// Not parallel: it sets environment variables.
func TestTheUpdateOfAServiceGoesBackWithoutAPerson(t *testing.T) {
	t.Setenv(restart.EnvService, "systemd:d.service")
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	asked := filepath.Join(bin, "asked")
	for _, name := range []string{"systemctl", "systemd-run"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := startWebDispatcher(t, signedReleaseOf(t, "1.1.0", func(path string) { buildBroken(t, path, "1.1.0") }))
	// The unit stays down until it is started: the pid file names the process.
	manager := "#!/bin/sh\necho \"$*\" >> '" + asked + "'\ncase \"$2\" in\n" +
		"stop) pid=$(head -n 1 '" + d.pidFile + "'); kill \"$pid\" 2>/dev/null; while kill -0 \"$pid\" 2>/dev/null; do sleep 0.05; done;;\n" +
		"start) '" + strings.Join(d.cmd.Args, "' '") + "' >> '" + asked + ".out' 2>&1 &\n;;\nesac\n"
	scope := "#!/bin/sh\necho \"$*\" >> '" + asked + ".scope'\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n"
	for name, script := range map[string]string{"systemctl": manager, "systemd-run": scope} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d.start("1.1.0")
	last := d.endsAs("1.0.0", protocol.UpdateFailed)
	if !strings.Contains(last.Reason, "did not come up; d.service was started on ") || !strings.HasSuffix(last.Reason, " 1.0.0") {
		t.Errorf("reason %q", last.Reason)
	}
	wantVersion(t, d.binary, "1.0.0")
	if got, err := os.ReadFile(asked); err != nil || !strings.Contains(string(got), "stop d.service") || !strings.Contains(string(got), "start d.service") {
		t.Errorf("the manager was asked %q, %v", got, err)
	}
	if got, err := os.ReadFile(asked + ".scope"); err != nil || !strings.HasPrefix(string(got), "--user --scope") {
		t.Errorf("the update has no scope: %q, %v", got, err)
	}
}
