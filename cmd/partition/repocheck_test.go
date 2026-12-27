package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// checkHub is o/r as GitHub serves it to the app.
type checkHub struct {
	mu          sync.Mutex
	calls       []string
	permissions map[string]string
	// refuse answers a path with 500.
	refuse map[string]bool
	// config is .agents/config.json; "" is a repository without it.
	config string
	// repository is the answer to GET /repos/o/r.
	repository map[string]any
	// extra are further answers by path.
	extra map[string]any
}

func newCheckHub(t *testing.T) *checkHub {
	h := &checkHub{refuse: map[string]bool{}, repository: map[string]any{"default_branch": "main", "delete_branch_on_merge": false}, permissions: map[string]string{
		"metadata": "read", "contents": "write", "issues": "write", "pull_requests": "write",
		"checks": "read", "statuses": "read", "actions": "write",
	}}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = "" })
	t.Setenv("PARTITION_GITHUB_APP_ID", "")
	t.Setenv("PARTITION_GITHUB_APP_KEY_FILE", "")
	return h
}

func (h *checkHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, r.Method+" "+r.URL.Path)
	if h.refuse[r.URL.Path] {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	file := func(content string) any {
		return map[string]any{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))}
	}
	var answer any
	switch r.URL.Path {
	case "/repos/o/r":
		answer = h.repository
	case "/repos/o/r/git/ref/heads/release/next":
		answer = map[string]any{"object": map[string]any{"sha": strings.Repeat("a", 40)}}
	case "/repos/o/r/installation":
		answer = map[string]any{"id": 5, "permissions": h.permissions}
	case "/app/installations/5/access_tokens":
		w.WriteHeader(http.StatusCreated)
		answer = map[string]any{"token": "ghs_secret", "expires_at": "2030-01-01T00:00:00Z"}
	case "/repos/o/r/git/ref/heads/main":
		answer = map[string]any{"object": map[string]any{"sha": strings.Repeat("a", 40)}}
	case "/repos/o/r/labels":
		answer = []any{map[string]any{"name": "ready"}, map[string]any{"name": "agent:handover"}, map[string]any{"name": "bug"}, map[string]any{"name": "partition:proposal"}}
	case "/repos/o/r/commits/" + strings.Repeat("a", 40) + "/check-runs":
		answer = map[string]any{"total_count": 1}
	case "/repos/o/r/commits/" + strings.Repeat("a", 40) + "/status":
		answer = map[string]any{"total_count": 0}
	case "/repos/o/r/contents/.agents/config.json":
		if h.config == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answer = file(h.config)
	case "/repos/o/r/contents/AGENTS.md":
		answer = file("The gate is `make`.\n")
	case "/repos/o/r/contents/.github/workflows/c.yml":
		answer = file("run-name: ${{ inputs.request }}\non:\n  workflow_dispatch:\n    inputs:\n      commit: {}\n      request: {}\n")
	case "/repos/o/r/contents/.github/workflows/r.yml":
		answer = file("on: push\n")
	default:
		found, ok := h.extra[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answer = found
	}
	_ = json.NewEncoder(w).Encode(answer)
}

// appConfig writes a partition.yaml of an app and returns its path, that of the
// key file and the key.
func appConfig(t *testing.T) (config, keyFile string, key []byte) {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	key = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)})
	dir := t.TempDir()
	keyFile = filepath.Join(dir, "the-app-key.pem")
	config = filepath.Join(dir, "partition.yaml")
	for path, data := range map[string][]byte{keyFile: key,
		config: []byte("github:\n  app_id: 1\n  app_key_file: " + keyFile + "\n" +
			"flows:\n  standard:\n    flow: default\n    budget: 5\n    roles:\n      review: {tier: strong, harness: claude}\n" +
			"routes:\n  - policy: standard\n")} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return config, keyFile, key
}

func repoCheck(t *testing.T, config, keyFile string, key []byte, args ...string) (int, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(append([]string{"repo", "check", "--config", config}, args...), &out, &errs)
	all := out.String() + errs.String()
	for _, secret := range []string{"ghs_secret", keyFile, filepath.Base(keyFile), string(bytes.Split(key, []byte("\n"))[1]), "Bearer"} {
		if strings.Contains(all, secret) {
			t.Errorf("the output holds %q:\n%s", secret, all)
		}
	}
	return code, all
}

func TestRepoCheckArguments(t *testing.T) {
	for _, args := range [][]string{
		{"repo"}, {"repo", "list"}, {"repo", "check"}, {"repo", "check", "o/r"},
		{"repo", "check", "--config", "p.yaml"}, {"repo", "check", "--config", "p.yaml", "o"},
		{"repo", "check", "--config", "p.yaml", "o/.."}, {"repo", "check", "--config", "p.yaml", "o/r?x=1"},
		{"repo", "check", "--config", "p.yaml", "o/r", "o/s"},
	} {
		ran(t, 2, args, "usage: partition repo check")
	}
}

