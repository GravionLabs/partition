package dispatcher

// The issues of flaky checks. A check that failed and passed on the same
// commit is in the log as check.flaky; from the second commit within the
// window on, the tracker gets one open issue per check. What was told is in the
// log as check.flaky_reported; the tracker itself says what it holds already,
// so a stop between a write and its record writes nothing twice.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// EventFlakyReported records that a case of a flaky check needs no write any
// more. It is of no item.
const EventFlakyReported = "check.flaky_reported"

// flakyWindow is how long a case counts towards an issue.
const flakyWindow = 14 * 24 * time.Hour

// keyFlakyReported is the prefix of the key of EventFlakyReported; the key of
// the check.flaky follows.
const keyFlakyReported = "reported/"

// IssueTracker writes the issues of flaky checks.
type IssueTracker interface {
	// ReportFlaky tells the open issue of the check the cases it does not
	// name yet, at most once a day. Without an open issue it creates one when
	// create is set.
	ReportFlaky(ctx context.Context, repo, check string, cases []events.FlakyCheck, create bool) (events.FlakyIssue, error)
}

type flakyCheck struct{ repo, check string }

type flakyReported struct {
	Repo   string `json:"repo"`
	Check  string `json:"check"`
	Commit string `json:"commit"`
	// Issue is 0 when there was no open issue and one case is too few for one.
	Issue int `json:"issue,omitempty"`
}

// reportFlaky writes the issues that are due.
func (r *Reactor) reportFlaky(ctx context.Context) error {
	ctx, set := r.pin(ctx)
	if r.issues == nil {
		return nil
	}
	seen, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, events.CheckFlaky, r.now().Add(-flakyWindow))
	if err != nil || len(seen) == 0 {
		return err
	}
	records, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, EventFlakyReported, time.Time{})
	if err != nil {
		return err
	}
	told, known := map[string]bool{}, map[flakyCheck]bool{}
	for _, ev := range records {
		var p flakyReported
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		told[ev.Key] = true
		known[flakyCheck{p.Repo, p.Check}] = true
	}
	var order []flakyCheck
	cases := map[flakyCheck][]events.FlakyCheck{}
	pending := map[flakyCheck][]store.Event{}
	for _, ev := range seen {
		var p events.FlakyCheck
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		c := flakyCheck{p.Repo, p.Check}
		if cases[c] == nil {
			order = append(order, c)
		}
		cases[c] = append(cases[c], p)
		if !told[keyFlakyReported+ev.Key] {
			pending[c] = append(pending[c], ev)
		}
	}
	var failed error
	for _, c := range order {
		// One case per commit: the key of check.flaky.
		create := len(cases[c]) >= 2
		if len(pending[c]) == 0 || !set.FlakyIssues(c.repo) || (!create && !known[c]) || r.flakyWaits(c) {
			continue
		}
		issue, err := r.issues.ReportFlaky(ctx, c.repo, c.check, cases[c], create)
		if err != nil {
			// The log keeps the case; the wait keeps a tracker that is down
			// from being asked at every sweep.
			r.log.Warn("reporting a flaky check failed", "repo", c.repo, "check", c.check, "error", err)
			r.flakyTried(c, time.Time{}, true)
			failed = errors.Join(failed, ctx.Err())
			continue
		}
		r.flakyTried(c, issue.Wait, false)
		if !issue.Wait.IsZero() {
			continue
		}
		for _, ev := range pending[c] {
			var p events.FlakyCheck
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return fmt.Errorf("event %d: %w", ev.Position, err)
			}
			data, err := json.Marshal(flakyReported{Repo: c.repo, Check: c.check, Commit: p.Commit, Issue: issue.Number})
			if err != nil {
				return err
			}
			if _, _, err := r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
				Source: store.SourceDispatcher, Key: keyFlakyReported + ev.Key, Type: EventFlakyReported, Payload: data,
			}); err != nil {
				return err
			}
		}
		r.log.Info("flaky check reported", "repo", c.repo, "check", c.check, "issue", issue.Number)
	}
	return failed
}

func (r *Reactor) flakyWaits(c flakyCheck) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now().Before(r.flakyRetries[c].at)
}

// flakyTried sets the wait of a report: the one the tracker asked for, or
// after a failure one that doubles, and none after a report that is done.
func (r *Reactor) flakyTried(c flakyCheck, until time.Time, failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case failed:
		wait := min(max(2*r.flakyRetries[c].wait, closeRetry), closeRetryMax)
		r.flakyRetries[c] = retry{at: r.now().Add(wait), wait: wait}
	case !until.IsZero():
		r.flakyRetries[c] = retry{at: until}
	default:
		delete(r.flakyRetries, c)
	}
}
