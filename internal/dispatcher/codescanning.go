package dispatcher

// The issue of code scanning alerts. With code_scanning the alerts of a
// repository are read at most once an hour, and those of the configured
// severity that stayed open get one issue, which a person releases. The log
// says when the alerts were read, which are about to be written and which an
// issue counts, so a stop between a write and its record writes nothing twice.
// The log holds numbers of alerts only, nothing that says where a flaw is.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// EventCodeScanningRead records that the code scanning alerts of a
	// repository are about to be read. It is of no item.
	EventCodeScanningRead = "code_scanning.read"
	// EventCodeScanningDue records the alerts whose issue is about to be
	// written. It is of no item.
	EventCodeScanningDue = "code_scanning.due"
	// EventCodeScanningReported records the alerts an issue counts. It is of
	// no item.
	EventCodeScanningReported = "code_scanning.reported"
)

// CodeScanningTracker reads code scanning alerts and writes their issues.
type CodeScanningTracker interface {
	CodeScanningAlerts(ctx context.Context, repo string) (events.CodeScanningAlerts, error)
	// CodeScanningIssues returns the issues of alerts: the open ones and, when
	// since is not zero, those changed since then.
	CodeScanningIssues(ctx context.Context, repo string, since time.Time) ([]events.CodeScanningIssue, error)
	// ReportCodeScanning creates an issue of the alerts and returns its number.
	// In a repository that is not private it says nothing of where they are.
	ReportCodeScanning(ctx context.Context, repo string, report events.CodeScanningReport) (int, error)
}

type codeScanningRecord struct {
	Repo   string    `json:"repo"`
	Issue  int       `json:"issue,omitempty"`
	Batch  string    `json:"batch"`
	Alerts []int     `json:"alerts"`
	At     time.Time `json:"at"`
}

// reportCodeScanning writes the issues of code scanning alerts that are due.
func (r *Reactor) reportCodeScanning(ctx context.Context) error {
	ctx, set := r.pin(ctx)
	if r.scanning == nil {
		return nil
	}
	var failed error
	for _, repo := range set.CodeScanningRepositories() {
		settings, ok := set.CodeScanning(repo)
		if !ok || !set.Accepting(repo) {
			continue
		}
		if err := r.reportRepoCodeScanning(ctx, repo, settings); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the code scanning alerts of %s: %w", repo, err))
		}
	}
	return failed
}

