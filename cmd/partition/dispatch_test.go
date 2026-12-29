package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestDispatchChecksItsArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	dir := t.TempDir()
	const valid = `flows: {standard: {flow: default}}
routes: [{policy: standard}]
`
	config := filepath.Join(dir, "partition.yaml")
	bad := filepath.Join(dir, "bad.yaml")
	for path, content := range map[string]string{config: valid, bad: valid + "nope: 1\n"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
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
	github := write("github.yaml", valid+"github: {}\n", 0o600)
	t.Setenv("PARTITION_GITHUB_APP_ID", "1")
	t.Setenv("PARTITION_GITHUB_APP_KEY_FILE", write("app.pem", "not a key", 0o600))
	full := func(listen, cfg string) []string {
		return []string{"dispatch", "--listen", listen, "--config", cfg, "--cert", crt, "--key", key}
	}
	webSection := write("web.yaml", valid+`web:
  issuer: https://server:8443/realm
  audience: partition
  client_id: app
  keys_url: https://server:8443/keys
  roles_claim: roles
  admin_role: boss
  operator_role: hand
`, 0o600)
	web := func(cfg, listen string) []string {
		return append(full("192.168.1.10:8443", cfg), "--web-listen", listen, "--web-cert", crt, "--web-key", key)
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
		{"bad config", full("192.168.1.10:8443", bad), 1, "field nope not found"},
		{"missing config", full("192.168.1.10:8443", filepath.Join(dir, "none.yaml")), 1, "config:"},
		{"no database", full("192.168.1.10:8443", config), 1, "PARTITION_DATABASE_URL is not set"},
		{"bad app key", full("192.168.1.10:8443", github), 1, "not a PEM file"},
		{"reconcile zero", append(full("192.168.1.10:8443", config), "--reconcile", "0s"), 2, "is not positive"},
		{"bad certificate", []string{"dispatch", "--listen", "192.168.1.10:8443", "--config", config, "--cert", config, "--key", key}, 1, "certificate:"},
		{"web address only", append(full("192.168.1.10:8443", webSection), "--web-listen", "192.168.1.10:8444"), 2, "all three or none"},
		{"web certificate only", append(full("192.168.1.10:8443", webSection), "--web-cert", crt), 2, "all three or none"},
		{"no web key", append(full("192.168.1.10:8443", webSection), "--web-listen", "192.168.1.10:8444", "--web-cert", crt), 2, "all three or none"},
		{"empty web flag", append(full("192.168.1.10:8443", webSection), "--web-listen", ""), 2, "all three or none"},
		{"web on every interface", web(webSection, "0.0.0.0:8444"), 2, `--web-listen "0.0.0.0:8444" listens on every interface`},
		{"web on every interface v6", web(webSection, "[::]:8444"), 2, "listens on every interface"},
		{"web without host", web(webSection, ":8444"), 2, "names no host"},
		{"web without section", web(config, "192.168.1.10:8444"), 1, "web: --web-listen needs this section"},
		{"bad web certificate", append(full("192.168.1.10:8443", webSection), "--web-listen", "192.168.1.10:8444", "--web-cert", config, "--web-key", key), 1, "web certificate:"},
		{"web and no database", web(webSection, "192.168.1.10:8444"), 1, "PARTITION_DATABASE_URL is not set"},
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

// Not parallel: it sets environment variables.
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
	t.Setenv(config.EnvAppID, "1")
	t.Setenv(config.EnvAppKeyFile, keyFile)
	logger := slog.New(slog.DiscardHandler)

	g, err := loadGitHub(config.GitHub{}, logger)
	if err != nil || g.secret != nil || g.interval != 5*time.Minute {
		t.Fatalf("reader only: %+v, %v", g, err)
	}
	g, err = loadGitHub(config.GitHub{WebhookSecretFile: secretFile, Reconcile: config.Duration(time.Minute)}, logger)
	if err != nil || string(g.secret) != "hook" || g.interval != time.Minute {
		t.Fatalf("with webhooks: %+v, %v", g, err)
	}
	for _, c := range []struct {
		github config.GitHub
		every  time.Duration
		line   string
	}{
		{config.GitHub{}, 0, "reader only"},
		{config.GitHub{Ingress: "reader"}, 0, "reader only"},
		{config.GitHub{WebhookSecretFile: secretFile}, 0, "webhooks on /webhooks/github and the reader"},
		{config.GitHub{Ingress: "deliveries"}, 10 * time.Second, "deliveries, their log every 10s, and the reader"},
		{config.GitHub{Ingress: "deliveries", DeliveriesEvery: config.Duration(5 * time.Second)}, 5 * time.Second,
			"deliveries, their log every 5s, and the reader"},
	} {
		g, err := loadGitHub(c.github, logger)
		if err != nil || g.deliveries != c.every || g.ingress() != c.line {
			t.Errorf("%+v: every %s, %q, %v", c.github, g.deliveries, g.ingress(), err)
		}
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	for reader, want := range map[string]string{"": "", "rest": "", "pinax": filepath.Join(cache, "partition", "pinax")} {
		g, err := loadGitHub(config.GitHub{Reader: reader}, logger)
		if err != nil || g.pinaxDir != want {
			t.Errorf("reader %q: %+v, %v; want directory %q", reader, g, err, want)
		}
	}
	if _, err := loadGitHub(config.GitHub{WebhookSecretFile: filepath.Join(dir, "none")}, logger); err == nil ||
		!strings.Contains(err.Error(), "github.webhook_secret_file") {
		t.Errorf("a missing secret file: %v", err)
	}
}

// Not parallel: it sets environment variables.
func TestGitHubWithoutAnApp(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	t.Setenv(config.EnvAppID, "")
	t.Setenv(config.EnvAppKeyFile, "")
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const valid = "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"
	write("open.pem", "MIIsecret", 0o644)
	write("bad.pem", "MIIsecret", 0o600)
	write("block.pem", "-----BEGIN RSA PRIVATE KEY-----\nMIIsecret\n-----END RSA PRIVATE KEY-----\n", 0o600)
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	var out, errOut bytes.Buffer
	if code := run([]string{"cert", "init", "--host", "server.lan", "--cert", crt, "--key", key}, &out, &errOut); code != 0 {
		t.Fatalf("cert init = %d: %s", code, errOut.String())
	}
	for name, tt := range map[string]struct {
		github string
		want   []string
	}{
		"no app":     {"github: {}\n", []string{"github.app_id", "github.app_key_file"}},
		"open key":   {"github: {app_id: 1, app_key_file: open.pem}\n", []string{"github.app_key_file", "want 0600"}},
		"no PEM":     {"github: {app_id: 1, app_key_file: bad.pem}\n", []string{"github.app_key_file", "not a PEM file"}},
		"broken key": {"github: {app_id: 1, app_key_file: block.pem}\n", []string{"github.app_key_file"}},
		"pasted key": {"github:\n  app_id: 1\n  app_key_file: |\n    -----BEGIN RSA PRIVATE KEY-----\n    MIIsecret\n", []string{"github.app_key_file"}},
	} {
		cfg := write("partition.yaml", valid+tt.github, 0o600)
		for _, args := range [][]string{
			{"config", "check", cfg},
			{"dispatch", "--listen", "192.168.1.10:8443", "--config", cfg, "--cert", crt, "--key", key},
		} {
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 1 {
				t.Errorf("%s: %s = %d, want 1", name, args[0], code)
			}
			for _, want := range tt.want {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("%s: %s: stderr %q, want %q", name, args[0], stderr.String(), want)
				}
			}
			if strings.Contains(stdout.String()+stderr.String(), "MIIsecret") {
				t.Errorf("%s: %s shows the key", name, args[0])
			}
		}
	}
}

func TestCertInit(t *testing.T) {
	t.Parallel()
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

// Not parallel: it sets environment variables.
func TestDispatchRefusesAnUnknownFlowAndUser(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	dir := t.TempDir()
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	var out, errOut bytes.Buffer
	if code := run([]string{"cert", "init", "--host", "127.0.0.1", "--cert", crt, "--key", key}, &out, &errOut); code != 0 {
		t.Fatalf("cert init = %d: %s", code, errOut.String())
	}
	ghostRepository(t, url)
	for flowName, want := range map[string]string{
		"waterfall": `flows.standard.flow: no flow "waterfall"`,
		"default":   `repository a/b: user: there is no user "owner"`,
	} {
		cfg := filepath.Join(dir, flowName+".yaml")
		content := "flows: {standard: {flow: " + flowName + "}}\nroutes: [{policy: standard}]\n"
		if err := os.WriteFile(cfg, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{"dispatch", "--listen", "127.0.0.1:0", "--config", cfg, "--cert", crt, "--key", key}, &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), want) || (flowName == "waterfall" && !strings.Contains(stderr.String(), cfg)) {
			t.Errorf("dispatch = %d, stderr %q; want 1 and %q", code, stderr.String(), want)
		}
		if strings.Contains(stdout.String(), "Dispatching") {
			t.Errorf("it listened before the file was checked: %q", stdout.String())
		}
	}
}

// `partition settings backup` says from the log whether a backup runs.
func TestDispatchRecordsWhetherThereIsABackupCommand(t *testing.T) {
	t.Parallel()
	d := startDispatcher(t, "")
	d.serves(1)
	const want = "No backup runs: the partition.yaml of the dispatcher has no backup.command"
	if code, out, errOut := d.run("settings", "backup"); code != 0 || !strings.Contains(out, want) {
		t.Errorf("settings backup: %d %q %q, want %q", code, out, errOut, want)
	}
	d.stop()
}

// Not parallel: it sets environment variables.
func TestConfigCheck(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	dir := t.TempDir()
	cfg := filepath.Join(dir, "partition.yaml")
	const valid = "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"
	if err := os.WriteFile(cfg, []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{"config"}, args...), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	if code, stdout, stderr := check("check", cfg); code != 0 || !strings.Contains(stdout, "Skipped the checks of repositories and users") {
		t.Errorf("without a database: %d %q %q", code, stdout, stderr)
	}
	for _, args := range [][]string{nil, {"check"}, {"show", cfg}, {"check", cfg, "x"}} {
		if code, _, stderr := check(args...); code != 2 || !strings.Contains(stderr, "usage: partition config check") {
			t.Errorf("%q = %d %q", args, code, stderr)
		}
	}
	broken := filepath.Join(dir, "broken.yaml")
	if err := os.WriteFile(broken, []byte(valid+"github: {webhook_secret_file: none}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvAppID, "1")
	t.Setenv(config.EnvAppKeyFile, filepath.Join(dir, "none.pem"))
	if code, _, stderr := check("check", broken); code != 1 || !strings.Contains(stderr, config.EnvAppKeyFile) {
		t.Errorf("a missing app key: %d %q", code, stderr)
	}

	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	var out, errOut bytes.Buffer
	ghostRepository(t, url)
	if code, _, stderr := check("check", cfg); code != 1 || !strings.Contains(stderr, `repository a/b: user: there is no user "owner"`) {
		t.Errorf("an unknown user: %d %q", code, stderr)
	}
	if code := run([]string{"user", "create", "owner"}, &out, &errOut); code != 0 {
		t.Fatalf("user create = %d: %s", code, errOut.String())
	}
	if code, stdout, stderr := check("check", cfg); code != 0 || !strings.Contains(stdout, "passes all checks") {
		t.Errorf("with the user: %d %q %q", code, stdout, stderr)
	}
	ran(t, 0, []string{"settings", "repo", "add", "a/c", "--base", "main", "--user", "owner", "--by", "owner"})
	ran(t, 0, []string{"user", "grant", "owner", "a/b"})
	ran(t, 0, []string{"user", "grant", "owner", "a/c"})
	ran(t, 0, []string{"settings", "repo", "on", "a/b", "--by", "owner"})
	ran(t, 0, []string{"settings", "repo", "on", "a/c", "--by", "owner"})
	var stdout, stderr string
	latest, _ := flow.Builtin().Latest("default")
	pinned := filepath.Join(dir, "pinned.yaml")
	two := "flows: {standard: {flow: default}, trial: {flow: default, version: 19}}\n" +
		"routes: [{repo: a/c, policy: trial}, {label: bug, policy: trial}, {policy: standard}]\n"
	if err := os.WriteFile(pinned, []byte(two), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stdout, stderr = check("check", pinned)
	for _, want := range []string{
		fmt.Sprintf("New items of a/b, label bug: flow default v19 (flows.trial, version set there; the latest is v%d).", latest.Version()),
		fmt.Sprintf("New items of a/b: flow default v%d (flows.standard).", latest.Version()),
		fmt.Sprintf("New items of a/c: flow default v19 (flows.trial, version set there; the latest is v%d).", latest.Version()),
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout %q %q, want %q", stdout, stderr, want)
		}
	}
	if err := os.WriteFile(pinned, []byte(strings.Replace(two, "version: 19", "version: 99", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := check("check", pinned); code != 1 || !strings.Contains(stderr, "has no version 99; its versions are [19 20]") {
		t.Errorf("an unknown version: %d %q", code, stderr)
	}
}

// ghostRepository puts a repository into the store whose user does not exist,
// which the commands do not let in.
func ghostRepository(t *testing.T, url string) {
	t.Helper()
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(ctx, "admin"); err != nil {
		t.Fatal(err)
	}
	set, err := dispatcher.RepositorySetting(config.Repo{Repo: "a/b", Base: "main", User: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ImportSettings(ctx, []store.Setting{set}, "admin"); err != nil {
		t.Fatal(err)
	}
}
