// Refine runs that start by themselves (#602): at a time of day (refine_at),
// shortly after the refine label was set (refine_on_label), or both. The clock
// is that of the dispatcher. What is done already is read from the log: a run
// covers the labels set before it, one of named issues only those of its
// issues, and one by time its day; refine.skipped covers what was due and
// starts no run.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// refineLabelWait is how long after the last refine label a run starts, so
// that labels set one after the other go into one run.
const refineLabelWait = 10 * time.Minute

// What starts a run that no person does.
const (
	refineByTime = "time"
	refineByMark = "label"
)

// scheduleSettings are what decides whether a run starts by itself;
// *config.File is one.
type scheduleSettings interface {
	refineSettings
	RefineTrigger(repo string) (config.RefineTrigger, bool)
	Accepting(repo string) bool
}

// refineDue is what is due of the runs of one repository that start by
// themselves.
type refineDue struct {
	trigger config.RefineTrigger
	// today is the time of refine_at of the day of now, day its date; todayOpen
	// says that it still stands: refine_at was set before it and no run or skip
	// covers the day.
	today     time.Time
	day       string
	todayOpen bool
	// label is the time of the last label that no run or skip covers, zero
	// without one, and event the id of the event that set it.
	label time.Time
	event int64
}

// refineSince returns since when the key has held, without a break, a value
// that same accepts. Zero is that the log does not say.
func refineSince(history []store.SettingValue, same func(config.Repo) bool) (time.Time, error) {
	var since time.Time
	held := false
	for _, v := range history {
		var r *config.Repo
		if err := json.Unmarshal(v.Value, &r); err != nil {
			return time.Time{}, fmt.Errorf("setting %s: %w", SettingRepository, err)
		}
		switch {
		case r == nil || !same(*r):
			held = false
		case !held:
			held, since = true, v.At
		}
	}
	return since, nil
}

// dueRefine reads what is due of a repository at now.
func dueRefine(ctx context.Context, s *store.Store, set scheduleSettings, repo string, now time.Time) (refineDue, error) {
	var due refineDue
	var on bool
	if due.trigger, on = set.RefineTrigger(repo); !on {
		return due, nil
	}
	history, err := s.RepoSettingHistory(ctx, repo, SettingRepository)
	if err != nil {
		return due, err
	}
	requested, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventRefineRequested, time.Time{})
	if err != nil {
		return due, err
	}
	skips, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventRefineSkipped, time.Time{})
	if err != nil {
		return due, err
	}
	days := map[string]bool{}
	// through is the time up to which every label is covered.
	var through time.Time
	// covered is, per issue, the start of the latest run that named it.
	covered := map[int]time.Time{}
	for _, ev := range slices.Concat(requested, skips) {
		var p refineRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return due, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if !strings.EqualFold(p.Repo, repo) {
			continue
		}
		if p.By == refineByTime {
			days[p.Day] = true
		}
		if p.Through != nil && p.Through.After(through) {
			through = *p.Through
		}
		// A run that named no issue has looked at every labeled one.
		if ev.Type == EventRefineRequested && !p.Named && ev.Time.After(through) {
			through = ev.Time
		}
		for _, i := range p.Issues {
			if ev.Time.After(covered[i.Number]) {
				covered[i.Number] = ev.Time
			}
		}
	}
	if at := due.trigger.At; at != nil {
		since, err := refineSince(history, func(r config.Repo) bool {
			if r.RefineAt == nil {
				return false
			}
			other, err := config.ParseDayTime(*r.RefineAt)
			return err == nil && other.Hour == at.Hour && other.Minute == at.Minute && other.Location.String() == at.Location.String()
		})
		if err != nil {
			return due, err
		}
		due.today = at.On(now, 0)
		due.day = due.today.Format(time.DateOnly)
		due.todayOpen = !days[due.day] && !since.After(due.today)
	}
	if !due.trigger.OnLabel {
		return due, nil
	}
	since, err := refineSince(history, func(r config.Repo) bool { return r.RefineOnLabel })
	if err != nil {
		return due, err
	}
	settings, ok := set.Refinement(repo)
	labels, err := s.RepoEventsSince(ctx, events.SourceGitHub, events.RefineLabeled, since)
	if err != nil {
		return due, err
	}
	for _, ev := range labels {
		var p events.RefineLabel
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return due, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		// While refine runs are off no label is named, so any counts.
		if !strings.EqualFold(p.Repo, repo) || (ok && !strings.EqualFold(p.Label, settings.Label)) {
			continue
		}
		if !p.At.After(since) || !p.At.After(through) || !p.At.After(covered[p.Issue]) || !p.At.After(due.label) {
			continue
		}
		due.label, due.event = p.At, p.LabelEvent
	}
	return due, nil
}

// refineBlocked says why no run of a repository starts now, empty when one may.
func refineBlocked(ctx context.Context, s *store.Store, set scheduleSettings, repo string) (string, error) {
	if !set.Accepting(repo) {
		return "the repository is switched off", nil
	}
	if _, ok := set.Refinement(repo); !ok {
		return "refine_issues is off", nil
	}
	pauses, err := s.Pauses(ctx)
	if err != nil {
		return "", err
	}
	if p, paused := pauses.Covering(repo); paused {
		if p.Repo == "" {
			return "the instance is paused", nil
		}
		return "the repository is paused", nil
	}
	cost, err := s.CostDay(ctx)
	if err != nil {
		return "", err
	}
	if cost != nil && cost.Reached() {
		return "the cost limit of the day is reached", nil
	}
	run, _, err := openRefineRun(ctx, s, repo)
	if err != nil || run == nil {
		return "", err
	}
	return "run " + strconv.Itoa(run.number) + " is open", nil
}

