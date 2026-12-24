package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/signin/signintest"
)

func TestLoginWriteToolsAndLogout(t *testing.T) {
	provider := signintest.New(t)
	file := filepath.Join(t.TempDir(), "login.json")
	command := func(run func(args []string, stdout, stderr io.Writer) int, args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if out := stdout.String() + stderr.String(); strings.Contains(out, "SECRET") || strings.Contains(out, "eyJ") {
			t.Fatalf("a secret is told: %s", out)
		}
		return code, stdout.String(), stderr.String()
	}
	// The read side, for the server of the protocol.
	dispatcher := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(dispatcher.Close)
	mcpArgs := []string{"--dispatcher", dispatcher.URL, "--token-file", tokenFileWith(t, secretToken),
		"--fingerprint", "sha256:" + strings.Repeat("0", 64), "--login-file", file}
	tools := func(more ...string) (int, string, string) {
		return command(func(a []string, o, e io.Writer) int {
			return mcpCommand(a, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), o, e)
		}, append(mcpArgs, more...)...)
	}
	has := func(stdout string) bool { return strings.Contains(stdout, `"name":"set_cost_limit"`) }

	if code, stdout, stderr := tools("--write"); code != 0 || has(stdout) || !strings.Contains(stderr, "partition login") {
		t.Errorf("not signed in: %d %q %q", code, stdout, stderr)
	}
	code, stdout, stderr := command(loginCommand, "--web", provider.URL, "--ca-file", provider.Keys.CAFile(), "--login-file", file)
	if code != 0 || !strings.Contains(stdout, "ABCD-EFGH") {
		t.Fatalf("login: %d %q %q", code, stdout, stderr)
	}
	if code, stdout, stderr := tools(); code != 0 || has(stdout) || stderr != "" {
		t.Errorf("without --write: %d %q %q", code, stdout, stderr)
	}
	if code, stdout, stderr := tools("--write"); code != 0 || !has(stdout) || stderr != "" {
		t.Errorf("with --write: %d %q %q", code, stdout, stderr)
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := tools("--write"); code != 1 || stdout != "" || !strings.Contains(stderr, "0600") {
		t.Errorf("open file: %d %q %q", code, stdout, stderr)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := command(logoutCommand, "--login-file", file); code != 0 || stdout != "Signed out.\n" || provider.Sessions() != 0 {
		t.Errorf("logout: %d %q %q %d", code, stdout, stderr, provider.Sessions())
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the file is still there")
	}
	if code, stdout, _ := command(logoutCommand, "--login-file", file); code != 0 || stdout != "Nobody is signed in.\n" {
		t.Errorf("twice: %d %q", code, stdout)
	}
	if code, _, stderr := command(loginCommand); code != 2 || !strings.Contains(stderr, "usage: partition login") {
		t.Errorf("usage: %d %q", code, stderr)
	}
}
