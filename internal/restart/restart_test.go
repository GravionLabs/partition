package restart

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker.pid")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// process starts a process that runs until the test ends.
func process(t *testing.T, args ...string) int {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}

// gone returns the id of a process that has ended.
func gone(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func TestPIDFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.pid")
	// The second write is that of the process after an exchange.
	for _, v := range []string{"1.0.0", "1.1.0"} {
		if err := WritePIDFile(path, v); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if want := strconv.Itoa(os.Getpid()) + "\n" + v + "\n"; err != nil || string(data) != want {
			t.Errorf("file %q, %v, want %q", data, err, want)
		}
	}
	if err := RemovePIDFile(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file is left: %v", err)
	}
}

func TestPIDFileOfOthers(t *testing.T) {
	other := strconv.Itoa(process(t, "sleep", "30")) + "\ndev\n"
	for name, tc := range map[string]struct{ content, want string }{
		"running":  {other, "still runs"},
		"no file":  {"a token\n", "not a pid file"},
		"a group":  {"-5\ndev\n", "not a pid file"},
		"too long": {strings.Repeat("1", 300), "not a pid file"},
	} {
		path := write(t, tc.content)
		if err := WritePIDFile(path, "dev"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err := RemovePIDFile(path); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(path); string(data) != tc.content {
			t.Errorf("%s: the file is %q", name, data)
		}
	}
	left := write(t, strconv.Itoa(gone(t))+"\ndev\n")
	if err := WritePIDFile(left, "dev"); err != nil {
		t.Errorf("a file left over: %v", err)
	}
}

func TestRequestSignalsOnlyAPartition(t *testing.T) {
	for name, tc := range map[string]struct {
		pid  int
		want string
	}{
		// Each would end by the signal, which is not sent.
		"another program": {process(t, "sleep", "30"), "no partition"},
		"ended":           {gone(t), "does not run"},
		"init":            {1, "not a pid file"},
	} {
		path := write(t, strconv.Itoa(tc.pid)+"\ndev\n")
		if _, err := Request(context.Background(), path); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Request(context.Background(), filepath.Join(t.TempDir(), "none")); err == nil || !strings.Contains(err.Error(), "there is no") {
		t.Errorf("no file: %v", err)
	}
}

func TestTry(t *testing.T) {
	for name, tc := range map[string]struct{ script, want string }{
		"ok":            {`[ "$1" = version ] && echo "partition 1.2.0"; exit 0`, ""},
		"does not run":  {`exit 1`, "version"},
		"other program": {`echo "something 1.0"`, "not the one of partition"},
		"refuses":       {`[ "$1" = version ] && { echo "partition 1.2.0"; exit 0; }; echo "partition: config: slots" >&2; exit 1`, "slots"},
	} {
		path := filepath.Join(t.TempDir(), "partition")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		version, err := Try(context.Background(), path, []string{"check"})
		if tc.want == "" && (err != nil || version != "1.2.0") {
			t.Errorf("%s: %q, %v", name, version, err)
		}
		if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
