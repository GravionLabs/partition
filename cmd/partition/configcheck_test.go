package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file with a prompt passes, and the check names where the text goes.
// Not parallel: it sets environment variables.
func TestConfigCheckWarnsOfThePromptKeys(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "partition.yaml")
	for name, text := range map[string]string{
		"own.md": "Own.",
		"partition.yaml": "flows:\n  standard:\n    flow: default\n    roles:\n      review: {prompt: own.md}\n" +
			"routes:\n  - policy: standard\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"config", "check", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "flows.standard.roles.review.prompt still works") || !strings.Contains(got, "web app") {
		t.Errorf("stderr %q", got)
	}
}

// The dispatcher warns of the key at its start and serves all the same.
func TestDispatcherWarnsOfThePromptKeys(t *testing.T) {
	t.Parallel()
	prompt := filepath.Join(t.TempDir(), "own.md")
	if err := os.WriteFile(prompt, []byte("Own."), 0o600); err != nil {
		t.Fatal(err)
	}
	d := startDispatcher(t, "tasks: {acceptance: {prompt: "+prompt+"}}\n")
	d.serves(1)
	d.says("level=WARN", "tasks.acceptance.prompt still works", "in the web app")
	d.stop()
}
