// Package config reads the settings of the dispatcher that come from files:
// partition.yaml, the webhook secret and the GitHub App with its private key.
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

// DefaultRequestTimeout bounds a request when request_timeout is not set.
const DefaultRequestTimeout = 30 * time.Second

// DefaultReconcile is the interval of the reconciling reader.
const DefaultReconcile = 5 * time.Minute

// DefaultDeliveriesEvery is the interval of the read of the delivery log.
const DefaultDeliveriesEvery = 10 * time.Second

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
	// AppID and AppKeyFile are the id of the GitHub App and the file with its
	// private key, mode 0600.
	AppID      string `yaml:"app_id"`
	AppKeyFile string `yaml:"app_key_file"`
	// AppConfig is a JSON file shared with another tool that names the app
	// instead, {"app": {"appId": ..., "keyFile": ...}}; it excludes AppID and
	// AppKeyFile.
	AppConfig string `yaml:"app_config"`
	// SessionAppID and SessionAppKeyFile are the id of the session app, the
	// second GitHub App whose tokens the sessions get (ADR 0015), and the file
	// with its private key, mode 0600. Both or neither.
	SessionAppID      string `yaml:"session_app_id"`
	SessionAppKeyFile string `yaml:"session_app_key_file"`
	// WebhookSecretFile holds the webhook secret, mode 0600. Without it the
	// dispatcher runs reader-only and serves no webhook endpoint.
	WebhookSecretFile string `yaml:"webhook_secret_file"`
	// Ingress is how changes arrive beside the rounds of the reader,
	// IngressReader or IngressDeliveries. Empty is as without the key:
	// webhooks with WebhookSecretFile, else the reader alone.
	Ingress string `yaml:"ingress"`
	// DeliveriesEvery is the interval of IngressDeliveries; zero is
	// DefaultDeliveriesEvery.
	DeliveriesEvery Duration `yaml:"deliveries_every"`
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

// NeedsRefinementLabel says that an issue is not ready to be built. It is a
// default skip label, and may be a refine label all the same.
const NeedsRefinementLabel = "needs-refinement"

// Labels say which issues of a repository are work for partition.
type Labels struct {
	// Previous is the old name of Accept that counts as well, empty without one.
	Previous string
	// Accept is the label an accepted issue has.
	Accept string
	// Skip are the labels an accepted issue has none of.
	Skip []string
}

// DefaultLabels are the labels when partition.yaml names none.
func DefaultLabels() Labels {
	return Labels{Accept: DefaultAcceptLabel, Skip: []string{"interactive", "needs-decision", NeedsRefinementLabel}}
}

// The values of github.reader.
const (
	ReaderREST  = "rest"
	ReaderPinax = "pinax"
)

// The values of github.ingress.
const (
	IngressReader     = "reader"
	IngressDeliveries = "deliveries"
)

var repository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// ValidRepository reports whether repo is owner/name, as a repository of the
// configuration must be.
func ValidRepository(repo string) bool { return validRepository(repo) }

// validRepository reports whether repo is owner/name.
func validRepository(repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return repository.MatchString(repo) && owner != "." && owner != ".." && name != "." && name != ".."
}

