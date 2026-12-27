// Package worker is the headless worker of the worker protocol
// (docs/protocol.md, docs/worker.md). It registers with its user's token,
// pulls jobs, runs each session with a coding agent in a git worktree, keeps the
// lease with heartbeats, reports the session's events and sends the result.
package worker

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"go.yaml.in/yaml/v3"
)

// Defaults of Config.
const (
	DefaultName        = "worker"
	DefaultWorktreeDir = ".worktrees"
	DefaultTimeLimit   = time.Hour
	DefaultGrace       = 10 * time.Minute
)

// Config is the file of partition worker --config. It holds no secret: the
// token has a file of its own.
type Config struct {
	// Name is sent with register; it is informational, name a machine by role.
	Name string `yaml:"name"`
	// Tags are matched against the needs:<tag> labels of an item.
	Tags []string `yaml:"tags"`
	// Slots is how many sessions run at once. The dispatcher may send another
	// value, as for every key up to WorktreeDir but MaxSlots and Root
	// (settings.go), and for the model and effort of a tier (tiersettings.go).
	Slots int `yaml:"slots"`
	// Shares divides the slots among repositories; without them any job fills
	// any slot.
	Shares []Share `yaml:"shares"`
	// Lend says whether a slot of a share may go to another repository while
	// its own has no job; nil is true. It needs Shares.
	Lend *bool `yaml:"lend"`
	// Repositories is where clones live, with {owner} and {repo}, for example
	// ~/Source/{owner}/{repo}.
	Repositories string `yaml:"repositories"`
	// WorktreeDir is the worktree directory inside a clone.
	WorktreeDir string `yaml:"worktree_dir"`
	// MaxSlots bounds the slots the dispatcher may send; nil sets no bound.
	MaxSlots *int `yaml:"max_slots"`
	// Root is the folder below which the paths of the dispatcher must lie;
	// without it each of them is refused.
	Root string `yaml:"root"`
	// Inherit names the variables a session takes over beyond the default
	// (environment.go). The dispatcher cannot send it.
	Inherit Inherit `yaml:"inherit"`
	// Harnesses are the coding agents of this machine.
	Harnesses []Harness `yaml:"harnesses"`
	// Fingerprint pins the certificate of the dispatcher, "sha256:<64 hex>".
	Fingerprint string `yaml:"dispatcher_fingerprint"`
	// TimeLimit stops a session that runs longer.
	TimeLimit Duration `yaml:"time_limit"`
	// Grace is how long running sessions may finish after SIGINT.
	Grace Duration `yaml:"grace"`
	// SessionLogs is on or off: whether the course of a session goes to the
	// log viewer, when the worker has one. Empty is on.
	SessionLogs string `yaml:"session_logs"`
	// SessionLogsExcept are repositories, owner/repo, whose sessions are not
	// sent.
	SessionLogsExcept []string `yaml:"session_logs_except"`

	// source is the file this came from, keys are those of the settings it
	// sets.
	source string
	keys   map[string]bool
}

// Share is how many slots are kept for one repository.
type Share = protocol.Share

// Harness is a coding agent with the one account it is logged in with.
type Harness struct {
	// Harness is a registered kind (codingAgents).
	Harness  string   `yaml:"harness"`
	Accounts []string `yaml:"accounts"`
	// Command is the binary; empty is the name of the harness.
	Command string `yaml:"command"`
	// Args are added to every session, for example the permission mode.
	Args []string `yaml:"args"`
	// Models are those the settings of the store may choose for a tier; without
	// them the store changes nothing for this harness.
	Models []string `yaml:"models"`
	// Tiers says which model, effort and arguments a tier of a job stands for.
	Tiers map[string]Tier `yaml:"tiers"`
}

// Tier is how a session of one tier runs.
type Tier struct {
	// Model is used when the job names none.
	Model string `yaml:"model"`
	// Effort is passed to the harness and reported with the usage; empty passes
	// nothing, and the settings of the harness on the machine decide.
	Effort string   `yaml:"effort"`
	Args   []string `yaml:"args"`
}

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

var fingerprintPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// LoadConfig reads and checks a worker configuration. An unknown field is
// refused, so a misspelled setting does not pass silently.
func LoadConfig(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	defer f.Close()
	var c Config
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	if err := c.complete(); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	// An exchange keeps the arguments, a relative one stays right.
	if c.source, err = filepath.Abs(path); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

// complete sets the defaults and checks the settings.
func (c *Config) complete() error {
	c.keys = map[string]bool{
		keySlots: c.Slots != 0, keyShares: c.Shares != nil, keyLend: c.Lend != nil,
		keyTimeLimit: c.TimeLimit != 0, keyGrace: c.Grace != 0,
		keyRepositories: c.Repositories != "", keyWorktreeDir: c.WorktreeDir != "",
	}
	if c.Name == "" {
		c.Name = DefaultName
	}
	if c.Tags == nil {
		c.Tags = []string{}
	}
	if c.WorktreeDir == "" {
		c.WorktreeDir = DefaultWorktreeDir
	}
	if c.TimeLimit == 0 {
		c.TimeLimit = Duration(DefaultTimeLimit)
	}
	if c.Grace == 0 {
		c.Grace = Duration(DefaultGrace)
	}
	if c.Slots < 1 {
		return errors.New("slots must be at least 1")
	}
	if c.MaxSlots != nil && *c.MaxSlots < 1 {
		return errors.New("max_slots must be at least 1")
	}
	if c.MaxSlots != nil && c.Slots > *c.MaxSlots {
		return errors.New("slots must not be above max_slots")
	}
	if err := c.checkShares(); err != nil {
		return err
	}
	if err := c.Inherit.check(); err != nil {
		return err
	}
	switch c.SessionLogs {
	case "", "on", "off":
	default:
		return fmt.Errorf("session_logs is %q, it must be on or off", c.SessionLogs)
	}
	for _, repo := range c.SessionLogsExcept {
		// A misspelled name would send what was to be left out.
		if !repoPattern.MatchString(repo) {
			return fmt.Errorf("session_logs_except: %q is not owner/repo", repo)
		}
	}
	if !filepath.IsLocal(c.WorktreeDir) {
		return errors.New("worktree_dir must be a path inside the clone")
	}
	for _, path := range []*string{&c.Repositories, &c.Root} {
		rest, ok := strings.CutPrefix(*path, "~/")
		if !ok {
			continue
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		*path = filepath.Join(home, rest)
	}
	if c.Root != "" && !filepath.IsAbs(c.Root) {
		return errors.New("root must be an absolute path or start with ~/")
	}
	if !filepath.IsAbs(c.Repositories) || !strings.Contains(c.Repositories, "{owner}") || !strings.Contains(c.Repositories, "{repo}") {
		return errors.New("repositories must be an absolute path or start with ~/ and name {owner} and {repo}")
	}
	if !fingerprintPattern.MatchString(c.Fingerprint) {
		return errors.New("dispatcher_fingerprint must be sha256: and 64 lowercase hex digits")
	}
	return c.checkHarnesses()
}

// checkHarnesses checks the coding agents and sets their commands.
func (c *Config) checkHarnesses() error {
	if len(c.Harnesses) == 0 {
		return errors.New("at least one harness is required")
	}
	seen := map[string]bool{}
	for i := range c.Harnesses {
		h := &c.Harnesses[i]
		agent, ok := codingAgents[h.Harness]
		if !ok {
			known := strings.Join(slices.Sorted(maps.Keys(codingAgents)), ", ")
			return fmt.Errorf("harness %q is not a registered kind, known: %s", h.Harness, known)
		}
		if seen[h.Harness] {
			return fmt.Errorf("harness %q is listed twice", h.Harness)
		}
		seen[h.Harness] = true
		// A job names no account, so a second one could not be chosen.
		if len(h.Accounts) != 1 || h.Accounts[0] == "" {
			return fmt.Errorf("harness %q needs exactly one account", h.Harness)
		}
		if h.Command == "" {
			h.Command = h.Harness
		}
		for _, model := range h.Models {
			if !config.CheckName(model, config.MaxModelLength) {
				return fmt.Errorf("harness %q: models holds %q, which is no name of a model", h.Harness, model)
			}
		}
		if len(h.Models) > maxAllowedModels {
			return fmt.Errorf("harness %q: models holds more than %d", h.Harness, maxAllowedModels)
		}
		if err := agent.check(*h); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) checkShares() error {
	if c.Lend != nil && len(c.Shares) == 0 {
		return errors.New("lend needs shares")
	}
	return config.CheckShares(c.Shares, &c.Slots)
}

// ReadToken reads the worker token. The file must have mode 0600.
func ReadToken(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		return "", fmt.Errorf("token file %s has mode %04o, it must have 0600", path, mode)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", fmt.Errorf("token file %s does not hold one token", path)
	}
	return token, nil
}
