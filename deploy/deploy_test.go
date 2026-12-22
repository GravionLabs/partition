// Package deploy holds no code; its tests check the compose files of the
// database and the log viewer against the rules of AGENTS.md.
package deploy

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestComposeRunsPostgresByHandOnLoopback(t *testing.T) {
	raw, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	compose := string(raw)
	for _, want := range []string{
		"image: postgres:18",
		`restart: "no"`,
		`"127.0.0.1:5432:5432"`,
		"POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?",
		"partition-data:/var/lib/postgresql",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose.yaml lacks %q", want)
		}
	}
	for _, line := range strings.Split(compose, "\n") {
		if strings.Contains(line, "restart:") && !strings.Contains(line, `restart: "no"`) {
			t.Errorf("restart policy: %s", strings.TrimSpace(line))
		}
	}
}

func TestTheEnvFileIsNotCommitted(t *testing.T) {
	example, err := os.ReadFile(".env.example")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(example), "POSTGRES_PASSWORD=\n") {
		t.Errorf(".env.example should name POSTGRES_PASSWORD without a value:\n%s", example)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	if err := exec.Command("git", "check-ignore", "--quiet", ".env").Run(); err != nil {
		t.Errorf("deploy/.env is not ignored by git: %v", err)
	}
	if err := exec.Command("git", "check-ignore", "--quiet", ".env.example").Run(); err == nil {
		t.Error("deploy/.env.example is ignored by git")
	}
}
