package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"go.yaml.in/yaml/v4"
)

// File is partition.yaml, the configuration of partition dispatch --config.
// Secrets never go into it; the database URL stays in PARTITION_DATABASE_URL.
type File struct {
	// RequestTimeout bounds every request; zero is the default of the
	// dispatcher.
	RequestTimeout Duration `yaml:"request_timeout"`
	// GitHub makes GitHub an event source of Repos; nil leaves it out.
	GitHub *GitHub `yaml:"github"`
	// Web is needed by --web-listen; nil leaves the web app out.
	Web *Web `yaml:"web"`
	// Notify sends messages to the owner; nil sends none.
	Notify *Notify `yaml:"notify"`
	// Backup is how the database is backed up: by partition db backup and by
	// the dispatcher, once a day at the time of the setting backup and before it migrates in an
	// exchange; without it the dispatcher does not migrate by itself.
	Backup *Backup `yaml:"backup"`
	// Update says how partition may be updated; nil has the defaults.
	Update *Update `yaml:"update"`
	// DailyCostLimit is a moved key: the limit is in the store (ADR 0010). Only
	// LoadMoved returns a file that has it.
	DailyCostLimit *DailyCostLimit `yaml:"daily_cost_limit"`
	// Workers is a moved key: the schedules are in the store (ADR 0010). Only
	// LoadMoved returns a file that has it.
	Workers []Worker `yaml:"workers"`
	// Repos is a moved key: the repositories are in the store (ADR 0010). A
	// file that LoadMoved returns has those of the key, one of WithStored those
	// of the store.
	Repos []Repo `yaml:"repos"`
	// Repositories is the section per repository of the file, by owner/name:
	// what stays in the file of a repository that the store holds.
	PerRepo map[string]RepoFile `yaml:"repositories"`
	// Flows are the named policies.
	Flows map[string]FlowSpec `yaml:"flows"`
	// Tasks sets the sessions of a kind of task; a kind without an entry has
	// the built-in defaults.
	Tasks map[string]TaskSpec `yaml:"tasks"`
	// Routes say which named policy applies to a repository.
	Routes []Route `yaml:"routes"`

	path  string
	moved []string
	// accept and skip are the labels of the instance; stored says that they and
	// Repos are those of the store.
	accept   *string
	skip     []string
	stored   bool
	policies map[string]resolved
	// limits are those of the store, by policy, taskLimits by kind of task;
	// WithStored sets them.
	limits     map[string]protocol.FlowLimits
	taskLimits map[string]protocol.TaskLimits
	// tasks holds the policy per kind of task, without user and base.
	tasks map[string]flow.Policy
}

// Update is update of partition.yaml.
type Update struct {
	// Web allows an admin to start the update of partition in the web app, the
	// dispatcher with it. Whoever can edit the file decides that.
	Web bool `yaml:"web"`
	// Auto has the dispatcher start that update by itself when there is a
	// newer release. It does not need Web.
	Auto bool `yaml:"auto"`
}

// Backup is backup of partition.yaml. Only Command stays there: WarnAfter, At
// and TimeZone are moved keys, which only a file of LoadMoved has.
type Backup struct {
	// Command is run by /bin/sh in the directory of partition.yaml.
	Command string `yaml:"command"`
	// WarnAfter is the age of the last good backup above which the state
	// warns; zero warns never.
	WarnAfter Duration `yaml:"warn_after"`
	// At is the time of day, HH:MM of TimeZone, at which the dispatcher runs
	// Command once a day; empty starts none.
	At string `yaml:"at"`
	// TimeZone is the IANA name of the zone of At.
	TimeZone string `yaml:"time_zone"`
}

func (b *Backup) check() error {
	if strings.TrimSpace(b.Command) == "" {
		return errors.New("backup.command: is required")
	}
	return CheckBackupTimes(protocol.BackupTimes{At: b.At, TimeZone: b.TimeZone})
}

// Dir is the directory of the file.
func (f *File) Dir() string { return filepath.Dir(f.path) }

// DailyCostLimit is a limit for the cost of a day, as daily_cost_limit of a
// partition.yaml had it.
type DailyCostLimit struct {
	// USD is the cost of a day at which no new session starts.
	USD float64 `yaml:"usd"`
	// TimeZone is the IANA name of the zone of the day; empty is UTC.
	TimeZone string `yaml:"time_zone"`
	// Location is that of TimeZone; Load sets it.
	Location *time.Location `yaml:"-"`
}

