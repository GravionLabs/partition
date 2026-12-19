package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/store/storetest"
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
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	noRepos := write("norepos.json", `{"github":{"repositories":[]}}`, 0o600)
	github := write("github.json", `{"github":{"repositories":["a/b"]}}`, 0o600)
	t.Setenv("DELIVER_APP_ID", "1")
	t.Setenv("DELIVER_APP_KEY_FILE", write("app.pem", "not a key", 0o600))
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
		{"no repository", full("192.168.1.10:8443", noRepos), 1, "names no repository"},
		{"bad app key", full("192.168.1.10:8443", github), 1, "not a PEM file"},
		{"reconcile zero", append(full("192.168.1.10:8443", config), "--reconcile", "0s"), 2, "is not positive"},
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

func TestLoadGitHub(t *testing.T) {
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(dir, "app.pem")
	secretFile := filepath.Join(dir, "secret")
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	for path, content := range map[string][]byte{keyFile: pemKey, secretFile: []byte("hook\n")} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DELIVER_APP_ID", "1")
	t.Setenv("DELIVER_APP_KEY_FILE", keyFile)
	logger := slog.New(slog.DiscardHandler)

	g, err := loadGitHub(config.GitHub{Repositories: []string{"a/b"}}, logger)
	if err != nil || g.secret != nil || g.interval != 5*time.Minute {
		t.Fatalf("reader only: %+v, %v", g, err)
	}
	g, err = loadGitHub(config.GitHub{
		Repositories: []string{"a/b"}, WebhookSecretFile: secretFile, Reconcile: config.Duration(time.Minute),
	}, logger)
	if err != nil || string(g.secret) != "hook" || g.interval != time.Minute {
		t.Fatalf("with webhooks: %+v, %v", g, err)
	}
	if _, err := loadGitHub(config.GitHub{WebhookSecretFile: filepath.Join(dir, "none")}, logger); err == nil {
		t.Error("a missing secret file was accepted")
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

func TestDispatchRefusesAnUnknownFlow(t *testing.T) {
	t.Setenv(envDatabaseURL, storetest.NewDatabase(t))
	dir := t.TempDir()
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	var out, errOut bytes.Buffer
	if code := run([]string{"cert", "init", "--host", "127.0.0.1", "--cert", crt, "--key", key}, &out, &errOut); code != 0 {
		t.Fatalf("cert init = %d: %s", code, errOut.String())
	}
	cfg := filepath.Join(dir, "dispatch.json")
	if err := os.WriteFile(cfg, []byte(`{"flow":{"name":"waterfall","user":"owner","base":"main"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"dispatch", "--listen", "127.0.0.1:0", "--config", cfg, "--cert", crt, "--key", key}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), `no flow "waterfall"`) {
		t.Errorf("dispatch = %d, stderr %q; want 1 and the unknown flow", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "Dispatching") {
		t.Errorf("it listened before the flow was checked: %q", stdout.String())
	}
}
