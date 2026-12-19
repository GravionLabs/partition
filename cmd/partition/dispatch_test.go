package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDispatchChecksItsArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	dir := t.TempDir()
	config := filepath.Join(dir, "dispatch.json")
	if err := os.WriteFile(config, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"nope":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"cert", "init", "--host", "server.lan", "--cert", filepath.Join(dir, "d.crt"), "--key", filepath.Join(dir, "d.key")}, &out, &errOut); code != 0 {
		t.Fatalf("cert init = %d: %s", code, errOut.String())
	}
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	full := func(listen, cfg string) []string {
		return []string{"dispatch", "--listen", listen, "--config", cfg, "--cert", crt, "--key", key}
	}
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStderr string
	}{
		{"no flags", []string{"dispatch"}, 2, "usage: partition dispatch --listen <addr>"},
		{"no key", []string{"dispatch", "--listen", "192.168.1.10:8443", "--config", config, "--cert", crt}, 2, "usage: partition dispatch"},
		{"unknown flag", []string{"dispatch", "--port", "1"}, 2, "flag provided but not defined"},
		{"every interface", full("0.0.0.0:8443", config), 2, "listens on every interface"},
		{"every interface v6", full("[::]:8443", config), 2, "listens on every interface"},
		{"no host", full(":8443", config), 2, "names no host"},
		{"no port", full("192.168.1.10", config), 2, "missing port"},
		{"bad config", full("192.168.1.10:8443", bad), 1, "unknown field"},
		{"missing config", full("192.168.1.10:8443", filepath.Join(dir, "none.json")), 1, "config:"},
		{"no database", full("192.168.1.10:8443", config), 1, "PARTITION_DATABASE_URL is not set"},
		{"bad certificate", []string{"dispatch", "--listen", "192.168.1.10:8443", "--config", config, "--cert", config, "--key", key}, 1, "certificate:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.wantCode {
				t.Errorf("exit code = %d, want %d; stderr %q", code, tt.wantCode, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestCertInit(t *testing.T) {
	dir := t.TempDir()
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"cert", "init", "--host", "server.lan", "--cert", crt, "--key", key}, &stdout, &stderr); code != 0 {
		t.Fatalf("cert init = %d: %s", code, stderr.String())
	}
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}\n$`).MatchString(stdout.String()) {
		t.Errorf("stdout = %q, want one fingerprint line", stdout.String())
	}
	if info, err := os.Stat(key); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key: %v %v, want mode 600", info, err)
	}
	if code := run([]string{"cert", "init", "--host", "server.lan", "--cert", crt, "--key", key}, &stdout, &stderr); code != 1 {
		t.Errorf("a second cert init over the files = %d, want 1", code)
	}

	for _, args := range [][]string{{"cert"}, {"cert", "make"}, {"cert", "init"}, {"cert", "init", "--host", "x", "extra"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "usage: partition cert init --host <name>") {
			t.Errorf("%q = %d, stderr %q", args, code, stderr.String())
		}
	}
}