func TestRepoCheckNamesNoKeyFile(t *testing.T) {
	newCheckHub(t)
	config, keyFile, key := appConfig(t)
	// Others can read it: the app is refused.
	if err := os.Chmod(keyFile, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := repoCheck(t, config, keyFile, key, "o/r")
	if code != 1 || !strings.Contains(out, "the GitHub App cannot be loaded") {
		t.Errorf("%d %s", code, out)
	}
	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	if code, out := repoCheck(t, config, keyFile, key, "o/r"); code != 1 {
		t.Errorf("%d %s", code, out)
	}
}

func TestRepoCheckReadsAndAnswers(t *testing.T) {
	s := database(t)
	h := newCheckHub(t)
	config, keyFile, key := appConfig(t)

	// Not in the store: a base is needed, and there is no user.
	code, out := repoCheck(t, config, keyFile, key, "o/r")
	if code != 1 || !strings.Contains(out, "name its base with --base") || len(h.calls) != 0 {
		t.Errorf("%d %s %v", code, out, h.calls)
	}
	code, out = repoCheck(t, config, keyFile, key, "--base", "main", "o/r")
	if code != 1 || !strings.Contains(out, "Required lines that are not yes: 1.") || !strings.Contains(out, "see: https://github.com/GravionLabs/partition/blob/main/docs/running.md#3-") {
		t.Errorf("%d %s", code, out)
	}

	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	code, out = repoCheck(t, config, keyFile, key, "o/r")
	if code != 1 || !strings.Contains(out, "alice has no grant") {
		t.Errorf("no grant: %d %s", code, out)
	}
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	before, err := s.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// The requests of one check, as docs/github-app.md counts them: two that
	// mint the read token and seven reads, three for the merge settings, then
	// two more for two workflows.
	count := func(want int) {
		t.Helper()
		if len(h.calls) != want {
			t.Errorf("%d requests, want %d: %v", len(h.calls), want, h.calls)
		}
		posts := 0
		for _, call := range h.calls {
			if call == "POST /app/installations/5/access_tokens" {
				posts++
			} else if !strings.HasPrefix(call, "GET ") {
				t.Errorf("a write: %s", call)
			}
		}
		// The read token and the one for the merge settings.
		if posts != 2 {
			t.Errorf("%d tokens", posts)
		}
		h.calls = nil
	}
	h.calls = nil
	code, out = repoCheck(t, config, keyFile, key, "O/R")
	if code != 0 || !strings.Contains(out, "Every required line is yes.") || !strings.Contains(out, "o/r, base main") {
		t.Errorf("%d %s", code, out)
	}
	count(12)
	doc, err := os.ReadFile("../../docs/github-app.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "sends 12 requests") || !strings.Contains(string(doc), "14 requests") {
		t.Error("docs/github-app.md does not name the requests of a check")
	}
	after, err := s.Settings(context.Background())
	if err != nil || fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("the settings changed: %v", err)
	}

	// Advice never fails the command.
	h.refuse["/repos/o/r/labels"] = true
	code, out = repoCheck(t, config, keyFile, key, "o/r")
	if code != 0 || !strings.Contains(out, "unknown  the accept label ready exists") || !strings.Contains(out, "yes      AGENTS.md names a gate") {
		t.Errorf("%d %s", code, out)
	}
	h.refuse["/repos/o/r/git/ref/heads/main"] = true
	code, out = repoCheck(t, config, keyFile, key, "o/r")
	if code != 1 || !strings.Contains(out, "unknown  the base branch main exists") || !strings.Contains(out, "HTTP 500") ||
		!strings.Contains(out, "yes      permission Contents: write") {
		t.Errorf("%d %s", code, out)
	}
	clear(h.refuse)

	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--release", "--candidate-workflow", "c.yml", "--release-workflow", "r.yml", "--by", "alice"})
	h.calls = nil
	code, out = repoCheck(t, config, keyFile, key, "o/r")
	if code != 0 || !strings.Contains(out, "yes      the workflow c.yml takes what partition sends") {
		t.Errorf("%d %s", code, out)
	}
	count(14)

	// A gate the two places do not agree on is advice.
	const line = " .agents/config.json has the gate AGENTS.md names"
	if strings.Contains(out, ".agents/config.json") {
		t.Errorf("a line without the file: %s", out)
	}
	for content, want := range map[string]string{
		`{"gate": "make"}`: "yes     " + line, `{"gate": "make test"}`: "no      " + line, `{}`: "no      " + line,
	} {
		h.config = content
		code, out = repoCheck(t, config, keyFile, key, "o/r")
		if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "Every required line is yes.") {
			t.Errorf("%s: %d, want %q: %s", content, code, want, out)
		}
	}
	h.config = ""

	// The advice about a base that a merge deletes never changes the status.
	for _, c := range []struct {
		repository map[string]any
		want       string
	}{
		{map[string]any{"default_branch": "main", "delete_branch_on_merge": true}, "no       the base branch release/next is not deleted on merge"},
		{map[string]any{"default_branch": "main", "delete_branch_on_merge": false}, "yes      the base branch release/next is not deleted on merge"},
		{map[string]any{"default_branch": "main"}, "unknown  the base branch release/next is not deleted on merge"},
	} {
		h.repository = c.repository
		code, out = repoCheck(t, config, keyFile, key, "--base", "release/next", "o/r")
		if code != 0 || !strings.Contains(out, c.want) {
			t.Errorf("%d, want %q: %s", code, c.want, out)
		}
	}
	h.refuse["/repos/o/r"] = true
	code, out = repoCheck(t, config, keyFile, key, "--base", "release/next", "o/r")
	if code != 0 || !strings.Contains(out, "unknown  the base branch release/next is not deleted on merge") {
		t.Errorf("%d %s", code, out)
	}
}

