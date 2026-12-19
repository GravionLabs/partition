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
