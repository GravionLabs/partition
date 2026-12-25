package dispatcher

// Secret scanning alerts. With secret_scanning the alerts of a repository are
// read at most once an hour. No issue is written: when the set of the open
// alerts changes, one event records their numbers and how many of them are
// new. The notifier tells the owner of the new ones, and the state counts the
// open ones. The log holds numbers only, nothing of a secret.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// EventSecretScanningRead records that the secret scanning alerts of a
	// repository are about to be read. It is of no item.
	EventSecretScanningRead = "secret_scanning.read"
	// EventSecretScanningOpen records the open alerts of a repository after
	// they changed, and how many of them were not open before. It is of no
	// item.
	EventSecretScanningOpen = "secret_scanning.open"
)

// SecretScanningTracker reads secret scanning alerts. It writes nothing.
type SecretScanningTracker interface {
	SecretScanningAlerts(ctx context.Context, repo string) (events.SecretScanningAlerts, error)
}

type secretScanningRecord struct {
	Repo   string    `json:"repo"`
	At     time.Time `json:"at"`
	Alerts []int     `json:"alerts"`
	New    int       `json:"new"`
}

// readSecretScanning reads the secret scanning alerts that are due for a read.
func (r *Reactor) readSecretScanning(ctx context.Context) error {
	ctx, set := r.pin(ctx)
	if r.secrets == nil {
		return nil
	}
	var failed error
	for _, repo := range set.SecretScanningRepositories() {
		if !set.Accepting(repo) {
			continue
		}
		if err := r.readRepoSecretScanning(ctx, repo); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the secret scanning alerts of %s: %w", repo, err))
		}
	}
	return failed
}

// readRepoSecretScanning returns the errors of the store. A call to the
// tracker that fails is logged and made again with the next read.
func (r *Reactor) readRepoSecretScanning(ctx context.Context, repo string) error {
	now := r.now()
	// The keys of the reads are <repo>#0/<time>.
	latest, err := r.store.LatestPerSubject(ctx, store.SourceDispatcher, repo, EventSecretScanningRead)
	if err != nil {
		return err
	}
	if ev, ok := latest[0]; ok {
		var last secretScanningRecord
		if err := json.Unmarshal(ev.Payload, &last); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if now.Sub(last.At) < alertsEvery {
			return nil
		}
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	// Recorded before the read, so that a failure or a stop does not read
	// again before the hour is over.
	if err := r.recordAlerts(ctx, EventSecretScanningRead, repo+"#0/"+stamp,
		map[string]any{"repo": repo, "at": now.UTC()}); err != nil {
		return err
	}
	read, err := r.secrets.SecretScanningAlerts(ctx, repo)
	if err != nil {
		r.log.Warn("reading the secret scanning alerts failed", "repo", repo, "error", err)
		return ctx.Err()
	}
	if read.Missing != "" {
		if r.firstMissing("secret scanning " + repo) {
			r.log.Warn("secret scanning alerts are not read", "repo", repo, "missing", read.Missing)
		}
		return nil
	}
	held, err := openSecretAlerts(ctx, r.store, repo)
	if err != nil {
		return err
	}
	open := append([]int{}, read.Open...)
	slices.Sort(open)
	open = slices.Compact(open)
	if slices.Equal(open, held) {
		return nil
	}
	record := secretScanningRecord{Repo: repo, At: now.UTC(), Alerts: open}
	for _, n := range open {
		if !slices.Contains(held, n) {
			record.New++
		}
	}
	return r.recordAlerts(ctx, EventSecretScanningOpen, repo+"#0/open/"+stamp, record)
}

// openSecretAlerts are the numbers the last record of a repository names.
func openSecretAlerts(ctx context.Context, s *store.Store, repo string) ([]int, error) {
	latest, err := s.LatestPerSubject(ctx, store.SourceDispatcher, repo, EventSecretScanningOpen)
	if err != nil {
		return nil, err
	}
	ev, ok := latest[0]
	if !ok {
		return nil, nil
	}
	var record secretScanningRecord
	if err := json.Unmarshal(ev.Payload, &record); err != nil {
		return nil, fmt.Errorf("event %d: %w", ev.Position, err)
	}
	return record.Alerts, nil
}

// secretAlerts counts the open secret scanning alerts of the reader's
// repositories that have the setting on and are switched on.
func secretAlerts(ctx context.Context, s *store.Store, reader store.Reader, set ReadRepositories,
	users map[string]string) ([]protocol.ReadSecretAlerts, error) {
	accepted := set.Accepted()
	var out []protocol.ReadSecretAlerts
	for _, repo := range set.SecretScanningRepositories() {
		if !slices.Contains(accepted, repo) || (!reader.All && users[repo] != reader.User) {
			continue
		}
		open, err := openSecretAlerts(ctx, s, repo)
		if err != nil {
			return nil, err
		}
		if len(open) > 0 {
			out = append(out, protocol.ReadSecretAlerts{Repo: repo, Open: len(open)})
		}
	}
	return out, nil
}

// secretScanningPermission is the permission of the GitHub App that the
// setting needs.
const secretScanningPermission = "secret_scanning_alerts"

// SecretScanningRefusal says why the secret scanning alerts cannot be switched
// on for a repository, nil when the installation of the app may read them.
// installation is nil without a GitHub App.
func SecretScanningRefusal(ctx context.Context, repo string,
	installation func(context.Context, string) (github.Installation, error)) error {
	return permissionRefusal(ctx, repo,
		"secret scanning alerts need the permission Secret scanning alerts: read of the GitHub App",
		secretScanningPermission, installation)
}