func TestCodeScanningIssuesAreSwitchedOnOnlyWithThePermission(t *testing.T) {
	s := database(t)
	h := newCheckHub(t)
	path, _, _ := appConfig(t)
	repo := func(code int, verb string, args []string, want ...string) {
		t.Helper()
		ran(t, code, append([]string{"settings", "repo", verb, "o/r", "--by", "alice"}, args...), want...)
	}
	add := []string{"--base", "main", "--user", "alice", "--code-scanning-issues"}
	repo(1, "add", add, "needs --config", "Code scanning alerts: read")
	repo(1, "add", append(add, "--config", path), "permission Code scanning alerts: read")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	h.permissions["security_events"] = "read"
	repo(0, "add", append(add, "--config", path), "Changed")
	repo(0, "set", []string{"--code-scanning-severity", "critical", "--code-scanning-days", "3", "--code-scanning-label", "flaw"}, "Changed")
	ran(t, 0, []string{"settings", "repo", "show"}, `"code_scanning":{"severity":"critical","days":3,"label":"flaw"}`)
	repo(1, "set", []string{"--code-scanning-issues=false", "--code-scanning-days", "3"}, "takes no key")
	repo(0, "set", []string{"--code-scanning-issues=false"}, "Changed")
	repo(1, "set", []string{"--code-scanning-days", "3"}, "set --code-scanning-issues")
	if stored, err := s.Settings(context.Background()); err != nil || strings.Contains(string(stored[0].Value), "code_scanning") {
		t.Error(stored, err)
	}
}

func TestAnImportSwitchesCodeScanningIssuesOnOnlyWithThePermission(t *testing.T) {
	database(t)
	h := newCheckHub(t)
	path, _, _ := appConfig(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, "repos:\n  - {repo: o/r, base: main, user: alice, code_scanning: {}}\n"...)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	ran(t, 1, []string{"config", "import", path, "--by", "alice"}, "permission Code scanning alerts: read")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")
	h.permissions["security_events"] = "read"
	ran(t, 0, []string{"config", "import", path, "--by", "alice"}, "Imported repository o/r")
}

func TestSecretScanningAlertsAreSwitchedOnOnlyWithThePermission(t *testing.T) {
	s := database(t)
	h := newCheckHub(t)
	path, _, _ := appConfig(t)
	add := []string{"settings", "repo", "add", "o/r", "--by", "alice", "--base", "main", "--user", "alice", "--secret-scanning-alerts"}
	ran(t, 1, add, "needs --config", "Secret scanning alerts: read")
	ran(t, 1, append(add, "--config", path), "permission Secret scanning alerts: read")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	h.permissions["secret_scanning_alerts"] = "read"
	ran(t, 0, append(add, "--config", path), "Changed")
	ran(t, 0, []string{"settings", "repo", "show"}, `"secret_scanning":true`)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--by", "alice", "--secret-scanning-alerts=false"}, "Changed")
	if stored, err := s.Settings(context.Background()); err != nil || strings.Contains(string(stored[0].Value), "secret_scanning") {
		t.Error(stored, err)
	}
}

func TestAnImportSwitchesSecretScanningAlertsOnOnlyWithThePermission(t *testing.T) {
	database(t)
	h := newCheckHub(t)
	path, _, _ := appConfig(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, "repos:\n  - {repo: o/r, base: main, user: alice, secret_scanning: true}\n"...)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	ran(t, 1, []string{"config", "import", path, "--by", "alice"}, "permission Secret scanning alerts: read")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")
	h.permissions["secret_scanning_alerts"] = "read"
	ran(t, 0, []string{"config", "import", path, "--by", "alice"}, "Imported repository o/r")
}
