package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkerCommandRefuses(t *testing.T) {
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