// readPrivate reads a file that only its owner may read; what names it in an
// error. No error repeats the content.
func readPrivate(what, path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("config: %s: %w", what, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("config: %s %s has mode %04o, want 0600", what, path, info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: %s: %w", what, err)
	}
	return data, nil
}

// ReadSecret reads the webhook secret. A file others can read is refused, so
// is an empty one. No error repeats the content.
func ReadSecret(path string) ([]byte, error) {
	data, err := readPrivate("webhook secret", path)
	if err != nil {
		return nil, err
	}
	secret := bytes.TrimRight(data, "\r\n")
	if len(secret) == 0 {
		return nil, fmt.Errorf("config: webhook secret %s is empty", path)
	}
	return secret, nil
}

// The variables that name the GitHub App; they come before partition.yaml.
const (
	EnvAppID      = "PARTITION_GITHUB_APP_ID"
	EnvAppKeyFile = "PARTITION_GITHUB_APP_KEY_FILE"
)

// App is the GitHub App the dispatcher reads with.
type App struct {
	ID      string
	KeyFile string
	// KeySource is the key or variable that names KeyFile, for errors.
	KeySource string
}

// ReadKey reads the private key of the app. A file others can read is refused.
// No error repeats the content.
func (a App) ReadKey() ([]byte, error) {
	return readPrivate("GitHub App key", a.KeyFile)
}

// LoadApp finds the app of a github section: each of PARTITION_GITHUB_APP_ID
// and PARTITION_GITHUB_APP_KEY_FILE comes first, else app_id and app_key_file,
// or "app" of the file of app_config. A leading ~/ of the key file is the home
// directory. There is no default: without an id and a key file it fails.
func LoadApp(getenv func(string) string, home string, c GitHub) (App, error) {
	app := App{ID: getenv(EnvAppID), KeyFile: getenv(EnvAppKeyFile), KeySource: EnvAppKeyFile}
	if app.ID == "" || app.KeyFile == "" {
		id, keyFile, source := c.AppID, c.AppKeyFile, "github.app_key_file"
		if c.AppConfig != "" {
			var err error
			if id, keyFile, err = readAppConfig(c.AppConfig); err != nil {
				return App{}, err
			}
			source = "github.app_config"
		}
		if app.ID == "" {
			app.ID = id
		}
		if app.KeyFile == "" {
			app.KeyFile, app.KeySource = keyFile, source
		}
	}
	if app.ID == "" || app.KeyFile == "" {
		return App{}, fmt.Errorf("config: no GitHub App: set github.app_id and github.app_key_file in partition.yaml, "+
			"or %s and %s, or github.app_config", EnvAppID, EnvAppKeyFile)
	}
	if err := app.resolveKeyFile(home); err != nil {
		return App{}, err
	}
	return app, nil
}

// resolveKeyFile refuses a key in place of its path and resolves a leading ~/.
func (a *App) resolveKeyFile(home string) error {
	// A key pasted in place of its path must not appear in the error of a file
	// that does not exist.
	if strings.Contains(a.KeyFile, "-----BEGIN") || strings.ContainsAny(a.KeyFile, "\r\n") {
		return fmt.Errorf("config: %s: holds a key, not the path of the key file", a.KeySource)
	}
	if rest, ok := strings.CutPrefix(a.KeyFile, "~/"); ok {
		a.KeyFile = filepath.Join(home, rest)
	}
	return nil
}

// LoadSessionApp finds the session app of a github section; nil without one.
func LoadSessionApp(home string, c GitHub) (*App, error) {
	if c.SessionAppID == "" && c.SessionAppKeyFile == "" {
		return nil, nil
	}
	if c.SessionAppID == "" || c.SessionAppKeyFile == "" {
		return nil, fmt.Errorf("config: github.session_app_id and github.session_app_key_file: set both or neither")
	}
	app := &App{ID: c.SessionAppID, KeyFile: c.SessionAppKeyFile, KeySource: "github.session_app_key_file"}
	if err := app.resolveKeyFile(home); err != nil {
		return nil, err
	}
	return app, nil
}

// readAppConfig reads "app" of a file shared with another tool.
func readAppConfig(path string) (id, keyFile string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", fmt.Errorf("config: github.app_config: %w", err)
	}
	var settings struct {
		App struct {
			AppID   json.RawMessage `json:"appId"`
			KeyFile string          `json:"keyFile"`
		} `json:"app"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return "", "", fmt.Errorf("config: github.app_config: %s: %w", path, err)
	}
	// The app id is a string or a number.
	id = strings.Trim(string(settings.App.AppID), `"`)
	if id == "null" {
		id = ""
	}
	return id, settings.App.KeyFile, nil
}