// Check refuses a limit that is not one and sets Location.
func (l *DailyCostLimit) Check() error {
	if !(l.USD > 0) || math.IsInf(l.USD, 1) {
		return errors.New("daily_cost_limit.usd: is required and a positive amount")
	}
	// Local would make the day depend on the machine.
	if l.TimeZone == "Local" {
		return errors.New("daily_cost_limit.time_zone: name a time zone such as Europe/Berlin, not Local")
	}
	location, err := time.LoadLocation(l.TimeZone)
	if err != nil {
		return fmt.Errorf("daily_cost_limit.time_zone: %w", err)
	}
	l.Location = location
	return nil
}

// movedKeys are the keys of partition.yaml whose settings are in the store.
var movedKeys = []string{
	"daily_cost_limit", "workers", "repos", "github.accept_label", "github.skip_labels",
	"backup.at", "backup.time_zone", "backup.warn_after",
}

// KeysOfTheStore are the keys a partition.yaml is refused with, because their
// settings are in the store.
func KeysOfTheStore() []string { return slices.Clone(movedKeys) }

// MovedKeys are the keys the file has although their settings are in the store.
func (f *File) MovedKeys() []string { return f.moved }

// Load reads and checks partition.yaml as LoadMoved does, and refuses a file
// that has a moved key.
func Load(path string, flows *flow.Registry) (*File, error) {
	f, err := LoadMoved(path, flows)
	if err != nil {
		return nil, err
	}
	if len(f.moved) != 0 {
		keys := strings.Join(f.moved, ", ")
		return nil, fmt.Errorf("config %s: %s: is kept in the store now (ADR 0010, ADR 0018): run `partition config import %s --by <user>`, "+
			"then delete %s from the file", path, keys, path, keys)
	}
	return f, nil
}

// LoadMoved reads and checks partition.yaml, also one with moved keys, for
// their import: every flow, role, gate and prompt file
// it names must exist. The users it names are checked by CheckUsers. An error
// names the file, the key and the reason.
func LoadMoved(path string, flows *flow.Registry) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	// Before the decoder, which would call them unknown fields.
	if keys := removedKeys(data); len(keys) != 0 {
		return nil, fmt.Errorf("config %s: %s: partition no longer has this; delete it from the file (docs/updating.md, \"Removed keys\")",
			path, strings.Join(keys, ", "))
	}
	f := &File{path: path, policies: map[string]resolved{}, tasks: map[string]flow.Policy{}}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("config %s: more than one YAML document", path)
	}
	// A key without a value is there too.
	var keys map[string]yaml.Node
	if err := yaml.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	for _, key := range movedKeys {
		section, name, nested := strings.Cut(key, ".")
		node, ok := keys[section]
		if ok && nested {
			var inner map[string]yaml.Node
			if err := node.Decode(&inner); err != nil {
				return nil, fmt.Errorf("config %s: %s: %w", path, section, err)
			}
			_, ok = inner[name]
		}
		if ok {
			f.moved = append(f.moved, key)
		}
	}
	if node, ok := keys["flows"]; ok {
		limits, err := movedFlowKeys(node)
		if err != nil {
			return nil, fmt.Errorf("config %s: %w", path, err)
		}
		f.moved = append(f.moved, limits...)
	}
	if node, ok := keys["tasks"]; ok {
		limits, err := movedTaskKeys(node)
		if err != nil {
			return nil, fmt.Errorf("config %s: %w", path, err)
		}
		f.moved = append(f.moved, limits...)
	}
	if f.GitHub != nil {
		f.accept, f.skip = f.GitHub.AcceptLabel, f.GitHub.SkipLabels
	}
	if err := f.check(flows); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return f, nil
}

