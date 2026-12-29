package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

// Not parallel: it sets environment variables.
func TestLoadGitHubWithASessionApp(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	write := func(mode os.FileMode) string {
		path := filepath.Join(t.TempDir(), "key.pem")
		if err := os.WriteFile(path, data, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	t.Setenv(config.EnvAppID, "")
	t.Setenv(config.EnvAppKeyFile, "")
	section := config.GitHub{AppID: "1", AppKeyFile: write(0o600)}
	logger := slog.New(slog.DiscardHandler)

	gh, err := loadGitHub(section, logger)
	if err != nil || gh.sessions != nil || sessionTokens(gh) != nil {
		t.Fatalf("without a session app: %v", err)
	}
	section.SessionAppID, section.SessionAppKeyFile = "2", write(0o600)
	if gh, err = loadGitHub(section, logger); err != nil || sessionTokens(gh) == nil {
		t.Fatalf("with one: %v", err)
	}
	for want, change := range map[string]func(*config.GitHub){
		"mode 0644":           func(c *config.GitHub) { c.SessionAppKeyFile = write(0o644) },
		"an app of their own": func(c *config.GitHub) { c.SessionAppID = "1" },
	} {
		broken := section
		change(&broken)
		if _, err := loadGitHub(broken, logger); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
