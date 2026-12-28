// Refine runs that start by themselves (#602): at a time of day (refine_at),
// shortly after the refine label was set (refine_on_label), or both. The clock
// is that of the dispatcher. What is done already is read from the log: a run
// covers the labels set before it, one of named issues only those of its
// issues, and one by time its day; refine.skipped covers what was due and
// starts no run.

package dispatcher

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

// refineScheduleStore is what the refine runs that start by themselves read and
// write; *store.Store is one.
type refineScheduleStore interface {
	repoEventStore
	appendStore
	// RepoSettingHistory returns the values a setting of a repository had, the
	// oldest first.
	RepoSettingHistory(ctx context.Context, repo, name string) ([]store.SettingValue, error)
	Pauses(ctx context.Context) (store.Pauses, error)
	CostDay(ctx context.Context) (*store.CostDay, error)
}

// refineSchedule starts the refine runs that are due.
type refineSchedule struct {
	store refineScheduleStore
	// start is startRefine for the issues with the label.
	start func(ctx context.Context, set refineSettings, repo string, why refineRecord) (StartedRefine, error)
	now   func() time.Time
	log   *slog.Logger
	// retries holds the wait of each repository whose run that was due could
	// not start.
	retries map[string]retry
}

// refineFacts are what the settings and the log say of the runs of one
// repository that start by themselves. readRefineFacts reads them, due decides
// from them.
type refineFacts struct {
	repo    string
	trigger config.RefineTrigger
	// on says that one of the two of trigger is set. Without it the rest is
	// not read.
	on bool
	// label is the refine label, empty while refine runs are off.
	label string
	// history are the values the setting of the repository had, the oldest
	// first.
	history []repoAsOf
	// runs are the runs and skips of the log, labels the refine labels that
	// were set, both also those of other repositories.
	runs   []refineLogged
	labels []events.RefineLabel
}

// repoAsOf is the setting of a repository from a time on, nil after a removal.
type repoAsOf struct {
	at   time.Time
	repo *config.Repo
}

// refineLogged is a run that was requested or, with skipped, what was due and
// started none.
type refineLogged struct {
	at      time.Time
	skipped bool
	refineRecord
}