func (f *File) check(flows *flow.Registry) error {
	if _, err := f.checkRepos(); err != nil {
		return err
	}
	if err := f.checkPerRepo(); err != nil {
		return err
	}
	if len(f.Flows) == 0 {
		return errors.New("flows: names no policy")
	}
	for _, name := range slices.Sorted(maps.Keys(f.Flows)) {
		r, err := f.resolve("flows."+name, f.Flows[name], flows)
		if err != nil {
			return err
		}
		f.policies[name] = r
	}
	if err := f.checkTasks(flows); err != nil {
		return err
	}
	hasDefault := false
	for i, route := range f.Routes {
		key := fmt.Sprintf("routes[%d]", i)
		if route.Repo == "" {
			if route.Label == "" {
				hasDefault = true
			}
		} else if !validRepository(route.Repo) {
			return fmt.Errorf("%s.repo: %q is not a repository (owner/name)", key, route.Repo)
		}
		if _, ok := f.Flows[route.Policy]; !ok {
			return fmt.Errorf("%s.policy: no entry %q in flows", key, route.Policy)
		}
	}
	if !hasDefault {
		return errors.New("routes: a default, a route without repo or label, is required")
	}
	if f.Backup != nil {
		if err := f.Backup.check(); err != nil {
			return err
		}
	}
	if f.DailyCostLimit != nil {
		if err := f.DailyCostLimit.Check(); err != nil {
			return err
		}
	}
	if err := f.checkWorkers(); err != nil {
		return err
	}
	if f.Web != nil {
		if err := f.Web.check(f.path); err != nil {
			return err
		}
	}
	if f.Notify != nil {
		if f.Notify.URLFile == "" {
			return errors.New("notify.url_file: is required")
		}
		f.Notify.URLFile = expandHome(f.Notify.URLFile, f.path)
	}
	if f.GitHub != nil {
		switch f.GitHub.Reader {
		case "":
			f.GitHub.Reader = ReaderREST
		case ReaderREST, ReaderPinax:
		default:
			return fmt.Errorf("github.reader: %q is not %s or %s", f.GitHub.Reader, ReaderREST, ReaderPinax)
		}
		if err := f.GitHub.checkIngress(); err != nil {
			return err
		}
		if f.GitHub.AppConfig != "" && (f.GitHub.AppID != "" || f.GitHub.AppKeyFile != "") {
			return errors.New("github.app_config: is not allowed together with github.app_id or github.app_key_file")
		}
		f.GitHub.AppConfig = expandHome(f.GitHub.AppConfig, f.path)
		f.GitHub.AppKeyFile = expandHome(f.GitHub.AppKeyFile, f.path)
		if (f.GitHub.SessionAppID == "") != (f.GitHub.SessionAppKeyFile == "") {
			return errors.New("github.session_app_id and github.session_app_key_file: set both or neither")
		}
		f.GitHub.SessionAppKeyFile = expandHome(f.GitHub.SessionAppKeyFile, f.path)
		f.GitHub.WebhookSecretFile = expandHome(f.GitHub.WebhookSecretFile, f.path)
	}
	return nil
}

// checkIngress checks how changes of GitHub arrive.
func (g *GitHub) checkIngress() error {
	switch g.Ingress {
	case "", IngressReader, IngressDeliveries:
	default:
		return fmt.Errorf("github.ingress: %q is not %s or %s", g.Ingress, IngressReader, IngressDeliveries)
	}
	if g.Ingress != "" && g.WebhookSecretFile != "" {
		return errors.New("github.ingress: is not allowed together with github.webhook_secret_file")
	}
	if g.DeliveriesEvery != 0 && g.Ingress != IngressDeliveries {
		return fmt.Errorf("github.deliveries_every: needs github.ingress: %s", IngressDeliveries)
	}
	return nil
}

// abs is a path of the file, relative to its directory.
func (f *File) abs(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(f.path), path)
}

// expandHome resolves a path of the file: a leading ~/ is the home directory,
// another relative path is below the directory of the file. Empty stays empty.
func expandHome(path, file string) string {
	// A value of several lines is no path; it stays as written for its check.
	if path == "" || strings.Contains(path, "\n") || strings.HasPrefix(path, "-----BEGIN") {
		return path
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return (&File{path: file}).abs(path)
}

// CheckUsers checks that the user of every repository exists.
func (f *File) CheckUsers(ctx context.Context, exists func(context.Context, string) (bool, error)) error {
	for i, r := range f.Repos {
		key := fmt.Sprintf("config %s: repos[%d].user", f.path, i)
		if f.stored {
			key = "repository " + r.Repo + ": user"
		}
		ok, err := exists(ctx, r.User)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		if !ok {
			return fmt.Errorf("%s: there is no user %q; add it with partition user create", key, r.User)
		}
	}
	return nil
}
