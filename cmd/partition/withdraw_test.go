package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// withdrawHub is o/r with the releases v1.0.0 and v1.1.0, the latter latest.
type withdrawHub struct {
	push   bool
	latest string
	body   string
	writes []string
}

func (h *withdrawHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	data, _ := io.ReadAll(r.Body)
	var in struct {
		Body string `json:"body"`
	}
	_ = json.Unmarshal(data, &in)
	call := r.Method + " " + r.URL.Path
	if r.Method != http.MethodGet {
		h.writes = append(h.writes, call)
	}
	release := func(id int, tag, body string) map[string]any {
		return map[string]any{"id": id, "tag_name": tag, "name": "name \x1b[2J", "body": body, "html_url": "u/" + tag}
	}
	switch call {
	case "GET /user":
		answer(map[string]any{"login": "owner"})
	case "GET /repos/o/r":
		answer(map[string]any{"permissions": map[string]any{"push": h.push}})
	case "GET /repos/o/r/releases":
		answer([]any{release(1, "v1.0.0", ""), release(2, "v1.1.0", h.body)})
	case "GET /repos/o/r/releases/latest":
		answer(release(0, h.latest, ""))
	case "PATCH /repos/o/r/releases/1":
		h.latest = "v1.0.0"
		answer(map[string]any{})
	case "PATCH /repos/o/r/releases/2":
		h.body = in.Body
		answer(map[string]any{})
	case "GET /repos/o/r/issues":
		answer([]any{})
	case "POST /repos/o/r/issues":
		w.WriteHeader(http.StatusCreated)
		answer(map[string]any{"number": 5})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func runWithdraw(stdin string, args ...string) (int, string) {
	var out bytes.Buffer
	code := withdrawCommand(args, strings.NewReader(stdin), &out, &out)
	return code, out.String()
}

func TestReleaseWithdrawChecksItsArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{}, {"o/r", "1.0.0"}, {"--reason", " ", "o/r", "1.0.0"}, {"--reason", "x", "o/r"},
		{"--reason", "x", "--issue", "-1", "o/r", "1.0.0"}, {"--reason", "x", "nope", "1.0.0"}} {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{"release", "withdraw"}, args...), &stdout, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), withdrawUsage) {
			t.Errorf("%q: %d %q", args, code, stderr.String())
		}
	}
	if code, out := runWithdraw("", "--reason", "x", "o/r", "latest"); code != 1 || !strings.Contains(out, "version") {
		t.Errorf("no version: %d %q", code, out)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestReleaseWithdrawShowsAsksAndWrites(t *testing.T) {
	// Without a database.
	t.Setenv(envDatabaseURL, "")
	t.Setenv("GH_TOKEN", "gho_secret")
	h := &withdrawHub{latest: "v1.1.0"}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = "" })
	args := []string{"o/r", "v1.1.0", "--reason", "rows \x1b[31mget lost"}

	code, out := runWithdraw("y\n", args...)
	if code != 1 || len(h.writes) != 0 || !strings.Contains(out, "no write access") {
		t.Fatalf("without access: %d %q, writes %q", code, out, h.writes)
	}
	h.push = true
	code, out = runWithdraw("n\n", args...)
	if code != 1 || len(h.writes) != 0 || !strings.Contains(out, "Nothing was written.") {
		t.Fatalf("no: %d %q, writes %q", code, out, h.writes)
	}
	for _, want := range []string{"Release v1.1.0", "Latest release afterwards: v1.0.0", "a new issue with the label bug",
		"a note above its text", "installed copies", "packages, images and a site", `\u{001B}`} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
	if strings.ContainsRune(out, '\x1b') {
		t.Errorf("a control character reaches the terminal: %q", out)
	}
	code, out = runWithdraw("", append(args, "--yes")...)
	if code != 0 || strings.Contains(out, "[y/N]") || !strings.Contains(out, "issues/5") || !strings.Contains(out, "latest release is v1.0.0") {
		t.Fatalf("yes: %d %q", code, out)
	}
	writes := len(h.writes)
	code, out = runWithdraw("", args...)
	if code != 0 || len(h.writes) != writes || !strings.Contains(out, "withdrawn already") {
		t.Errorf("again: %d %q, writes %q", code, out, h.writes)
	}
}