// refineDue is what is due of the runs of one repository that start by
// themselves.
type refineDue struct {
	trigger config.RefineTrigger
	// on says that a run can start by itself at all.
	on bool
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

// refineSince returns since when the setting has held, without a break, a value
// that same accepts. Zero is that the log does not say.
func refineSince(history []repoAsOf, same func(config.Repo) bool) time.Time {
	var since time.Time
	held := false
	for _, v := range history {
		switch {
		case v.repo == nil || !same(*v.repo):
			held = false
		case !held:
			held, since = true, v.at
		}
	}
	return since
}

// labelSince is since when runs start after labels.
func (f refineFacts) labelSince() time.Time {
	return refineSince(f.history, func(r config.Repo) bool { return r.RefineOnLabel })
}

// timeSince is since when refine_at has had its present value.
func (f refineFacts) timeSince() time.Time {
	at := f.trigger.At
	return refineSince(f.history, func(r config.Repo) bool {
		if r.RefineAt == nil {
			return false
		}
		other, err := config.ParseDayTime(*r.RefineAt)
		return err == nil && other.Hour == at.Hour && other.Minute == at.Minute && other.Location.String() == at.Location.String()
	})
}

// refineCovered is what the runs and skips of a repository have done already.
type refineCovered struct {
	days map[string]bool
	// through is the time up to which every label is covered.
	through time.Time
	// issues is, per issue, the start of the latest run that named it.
	issues map[int]time.Time
}

func (f refineFacts) covered() refineCovered {
	c := refineCovered{days: map[string]bool{}, issues: map[int]time.Time{}}
	for _, run := range f.runs {
		if !strings.EqualFold(run.Repo, f.repo) {
			continue
		}
		if run.By == refineByTime {
			c.days[run.Day] = true
		}
		if run.Through != nil && run.Through.After(c.through) {
			c.through = *run.Through
		}
		// A run that named no issue has looked at every labeled one.
		if !run.skipped && !run.Named && run.at.After(c.through) {
			c.through = run.at
		}
		for _, i := range run.Issues {
			if run.at.After(c.issues[i.Number]) {
				c.issues[i.Number] = run.at
			}
		}
	}
	return c
}

// due decides what is due at now.
func (f refineFacts) due(now time.Time) refineDue {
	due := refineDue{trigger: f.trigger, on: f.on}
	if !f.on {
		return due
	}
	covered := f.covered()
	if at := f.trigger.At; at != nil {
		due.today = at.On(now, 0)
		due.day = due.today.Format(time.DateOnly)
		due.todayOpen = !covered.days[due.day] && !f.timeSince().After(due.today)
	}
	if !f.trigger.OnLabel {
		return due
	}
	since := f.labelSince()
	for _, l := range f.labels {
		// While refine runs are off no label is named, so any counts.
		if !strings.EqualFold(l.Repo, f.repo) || (f.label != "" && !strings.EqualFold(l.Label, f.label)) {
			continue
		}
		if !l.At.After(since) || !l.At.After(covered.through) || !l.At.After(covered.issues[l.Issue]) || !l.At.After(due.label) {
			continue
		}
		due.label, due.event = l.At, l.LabelEvent
	}
	return due
}

// starts says which runs start at now, if nothing holds them back.
func (d refineDue) starts(now time.Time) (byTime, byLabel bool) {
	return d.todayOpen && !now.Before(d.today), !d.label.IsZero() && !now.Before(d.label.Add(refineLabelWait))
}

// refineSkip is a skip to be written to the log; key is its own part of the key
// of the event.
type refineSkip struct {
	key    string
	record refineRecord
}

// skips are what is written of the runs that are due at now when none starts:
// blocked says what holds them back, empty when no issue would be taken.
func (d refineDue) skips(repo string, now time.Time, blocked string) []refineSkip {
	byTime, byLabel := d.starts(now)
	reason := cmp.Or(blocked, "no issue would be taken")
	var out []refineSkip
	if byTime {
		out = append(out, refineSkip{refineByTime + "/" + d.day,
			refineRecord{Repo: repo, By: refineByTime, Day: d.day, Reason: reason}})
	}
	// One by label waits until what holds it back is over.
	if byLabel && blocked == "" {
		out = append(out, refineSkip{refineByMark + "/" + strconv.FormatInt(d.event, 10),
			refineRecord{Repo: repo, By: refineByMark, Through: &d.label, Reason: reason}})
	}
	return out
}

// nextTime is the next time of refine_at that no run or skip covers, zero
// without refine_at.
func (d refineDue) nextTime(now time.Time) time.Time {
	if d.trigger.At == nil {
		return time.Time{}
	}
	if d.todayOpen {
		return d.today
	}
	at := d.trigger.At.On(now, 0)
	if !at.After(now) || at.Format(time.DateOnly) == d.day {
		at = d.trigger.At.On(now, 1)
	}
	return at
}

// next says in lines when the next run starts by itself, or why none does.
// blocked is what holds every run back, empty when nothing does.
func (d refineDue) next(blocked string, now time.Time) string {
	if !d.on {
		return "Next run: none by itself; refine_at is not set and refine_on_label is off.\n"
	}
	const form = "2006-01-02 15:04 MST"
	at := d.nextTime(now)
	var label time.Time
	if !d.label.IsZero() {
		label = d.label.Add(refineLabelWait).UTC()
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
		if d.trigger.OnLabel && label.IsZero() {
			b.WriteString("A refine label set before then starts one 10 minutes after it.\n")
		}
	default:
		b.WriteString("Next run: 10 minutes after the next refine label is set.\n")
	}
	return b.String()
}

// refineHolds are what can hold back every run of a repository.
type refineHolds struct {
	repo string
	// accepting says that the repository is switched on, refining that
	// refine_issues is.
	accepting, refining bool
	pauses              store.Pauses
	cost                *store.CostDay
	// openRun is the number of the open run, 0 without one.
	openRun int
}

// blocked says why no run starts, empty when one may.
func (h refineHolds) blocked() string {
	if !h.accepting {
		return "the repository is switched off"
	}
	if !h.refining {
		return "refine_issues is off"
	}
	if paused := pausedReason(h.pauses, h.repo); paused != "" {
		return paused
	}
	if h.cost != nil && h.cost.Reached() {
		return "the cost limit of the day is reached"
	}
	if h.openRun != 0 {
		return "run " + strconv.Itoa(h.openRun) + " is open"
	}
	return ""
}

// pausedReason says which pause stops everything in a repository, empty without
// one.
func pausedReason(pauses store.Pauses, repo string) string {
	p, paused := pauses.Covering(repo)
	switch {
	case !paused:
		return ""
	case p.Repo == "":
		return "the instance is paused"
	}
	return "the repository is paused"
}

// readRefineFacts reads what due decides from.
func readRefineFacts(ctx context.Context, s refineScheduleStore, set scheduleSettings, repo string) (refineFacts, error) {
	f := refineFacts{repo: repo}
	if f.trigger, f.on = set.RefineTrigger(repo); !f.on {
		return f, nil
	}
	settings, _ := set.Refinement(repo)
	f.label = settings.Label
	history, err := s.RepoSettingHistory(ctx, repo, SettingRepository)
	if err != nil {
		return f, err
	}
	for _, v := range history {
		as := repoAsOf{at: v.At}
		if err := json.Unmarshal(v.Value, &as.repo); err != nil {
			return f, fmt.Errorf("setting %s: %w", SettingRepository, err)
		}
		f.history = append(f.history, as)
	}
	for _, typ := range []string{EventRefineRequested, EventRefineSkipped} {
		all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
		if err != nil {
			return f, err
		}
		for _, ev := range all {
			run := refineLogged{at: ev.Time, skipped: typ == EventRefineSkipped}
			if err := json.Unmarshal(ev.Payload, &run.refineRecord); err != nil {
				return f, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			f.runs = append(f.runs, run)
		}
	}
	if !f.trigger.OnLabel {
		return f, nil
	}
	labels, err := s.RepoEventsSince(ctx, events.SourceGitHub, events.RefineLabeled, f.labelSince())
	if err != nil {
		return f, err
	}
	for _, ev := range labels {
		var l events.RefineLabel
		if err := json.Unmarshal(ev.Payload, &l); err != nil {
			return f, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		f.labels = append(f.labels, l)
	}
	return f, nil
}

// readRefineHolds reads what can hold the runs of a repository back, in the
// order of blocked, and no further once something does.
func readRefineHolds(ctx context.Context, s refineScheduleStore, set scheduleSettings, repo string) (refineHolds, error) {
	h := refineHolds{repo: repo, accepting: set.Accepting(repo)}
	_, h.refining = set.Refinement(repo)
	for _, read := range []func() error{
		func() (err error) { h.pauses, err = s.Pauses(ctx); return err },
		func() (err error) { h.cost, err = s.CostDay(ctx); return err },
		func() error {
			run, _, err := openRefineRun(ctx, s, repo)
			if run != nil {
				h.openRun = run.number
			}
			return err
		},
	} {
		if h.blocked() != "" {
			return h, nil
		}
		if err := read(); err != nil {
			return h, err
		}
	}
	return h, nil
}

// run starts the runs of the repositories that are due.
func (r refineSchedule) run(ctx context.Context, set scheduleSettings, repos []string) error {
	var failed error
	for _, repo := range repos {
		if wait, ok := r.retries[repo]; ok && r.now().Before(wait.at) {
			continue
		}
		if err := r.runRepo(ctx, set, repo); err != nil {
			wait := min(max(2*r.retries[repo].wait, closeRetry), closeRetryMax)
			r.retries[repo] = retry{at: r.now().Add(wait), wait: wait}
			failed = errors.Join(failed, fmt.Errorf("the refine run of %s that is due: %w", repo, err))
			continue
		}
		delete(r.retries, repo)
	}
	return failed
}

func (r refineSchedule) runRepo(ctx context.Context, set scheduleSettings, repo string) error {
	now := r.now()
	facts, err := readRefineFacts(ctx, r.store, set, repo)
	if err != nil {
		return err
	}
	due := facts.due(now)
	byTime, byLabel := due.starts(now)
	if !byTime && !byLabel {
		return nil
	}
	holds, err := readRefineHolds(ctx, r.store, set, repo)
	if err != nil {
		return err
	}
	if blocked := holds.blocked(); blocked != "" {
		return r.skip(ctx, due.skips(repo, now, blocked))
	}
	why := refineRecord{By: refineByMark}
	if byTime {
		why = refineRecord{By: refineByTime, Day: due.day}
	}
	done, err := r.start(ctx, set, repo, why)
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
	return r.skip(ctx, due.skips(repo, now, ""))
}

func (r refineSchedule) skip(ctx context.Context, skips []refineSkip) error {
	for _, skip := range skips {
		repo := skip.record.Repo
		r.log.Info("no refine run", "repo", repo, "by", skip.record.By, "reason", skip.record.Reason)
		if err := appendRefine(ctx, r.store, EventRefineSkipped, "refine-skipped/"+repo+"/"+skip.key, skip.record); err != nil {
			return err
		}
	}
	return nil
}

// describeNextRefine says in lines when the next run of a repository starts by
// itself, or why none does.
func describeNextRefine(ctx context.Context, s refineScheduleStore, set scheduleSettings, repo string, now time.Time) (string, error) {
	name, ok := set.Name(repo)
	if !ok {
		return "Next run: none; the store does not hold the repository.\n", nil
	}
	facts, err := readRefineFacts(ctx, s, set, name)
	if err != nil {
		return "", err
	}
	due := facts.due(now)
	if !due.on {
		return due.next("", now), nil
	}
	holds, err := readRefineHolds(ctx, s, set, name)
	if err != nil {
		return "", err
	}
	return due.next(holds.blocked(), now), nil
}
