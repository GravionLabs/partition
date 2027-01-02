package dispatcher

// The issue of dependency alerts. With dependency_issues the alerts of a
// repository are read at most once an hour, and those that stayed open get one
// issue, which a person releases. The log says when the alerts were read and
// which of them an issue names; the tracker itself says what its issues hold,
// so a stop between a write and its record writes nothing twice.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// alertsEvery is the least time between two reads of the alerts of a
	// repository.
	alertsEvery = time.Hour
	// alertDue is how long an alert is left to the update bot.
	alertDue = 7 * 24 * time.Hour
)

// DependencyTracker reads dependency alerts and writes their issues.
type DependencyTracker interface {
	// DependencyAlerts reads the open alerts that have a fixed version.
	DependencyAlerts(ctx context.Context, repo string) (events.DependencyAlerts, error)
	// ReportAlerts writes one issue for the alerts that no issue names, unless
	// an issue of alerts is open. It returns what the issues it read name, the
	// new one among them. A repeated call writes nothing twice.
	ReportAlerts(ctx context.Context, repo string, report events.AlertReport) ([]events.NamedAlerts, error)
}

type alertsRead struct {
	Repo string    `json:"repo"`
	At   time.Time `json:"at"`
}

type alertsReported struct {
	Repo   string `json:"repo"`
	Issue  int    `json:"issue"`
	Alerts []int  `json:"alerts"`
}

// alertStore is what the issues of alerts need of the store.
type alertStore interface {
	repoEventStore
	appendStore
	// LatestPerSubject returns the last event of the types by the number in its
	// key.
	LatestPerSubject(ctx context.Context, source, repo string, types ...string) (map[int]store.Event, error)
}

// alertSettings are those of the repositories that the alerts follow.
type alertSettings interface {
	DependencyRepositories() []string
	Accepting(repo string) bool
	Base(repo string) string
}

// alertReports writes the issues of dependency alerts.
type alertReports struct {
	store    alertStore
	settings func() alertSettings
	// tracker is nil while the dispatcher does not read GitHub.
	tracker DependencyTracker
	now     func() time.Time
	log     *slog.Logger
	// missing are the repositories whose alerts could not be read since the
	// start, for one line in the log each.
	missing map[string]bool
}

func (r alertReports) routine(every time.Duration) routine {
	return routine{name: "alerts", every: every, onEvent: true, run: r.run}
}

// run writes the issues of alerts that are due.
func (r alertReports) run(ctx context.Context) error {
	if r.tracker == nil {
		return nil
	}
	set := r.settings()
	var failed error
	for _, repo := range set.DependencyRepositories() {
		if !set.Accepting(repo) {
			continue
		}
		if err := r.runRepo(ctx, repo, set.Base(repo)); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the dependency alerts of %s: %w", repo, err))
		}
	}
	return failed
}

// runRepo returns the errors of the store. A call to the tracker that
// fails is logged and made again with the next read.
func (r alertReports) runRepo(ctx context.Context, repo, base string) error {
	now := r.now()
	// The keys of the reads are <repo>#0/<time>.
	latest, err := r.store.LatestPerSubject(ctx, store.SourceDispatcher, repo, events.DependencyAlertsRead)
	if err != nil {
		return err
	}
	if ev, ok := latest[0]; ok {
		var last alertsRead
		if err := json.Unmarshal(ev.Payload, &last); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if now.Sub(last.At) < alertsEvery {
			return nil
		}
	}
	// Recorded before the read, so that a failure or a stop does not read
	// again before the hour is over.
	if err := r.record(ctx, events.DependencyAlertsRead, repo+"#0/"+now.UTC().Format(time.RFC3339Nano),
		alertsRead{Repo: repo, At: now.UTC()}); err != nil {
		return err
	}
	read, err := r.tracker.DependencyAlerts(ctx, repo)
	if err != nil {
		r.log.Warn("reading the dependency alerts failed", "repo", repo, "error", err)
		return ctx.Err()
	}
	if read.Missing != "" {
		if !r.missing[repo] {
			r.missing[repo] = true
			r.log.Warn("no issues of dependency alerts", "repo", repo, "missing", read.Missing)
		}
		return nil
	}
	records, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, events.DependencyAlertsReported, time.Time{})
	if err != nil {
		return err
	}
	told := map[int]bool{}
	for _, ev := range records {
		var p alertsReported
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if p.Repo != repo {
			continue
		}
		for _, n := range p.Alerts {
			told[n] = true
		}
	}
	report := events.AlertReport{Base: base}
	for _, a := range read.Alerts {
		if !told[a.Number] && now.Sub(a.CreatedAt) >= alertDue {
			report.Alerts = append(report.Alerts, a)
		}
	}
	if len(report.Alerts) == 0 {
		return nil
	}
	named, err := r.tracker.ReportAlerts(ctx, repo, report)
	if err != nil {
		r.log.Warn("reporting dependency alerts failed", "repo", repo, "error", err)
		return ctx.Err()
	}
	for _, n := range named {
		if err := r.record(ctx, events.DependencyAlertsReported, "dependency-alerts/"+repo+"#"+strconv.Itoa(n.Issue),
			alertsReported{Repo: repo, Issue: n.Issue, Alerts: n.Alerts}); err != nil {
			return err
		}
	}
	return nil
}

func (r alertReports) record(ctx context.Context, typ, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Type: typ, Key: key, Payload: data,
	})
	return err
}