// scheduleRefines starts the runs that are due.
func (r *Reactor) scheduleRefines(ctx context.Context) error {
	if r.refine == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	var failed error
	for _, repo := range set.Repositories() {
		if wait, ok := r.scheduleRetries[repo]; ok && r.now().Before(wait.at) {
			continue
		}
		if err := r.scheduleRefine(ctx, set, repo); err != nil {
			wait := min(max(2*r.scheduleRetries[repo].wait, closeRetry), closeRetryMax)
			r.scheduleRetries[repo] = retry{at: r.now().Add(wait), wait: wait}
			failed = errors.Join(failed, fmt.Errorf("the refine run of %s that is due: %w", repo, err))
			continue
		}
		delete(r.scheduleRetries, repo)
	}
	return failed
}

func (r *Reactor) scheduleRefine(ctx context.Context, set scheduleSettings, repo string) error {
	now := r.now()
	due, err := dueRefine(ctx, r.store, set, repo, now)
	if err != nil {
		return err
	}
	byTime := due.todayOpen && !now.Before(due.today)
	byLabel := !due.label.IsZero() && !now.Before(due.label.Add(refineLabelWait))
	if !byTime && !byLabel {
		return nil
	}
	blocked, err := refineBlocked(ctx, r.store, set, repo)
	if err != nil {
		return err
	}
	if blocked != "" {
		// One by label waits until that is over.
		if !byTime {
			return nil
		}
		return r.skipRefine(ctx, repo, refineByTime+"/"+due.day,
			refineRecord{Repo: repo, By: refineByTime, Day: due.day, Reason: blocked})
	}
	why := refineRecord{By: refineByMark}
	if byTime {
		why = refineRecord{By: refineByTime, Day: due.day}
	}
	done, err := startRefine(ctx, r.store, r.refine, set, repo, nil, why)
	// A person started one in between.
	if errors.Is(err, ErrRefineOpen) {
		return nil
	}
	if err != nil {
		return err
	}
	if done.Run != 0 {
		r.log.Info("refine run started", "repo", repo, "run", done.Run, "by", why.By, "issues", len(done.Taken))
		return nil
	}
	const nothing = "no issue would be taken"
	if byTime {
		if err := r.skipRefine(ctx, repo, refineByTime+"/"+due.day,
			refineRecord{Repo: repo, By: refineByTime, Day: due.day, Reason: nothing}); err != nil {
			return err
		}
	}
	if !byLabel {
		return nil
	}
	return r.skipRefine(ctx, repo, refineByMark+"/"+strconv.FormatInt(due.event, 10),
		refineRecord{Repo: repo, By: refineByMark, Through: &due.label, Reason: nothing})
}

func (r *Reactor) skipRefine(ctx context.Context, repo, key string, record refineRecord) error {
	r.log.Info("no refine run", "repo", repo, "by", record.By, "reason", record.Reason)
	return appendRefine(ctx, r.store, EventRefineSkipped, "refine-skipped/"+repo+"/"+key, record)
}

// describeNextRefine says in lines when the next run of a repository starts by
// itself, or why none does.
func describeNextRefine(ctx context.Context, s *store.Store, set scheduleSettings, repo string, now time.Time) (string, error) {
	name, ok := set.Name(repo)
	if !ok {
		return "Next run: none; the store does not hold the repository.\n", nil
	}
	due, err := dueRefine(ctx, s, set, name, now)
	if err != nil {
		return "", err
	}
	if _, on := set.RefineTrigger(name); !on {
		return "Next run: none by itself; refine_at is not set and refine_on_label is off.\n", nil
	}
	const form = "2006-01-02 15:04 MST"
	var at time.Time
	if due.trigger.At != nil {
		switch {
		case due.todayOpen:
			at = due.today
		default:
			at = due.trigger.At.On(now, 0)
			if !at.After(now) || at.Format(time.DateOnly) == due.day {
				at = due.trigger.At.On(now, 1)
			}
		}
	}
	var label time.Time
	if !due.label.IsZero() {
		label = due.label.Add(refineLabelWait).UTC()
	}
	blocked, err := refineBlocked(ctx, s, set, name)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	switch {
	case blocked != "":
		fmt.Fprintf(&b, "Next run: none while %s.\n", blocked)
		if !label.IsZero() {
			b.WriteString("A run by label is waiting and starts once that is over.\n")
		}
		if !at.IsZero() && at.After(now) {
			fmt.Fprintf(&b, "The next time of refine_at is %s; it is skipped if that still holds.\n", at.Format(form))
		}
	case !label.IsZero() && (at.IsZero() || label.Before(at)):
		if label.Before(now) {
			label = now.UTC()
		}
		fmt.Fprintf(&b, "Next run: %s, after the refine label.\n", label.Format(form))
	case !at.IsZero():
		if at.Before(now) {
			at = now.In(at.Location())
		}
		fmt.Fprintf(&b, "Next run: %s, by refine_at, if an issue would be taken then.\n", at.Format(form))
		if due.trigger.OnLabel && label.IsZero() {
			b.WriteString("A refine label set before then starts one 10 minutes after it.\n")
		}
	default:
		b.WriteString("Next run: 10 minutes after the next refine label is set.\n")
	}
	return b.String(), nil
}
