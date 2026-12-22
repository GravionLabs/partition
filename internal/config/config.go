// Package config reads the settings of the dispatcher that come from files:
// partition.yaml, the webhook secret and the GitHub App of the machine
// configuration of the deliver loop.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// DefaultReconcile is the interval of the reconciling reader.
const DefaultReconcile = 5 * time.Minute

// Duration is a time.Duration written as a Go duration string, "30s".
type Duration time.Duration

// UnmarshalYAML reads a duration string.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	v, err := time.ParseDuration(node.Value)
	if err != nil {
		return fmt.Errorf("line %d: a duration is a string such as 30s: %w", node.Line, err)
	}
	if v <= 0 {
		return fmt.Errorf("line %d: duration %q is not positive", node.Line, node.Value)
	}
	*d = Duration(v)
	return nil
}

// GitHub is the github section of partition.yaml.
type GitHub struct {
	// AppConfig is the file with the "app" of the GitHub App; empty is
	// gravionlabs/deliver.json of the machine.
	AppConfig string `yaml:"app_config"`
	// WebhookSecretFile holds the webhook secret, mode 0600. Without it the
	// dispatcher runs reader-only and serves no webhook endpoint.
	WebhookSecretFile string `yaml:"webhook_secret_file"`
	// Reconcile is the interval of the reader; zero is DefaultReconcile.
	Reconcile Duration `yaml:"reconcile"`
	// Reader is where the reconciling reader takes its candidate issues from,
	// ReaderREST or ReaderPinax; Load sets ReaderREST when it is empty.
	Reader string `yaml:"reader"`
	// AcceptLabel is the label that makes an issue work for partition; nil is
	// DefaultAcceptLabel.
	AcceptLabel *string `yaml:"accept_label"`
	// SkipLabels keep an issue from being accepted; nil is DefaultSkipLabels,
	// an empty list names none.
	SkipLabels []string `yaml:"skip_labels"`
}

// DefaultAcceptLabel is the accept label when partition.yaml names none.
const DefaultAcceptLabel = "ready"

// Labels say which issues of a repository are work for partition.
type Labels struct {
	// Accept is the label an accepted issue has.
	Accept string
	// Skip are the labels an accepted issue has none of.
	Skip []string
}

// DefaultLabels are the labels when partition.yaml names none.
func DefaultLabels() Labels {
	return Labels{Accept: DefaultAcceptLabel, Skip: []string{"interactive", "needs-decision"}}
}

// The values of github.reader.
const (
	ReaderREST  = "rest"
	ReaderPinax = "pinax"
)

var repository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// validRepository reports whether repo is owner/name.
func validRepository(repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return repository.MatchString(repo) && owner != "." && owner != ".." && name != "." && name != ".."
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
// DELIVER_APP_KEY_FILE first, else "app" of file, else of
// gravionlabs/deliver.json below XDG_CONFIG_HOME or ~/.config. A leading ~/ of the key file is the home
// directory. A key command of the loop is not supported.
func LoadApp(getenv func(string) string, home, file string) (App, error) {
	app := App{ID: getenv("DELIVER_APP_ID"), KeyFile: getenv("DELIVER_APP_KEY_FILE")}
	source := "DELIVER_APP_ID"
	if app.ID == "" {
		source = file
		if source == "" {
			dir := getenv("XDG_CONFIG_HOME")
			if dir == "" {
				dir = filepath.Join(home, ".config")
			}
			source = filepath.Join(dir, "gravionlabs", "deliver.json")
		}
		data, err := os.ReadFile(source)
		if err != nil {
			return App{}, fmt.Errorf("config: GitHub App: %w", err)
		}
		var settings struct {
			App struct {
				AppID   json.RawMessage `json:"appId"`
				KeyFile string          `json:"keyFile"`
			} `json:"app"`
		}
		if err := json.Unmarshal(data, &settings); err != nil {
			return App{}, fmt.Errorf("config: %s: %w", source, err)
		}
		// The app id is a string or a number.
		app = App{ID: strings.Trim(string(settings.App.AppID), `"`), KeyFile: settings.App.KeyFile}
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
