package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/GravionLabs/partition/internal/restart"
)

func TestAnotherFormOfTheServiceIsRefused(t *testing.T) {
	t.Setenv(restart.EnvService, "partition.service")
	for _, args := range [][]string{
		{"worker", "--dispatcher", "https://x:1", "--token-file", "t", "--config", "c"},
		{"dispatch", "--listen", "127.0.0.1:0", "--config", "c", "--cert", "c", "--key", "k"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		errOut := stderr.String()
		if code != 2 || !strings.Contains(errOut, "PARTITION_SERVICE") || !strings.Contains(errOut, "systemd:<unit>") {
			t.Errorf("%s: exit %d, %q", args[0], code, errOut)
		}
	}
}

// managerScript stands in for systemctl: it stops the process of the pid file
// and starts the worker again, and writes down what it was asked.
func managerScript(t *testing.T, w *startedWorker) (log string) {
	t.Helper()
	bin := t.TempDir()
	log = filepath.Join(bin, "asked")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> '" + log + "'\n" +
		"case \"$2\" in\n" +
		"stop) pid=$(head -n 1 '" + w.pidFile + "'); kill \"$pid\"; while kill -0 \"$pid\" 2>/dev/null; do sleep 0.05; done;;\n" +
		"start) cd '" + w.dir + "'; env '" + w.gh.path() + "' '" + w.binary + "' '" + strings.Join(w.args, "' '") + "' >>'" + log + ".out' 2>&1 &\n" +
		";;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// A built worker of a service that does not come up: its manager stops it and
// starts the version before, not the terminal of the command.
func TestUpdateGoesBackThroughTheManager(t *testing.T) {
	url := releases(t, "1.1.0", func(path, url string) { buildUpdating(t, path, "1.1.0", url) })
	t.Setenv(restart.EnvService, "systemd:w.service")
	w := startFakeWorkers(t, 1, url, "hangs")[0]
	if s, err := restart.ReadState(w.pidFile); err != nil || s.Service != "systemd:w.service" {
		t.Fatalf("state %+v, %v", s, err)
	}
	log := managerScript(t, w)
	t.Cleanup(func() {
		if o, err := restart.Read(w.pidFile); err == nil && o.PID != w.cmd.Process.Pid {
			_ = syscall.Kill(o.PID, syscall.SIGKILL)
		}
	})

	u := startUpdate(t, w.binary, "--limit", "3s", "--restart", w.pidFile)
	u.end(1)
	u.says("did not come up as partition 1.1.0", "partition 1.0.0 is back", "started w.service on partition 1.0.0")
	wantVersion(t, w.binary, "1.0.0")
	asked, err := os.ReadFile(log)
	want := []string{"--user stop w.service", "--user reset-failed w.service", "--user start w.service"}
	if err != nil || !slices.Equal(strings.Split(strings.TrimSpace(string(asked)), "\n"), want) {
		t.Errorf("asked %q, %v", asked, err)
	}
	o, err := restart.Read(w.pidFile)
	if err != nil || o.Version != "1.0.0" || o.PID == w.cmd.Process.Pid || o.PID == u.cmd.Process.Pid || !restart.Running(o.PID) {
		t.Fatalf("pid file %+v, %v, command %s", o, err, strconv.Itoa(u.cmd.Process.Pid))
	}
	if err := syscall.Kill(o.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	w.waitFor("the end of the started worker", func() bool { return !restart.Running(o.PID) })
}
