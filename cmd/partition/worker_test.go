package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestWorkerCommandRefuses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(dir, "open")
	if err := os.WriteFile(open, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.yaml")
	for name, tc := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no flags":       {[]string{"worker"}, 2, "usage"},
		"readable token": {[]string{"worker", "--dispatcher", "https://x", "--token-file", open, "--config", missing}, 1, "0600"},
		"no config":      {[]string{"worker", "--dispatcher", "https://x", "--token-file", token, "--config", missing}, 1, "config"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(tc.args, &stdout, &stderr); code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%s: code %d, %s", name, code, stderr.String())
		}
	}
}

// Not parallel: it sets environment variables.
func TestWorkerCheckPrintsWhatIsHeldBack(t *testing.T) {
	dir := t.TempDir()
	token, config := filepath.Join(dir, "token"), filepath.Join(dir, "worker.yaml")
	if err := os.WriteFile(token, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	yaml := "slots: 1\nrepositories: /clones/{owner}/{repo}\ndispatcher_fingerprint: sha256:" + strings.Repeat("0", 64) +
		"\nharnesses:\n  - harness: claude\n    accounts: [personal]\ninherit: [NAMED_ONE]\n"
	if err := os.WriteFile(config, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	// gh of the tests: no login, so nothing is asked of GitHub.
	fake := newGhFake(t)
	t.Setenv("PATH", fake.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "token-value")
	t.Setenv("OTHER_ONE", "other-value")
	t.Setenv("NAMED_ONE", "named-value")
	var stdout, stderr bytes.Buffer
	code := run([]string{"worker", "--check", "--dispatcher", "https://x", "--token-file", token, "--config", config}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code %d, %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Held back from sessions:\n", "\n  OTHER_ONE\n", "\n  GH_TOKEN\n", "login stored on this machine, or the name in inherit"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	for _, not := range []string{"NAMED_ONE", "  PATH\n", "-value"} {
		if strings.Contains(out+stderr.String(), not) {
			t.Errorf("%q in:\n%s", not, out)
		}
	}
}

// Without --strict the status of --check says nothing of the preconditions, so
// an exchange, which runs it, is not held back.
// Not parallel: it sets environment variables.
func TestWorkerCheckPreconditionsAndStrict(t *testing.T) {
	dir := t.TempDir()
	token, config := filepath.Join(dir, "token"), filepath.Join(dir, "worker.yaml")
	clones := filepath.Join(dir, "clones")
	yaml := "slots: 1\nrepositories: " + clones + "/{owner}/{repo}\ndispatcher_fingerprint: sha256:" + strings.Repeat("0", 64) +
		"\nharnesses:\n  - harness: claude\n    accounts: [personal]\n"
	for path, content := range map[string]string{token: "abc", config: yaml} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gh := t.TempDir()
	if err := os.WriteFile(filepath.Join(gh, "gh"), []byte("#!/bin/sh\necho 'ghp_secret-of-gh HTTP 500' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", gh+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PARTITION_DATABASE_URL", "")
	t.Setenv("POSTGRES_PASSWORD", "")
	args := []string{"worker", "--check", "--dispatcher", "https://x", "--token-file", token, "--config", config}
	for _, tc := range []struct {
		more []string
		code int
	}{{nil, 0}, {[]string{"--strict"}, 1}} {
		var stdout, stderr bytes.Buffer
		if code := run(append(args, tc.more...), &stdout, &stderr); code != tc.code {
			t.Fatalf("%v: code %d, %s", tc.more, code, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{
			"Preconditions of fenced sessions:\n",
			"the login of gh is no owner or admin of the repositories: unknown (gh could not read from GitHub)",
			"a ready mark of that login does not count: unknown (gh could not read from GitHub)",
			"the dispatcher is out of reach of a session: unknown (no --dispatcher-dir names the directory of the dispatcher)",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: no %q in:\n%s", tc.more, want, out)
			}
		}
		if strings.Contains(out+stderr.String(), "ghp_secret") {
			t.Errorf("%v: what gh wrote is printed:\n%s", tc.more, out)
		}
	}
	// --strict is of --check.
	var stdout, stderr bytes.Buffer
	if code := run([]string{"worker", "--strict", "--dispatcher", "https://x", "--token-file", token, "--config", config}, &stdout, &stderr); code != 2 {
		t.Errorf("--strict alone: code %d, %s", code, stderr.String())
	}
}

func TestPreconditionsHoldOnlyWhenEveryResultIsYes(t *testing.T) {
	t.Parallel()
	yes := protocol.Precondition{Check: protocol.PreconditionLogin, Result: protocol.HoldsYes}
	for result, want := range map[string]bool{protocol.HoldsYes: true, protocol.HoldsNo: false, protocol.HoldsUnknown: false} {
		other := protocol.Precondition{Check: protocol.PreconditionDispatcher, Result: result}
		if got := printPreconditions(io.Discard, []protocol.Precondition{yes, other}); got != want {
			t.Errorf("%s: %v", result, got)
		}
	}
}
