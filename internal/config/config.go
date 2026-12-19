// Package config reads the settings of the dispatcher that come from files:
// the GitHub section of the dispatcher configuration, the webhook secret and
// the GitHub App of the machine configuration of the deliver loop.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// DefaultReconcile is the interval of the reconciling reader.
const DefaultReconcile = 5 * time.Minute

// Duration is a time.Duration written as a Go duration string, "30s".
type Duration time.Duration

// UnmarshalJSON reads a duration string.
func (d *Duration) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return errors.New(`a duration is a string such as "30s"`)
	}
	v, err := time.ParseDuration(text)
	if err != nil {
		return err
	}
	if v <= 0 {
		return fmt.Errorf("duration %q is not positive", text)
	}
	*d = Duration(v)
	return nil
}

// GitHub is the "github" section of the dispatcher configuration.
type GitHub struct {
	// Repositories are the repositories (owner/name) read for work.
	Repositories []string `json:"repositories"`
	// WebhookSecretFile holds the webhook secret, mode 0600. Without it the
	// dispatcher runs reader-only and serves no webhook endpoint.
	WebhookSecretFile string `json:"webhook_secret_file"`
	// Reconcile is the interval of the reader; zero is DefaultReconcile.
	Reconcile Duration `json:"reconcile"`
}

var repository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// Validate checks the repository list.
func (g GitHub) Validate() error {
	if len(g.Repositories) == 0 {
		return errors.New("config: github.repositories names no repository")
	}
	seen := map[string]bool{}
	for _, repo := range g.Repositories {
		owner, name, _ := strings.Cut(repo, "/")
		if !repository.MatchString(repo) || owner == "." || owner == ".." || name == "." || name == ".." {
			return fmt.Errorf("config: %q is not a repository (owner/name)", repo)
		}
		if seen[strings.ToLower(repo)] {
			return fmt.Errorf("config: repository %q is listed twice", repo)
		}
		seen[strings.ToLower(repo)] = true
	}
	return nil
}

// ReadSecret reads the webhook secret. A file others can read is refused, so
// is an empty one. No error repeats the content.
func ReadSecret(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("config: webhook secret: %w", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("config: webhook secret %s has mode %04o, want 0600", path, info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: webhook secret: %w", err)
	}
	secret := bytes.TrimRight(data, "\r\n")
	if len(secret) == 0 {
		return nil, fmt.Errorf("config: webhook secret %s is empty", path)
	}
	return secret, nil
}

// App is the GitHub App the dispatcher reads with.
type App struct {
	ID      string
	KeyFile string
}

// LoadApp finds the app as the deliver loop does: DELIVER_APP_ID and
// DELIVER_APP_KEY_FILE first, else "app" of gravionlabs/deliver.json below
// XDG_CONFIG_HOME or ~/.config. A leading ~/ of the key file is the home
// directory. A key command of the loop is not supported.
func LoadApp(getenv func(string) string, home string) (App, error) {
	app := App{ID: getenv("DELIVER_APP_ID"), KeyFile: getenv("DELIVER_APP_KEY_FILE")}
	source := "DELIVER_APP_ID"
	if app.ID == "" {
		dir := getenv("XDG_CONFIG_HOME")
		if dir == "" {
			dir = filepath.Join(home, ".config")
		}
		source = filepath.Join(dir, "gravionlabs", "deliver.json")
		data, err := os.ReadFile(source)
		if err != nil {
			return App{}, fmt.Errorf("config: GitHub App: %w", err)
		}
		var file struct {
			App struct {
				AppID   json.RawMessage `json:"appId"`
				KeyFile string          `json:"keyFile"`
			} `json:"app"`
		}
		if err := json.Unmarshal(data, &file); err != nil {
			return App{}, fmt.Errorf("config: %s: %w", source, err)
		}
		// The app id is a string or a number.
		app = App{ID: strings.Trim(string(file.App.AppID), `"`), KeyFile: file.App.KeyFile}
		if app.ID == "null" {
			app.ID = ""
		}
	}
	if app.ID == "" || app.KeyFile == "" {
		return App{}, fmt.Errorf("config: GitHub App: %s names no app id and key file", source)
	}
	if rest, ok := strings.CutPrefix(app.KeyFile, "~/"); ok {
		app.KeyFile = filepath.Join(home, rest)
	}
	return app, nil
}