// reportRepoCodeScanning returns the errors of the store. A call to the
// tracker that fails is logged and made again with the next read.
func (r *Reactor) reportRepoCodeScanning(ctx context.Context, repo string, settings config.CodeScanning) error {
	now := r.now()
	// The keys of the reads are <repo>#0/<time>.
	latest, err := r.store.LatestPerSubject(ctx, store.SourceDispatcher, repo, EventCodeScanningRead)
	if err != nil {
		return err
	}
	if ev, ok := latest[0]; ok {
		var last codeScanningRecord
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
	if err := r.recordAlerts(ctx, EventCodeScanningRead, repo+"#0/"+stamp,
		map[string]any{"repo": repo, "at": now.UTC()}); err != nil {
		return err
	}
	read, err := r.scanning.CodeScanningAlerts(ctx, repo)
	if err != nil {
		r.log.Warn("reading the code scanning alerts failed", "repo", repo, "error", err)
		return ctx.Err()
	}
	if read.Missing != "" {
		if r.firstMissing("code scanning " + repo) {
			r.log.Warn("no issues of code scanning alerts", "repo", repo, "missing", read.Missing)
		}
		return nil
	}
	told := map[int]bool{}
	reported := map[string]bool{}
	records, err := r.codeScanningRecords(ctx, repo, EventCodeScanningReported)
	if err != nil {
		return err
	}
	var lastReported time.Time
	for _, p := range records {
		if p.At.After(lastReported) {
			lastReported = p.At
		}
		reported[p.Batch] = true
		for _, n := range p.Alerts {
			told[n] = true
		}
	}
	threshold := config.SeverityRank(settings.Severity)
	open := time.Duration(*settings.Days) * 24 * time.Hour
	due := func() []events.CodeScanningAlert {
		var out []events.CodeScanningAlert
		for _, a := range read.Alerts {
			if !told[a.Number] && config.SeverityRank(a.Severity) >= threshold && now.Sub(a.CreatedAt) >= open {
				out = append(out, a)
			}
		}
		return out
	}
	if len(due()) == 0 {
		return nil
	}
	// The batches that were about to be written and have no issue on record.
	written, err := r.codeScanningRecords(ctx, repo, EventCodeScanningDue)
	if err != nil {
		return err
	}
	pending := map[string]codeScanningRecord{}
	var since time.Time
	for _, p := range written {
		// A batch before the last issue was looked for before that was
		// written, and is not looked for again.
		if reported[p.Batch] || !p.At.After(lastReported) {
			continue
		}
		pending[p.Batch] = p
		// An hour for the difference of the clocks.
		if from := p.At.Add(-time.Hour); since.IsZero() || from.Before(since) {
			since = from
		}
	}
	issues, err := r.scanning.CodeScanningIssues(ctx, repo, since)
	if err != nil {
		r.log.Warn("reading the issues of code scanning alerts failed", "repo", repo, "error", err)
		return ctx.Err()
	}
	isOpen := false
	for _, i := range issues {
		isOpen = isOpen || i.Open
		p, ok := pending[i.Batch]
		if !ok {
			continue
		}
		if err := r.recordCodeScanningIssue(ctx, repo, i.Number, p); err != nil {
			return err
		}
		for _, n := range p.Alerts {
			told[n] = true
		}
	}
	alerts := due()
	if isOpen || len(alerts) == 0 {
		return nil
	}
	batch := codeScanningRecord{Repo: repo, Batch: stamp, At: now.UTC()}
	for _, a := range alerts {
		batch.Alerts = append(batch.Alerts, a.Number)
	}
	if err := r.recordAlerts(ctx, EventCodeScanningDue, "code-scanning/"+repo+"@"+stamp, batch); err != nil {
		return err
	}
	issue, err := r.scanning.ReportCodeScanning(ctx, repo,
		events.CodeScanningReport{Batch: stamp, Label: *settings.Label, Alerts: alerts})
	if err != nil {
		r.log.Warn("reporting code scanning alerts failed", "repo", repo, "error", err)
		return ctx.Err()
	}
	return r.recordCodeScanningIssue(ctx, repo, issue, batch)
}

func (r *Reactor) recordCodeScanningIssue(ctx context.Context, repo string, issue int, batch codeScanningRecord) error {
	batch.Issue = issue
	return r.recordAlerts(ctx, EventCodeScanningReported, "code-scanning/"+repo+"#"+strconv.Itoa(issue), batch)
}

func (r *Reactor) codeScanningRecords(ctx context.Context, repo, typ string) ([]codeScanningRecord, error) {
	found, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
	if err != nil {
		return nil, err
	}
	var out []codeScanningRecord
	for _, ev := range found {
		var p codeScanningRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if strings.EqualFold(p.Repo, repo) {
			out = append(out, p)
		}
	}
	return out, nil
}

// codeScanningPermission is the permission of the GitHub App that the setting
// needs.
const codeScanningPermission = "security_events"

// CodeScanningRefusal says why code scanning issues cannot be switched on for
// a repository, nil when the installation of the app may read the alerts.
// installation is nil without a GitHub App.
func CodeScanningRefusal(ctx context.Context, repo string,
	installation func(context.Context, string) (github.Installation, error)) error {
	return permissionRefusal(ctx, repo,
		"code scanning issues need the permission Code scanning alerts: read of the GitHub App",
		codeScanningPermission, installation)
}

// permissionRefusal says why a setting that reads with permission cannot be
// switched on for a repository; need names the setting and the permission.
func permissionRefusal(ctx context.Context, repo, need, permission string,
	installation func(context.Context, string) (github.Installation, error)) error {
	refuse := func(why string) error {
		return fmt.Errorf("repository %s: %s; %s", repo, need, why)
	}
	if installation == nil {
		return refuse("there is no GitHub App")
	}
	found, err := installation(ctx, repo)
	switch {
	case errors.Is(err, github.ErrNotFound):
		return refuse("the app is not installed for the repository")
	case err != nil:
		return refuse("the permissions of the installation were not read, try again")
	case found.Suspended:
		return refuse("the installation of the app is suspended")
	case !grants(found.Permissions[permission], "read"):
		return refuse("add it under Permissions of the app and accept the request on the installation")
	}
	return nil
}
