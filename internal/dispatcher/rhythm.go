// Tasks that start on a rhythm a person set per repository (config.Rhythm). The
// reaction loop looks at them at each pass, with its own clock: nothing of the
// system starts them. What it learns it writes to the log as rhythm.noted, so
// that it holds after a stop.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// EventRhythm records what holds of the rhythm of a kind in a repository; its
// payload is a rhythmNote.
const EventRhythm = "rhythm.noted"

// causeRhythm starts the cause of a task a rhythm started; the time of the
// start follows.
const causeRhythm = "rhythm/"

// What a rhythmNote records.
const (
	// noteSet is a rhythm that was first seen, changed or, without weeks,
	// removed. Without a review the first start counts from it.
	noteSet = "set"
	// noteHeld is why a due task did not start.
	noteHeld = "held"
	// noteSkipped is a due start that was left out.
	noteSkipped = "skipped"
	// noteReviewed is the commit of the base a task was about.
	noteReviewed = "reviewed"
)

type rhythmNote struct {
	Note string `json:"note"`
	Kind string `json:"kind"`
	Repo string `json:"repo"`
	// At is the time of the clock of the reaction loop.
	At     time.Time      `json:"at"`
	Rhythm *config.Rhythm `json:"rhythm,omitempty"`
	Due    time.Time      `json:"due,omitzero"`
	Code   string         `json:"code,omitempty"`
	Reason string         `json:"reason,omitempty"`
	Task   int            `json:"task,omitempty"`
	Commit string         `json:"commit,omitempty"`
}

// RhythmHost is what a start by a rhythm reads of GitHub.
type RhythmHost interface {
	// Commit returns the full id of a commit or of the head of a branch.
	Commit(ctx context.Context, repo, ref string) (string, time.Time, error)
	KnownIssues(ctx context.Context, repo string) (open, declined github.KnownIssueList, err error)
}

// rhythmKind is what a kind of task with a rhythm needs beside its name. Its
// cost limits are those of costKinds, and a further kind is also named in the
// check of the configuration. It has one of base and log.
type rhythmKind struct {
	// base is a kind that is about the base branch: a start reads GitHub and is
	// skipped while the base has no commit since the last task. It returns what
	// the session is told.
	base func(ctx context.Context, host RhythmHost, repo string) (string, error)
	// log is a kind that is about the event log of a period.
	log *logRhythm
}

// logRhythm is what a kind about the event log needs; it reads no GitHub.
type logRhythm struct {
	// since is the start of the period of a task that starts now.
	since func(ctx context.Context, s *store.Store, repo string, rhythm config.Rhythm, now time.Time) (time.Time, error)
	// findings says that a period without a finding of a review is skipped,
	// else one without an ended session of an issue.
	findings bool
	input    func(ctx context.Context, s *store.Store, repo string, since, now time.Time) (string, error)
}

var rhythmKinds = map[string]rhythmKind{
	flow.KindProjectReview: {base: func(ctx context.Context, host RhythmHost, repo string) (string, error) {
		open, declined, err := host.KnownIssues(ctx, repo)
		if err != nil {
			return "", err
		}
		return ProjectReviewInput(open, declined), nil
	}},
	flow.KindObserve: {log: &logRhythm{since: ObserveSince, input: ObserveInput}},
	flow.KindLearn: {log: &logRhythm{findings: true, input: LearnInput,
		since: func(ctx context.Context, s *store.Store, repo string, _ config.Rhythm, now time.Time) (time.Time, error) {
			return LearnSince(ctx, s, repo, now)
		}}},
}

// rhythmState is what the log and the tasks say about the rhythm of one kind.
type rhythmState struct {
	// set, held and skipped are the last of their note by repository in lower
	// case, reviewed by number of the task.
	set, held, skipped map[string]rhythmNote
	reviewed           map[int]string
	// last is the position of the last note of a repository.
	last  map[string]int64
	tasks []store.FlowTask
}

func loadRhythms(ctx context.Context, s *store.Store, kind string) (rhythmState, error) {
	st := rhythmState{
		set: map[string]rhythmNote{}, held: map[string]rhythmNote{}, skipped: map[string]rhythmNote{},
		reviewed: map[int]string{}, last: map[string]int64{},
	}
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventRhythm, time.Time{})
	if err != nil {
		return st, err
	}
	for _, ev := range all {
		var n rhythmNote
		if err := json.Unmarshal(ev.Payload, &n); err != nil {
			return st, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if n.Kind != kind {
			continue
		}
		repo := strings.ToLower(n.Repo)
		st.last[repo] = ev.Position
		switch n.Note {
		case noteSet:
			st.set[repo] = n
		case noteHeld:
			st.held[repo] = n
		case noteSkipped:
			st.skipped[repo] = n
		case noteReviewed:
			st.reviewed[n.Task] = n.Commit
		}
	}
	st.tasks, err = s.FlowTasks(ctx, kind, flow.EventTaskRequested, flow.EventStepChanged)
	return st, err
}

// note writes a note to the log.
func (st *rhythmState) note(ctx context.Context, s *store.Store, n rhythmNote) error {
	payload, err := json.Marshal(n)
	if err != nil {
		return err
	}
	repo := strings.ToLower(n.Repo)
	// The position of the last one makes a note one event.
	position, _, err := s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Type: EventRhythm, Payload: payload,
		Key: "rhythm/" + n.Kind + "/" + repo + "/" + strconv.FormatInt(st.last[repo], 10),
	})
	if err != nil {
		return err
	}
	st.last[repo] = position
	switch n.Note {
	case noteSet:
		st.set[repo] = n
	case noteHeld:
		st.held[repo] = n
	case noteSkipped:
		st.skipped[repo] = n
	case noteReviewed:
		st.reviewed[n.Task] = n.Commit
	}
	return nil
}

func rhythmStarted(t store.FlowTask) (time.Time, bool) {
	text, ok := strings.CutPrefix(t.Cause, causeRhythm)
	if !ok {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	return at, err == nil
}

func taskEnded(step string) bool { return slices.Contains(flow.TaskSteps(), step) }

// served is what a start or skip by a rhythm at a time counts as. For a kind
// about the log it is the time of the rhythm it served, so that one that was
// late past midnight leaves no date out.
func served(kind string, r config.Rhythm, at time.Time) time.Time {
	if rhythmKinds[kind].log != nil {
		return r.Last(at)
	}
	return at
}

// due is when the rhythm of a repository is due: counted from the latest of
// the last task that is done, also one started by hand, the last start by the
// rhythm, whatever became of it, and the last skip. A task that is done counts
// with its end. For a kind about the log one started by hand counts with its
// start, so that one that ran past midnight leaves no date out, and a start or
// skip by the rhythm with the time it served. Without one it is the next time
// of day after the rhythm was set, or after now before it was seen.
func (st rhythmState) due(kind string, r config.RepoRhythm, now time.Time) time.Time {
	repo := strings.ToLower(r.Repo)
	var from time.Time
	if at := st.skipped[repo].At; !at.IsZero() {
		from = served(kind, r.Rhythm, at)
	}
	later := func(t time.Time) {
		if t.After(from) {
			from = t
		}
	}
	for _, t := range st.tasks {
		if !strings.EqualFold(t.Ref.Repo, r.Repo) {
			continue
		}
		at, byRhythm := rhythmStarted(t)
		if byRhythm {
			later(served(kind, r.Rhythm, at))
		}
		if t.Step == flow.StepDone {
			switch {
			case rhythmKinds[kind].log == nil:
				later(t.Changed)
			case !byRhythm:
				later(t.Started)
			}
		}
	}
	if !from.IsZero() {
		return r.After(from)
	}
	if set := st.set[repo]; set.Rhythm != nil && *set.Rhythm == r.Rhythm {
		return r.First(set.At)
	}
	return r.First(now)
}

// rhythmBlocked says why no task of a kind starts in a repository now, whenever
// it is due: a code and words for a person, both empty when nothing does.
func rhythmBlocked(ctx context.Context, s *store.Store, st rhythmState, kind, repo string, now time.Time) (string, string, error) {
	pauses, err := s.Pauses(ctx)
	if err != nil {
		return "", "", err
	}
	for _, p := range pauses {
		switch {
		case p.Repo == "":
			return protocol.RhythmPaused, "the instance is paused", nil
		case strings.EqualFold(p.Repo, repo):
			return protocol.RhythmPaused, "the repository is paused", nil
		}
	}
	for _, t := range st.tasks {
		if strings.EqualFold(t.Ref.Repo, repo) && !taskEnded(t.Step) {
			return protocol.RhythmOpen, t.Ref.String() + " still runs", nil
		}
	}
	if kind == flow.KindObserve {
		var proposals int
		if err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			proposals, err = s.OpenProposalsTx(ctx, tx, repo, EventProposalWritten, EventProposalState, reviewEntry)
			return err
		}); err != nil {
			return "", "", err
		}
		if proposals >= maxOpenProposals {
			return protocol.RhythmProposals, fmt.Sprintf("%d proposals are open: close or finish some", proposals), nil
		}
	}
	day, err := s.CostDay(ctx)
	if err != nil {
		return "", "", err
	}
	if day != nil && day.Reached() {
		return protocol.RhythmDailyLimit, "the cost limit of the day is reached", nil
	}
	if _, limited := costKinds[kind]; !limited {
		return "", "", nil
	}
	var runs []store.TaskRun
	var week float64
	if err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		runs, week, err = taskRuns(ctx, s, tx, repo, kind, now)
		return err
	}); err != nil {
		return "", "", err
	}
	passed, err := costsPassed(ctx, s, kind, runs, week)
	if err != nil || passed == "" {
		return "", "", err
	}
	return protocol.RhythmCostLimit, passed + ": a start by hand with --allow-cost goes past it", nil
}

// startRhythms starts the tasks whose rhythm is due, at most one task that a
// rhythm started of a kind running in the instance; the others wait in the
// order in which they became due.
func (r *Reactor) startRhythms(ctx context.Context) error {
	ctx, repositories := r.pin(ctx)
	var errs []error
	for kind, of := range rhythmKinds {
		errs = append(errs, r.startRhythm(ctx, kind, of, repositories))
	}
	return errors.Join(errs...)
}

func (r *Reactor) startRhythm(ctx context.Context, kind string, of rhythmKind, repositories ReactorRepositories) error {
	rhythms := repositories.Rhythms(kind)
	st, err := loadRhythms(ctx, r.store, kind)
	if err != nil {
		return err
	}
	now := r.now().UTC()
	note := func(n rhythmNote) error {
		n.Kind, n.At = kind, now
		return st.note(ctx, r.store, n)
	}
	var errs []error
	listed := map[string]bool{}
	for _, rh := range rhythms {
		repo := strings.ToLower(rh.Repo)
		listed[repo] = true
		if set := st.set[repo]; set.Rhythm == nil || *set.Rhythm != rh.Rhythm {
			if err := note(rhythmNote{Note: noteSet, Repo: rh.Repo, Rhythm: &rh.Rhythm}); err != nil {
				return err
			}
		}
	}
	for repo, set := range st.set {
		if !listed[repo] && set.Rhythm != nil {
			if err := note(rhythmNote{Note: noteSet, Repo: set.Repo}); err != nil {
				return err
			}
		}
	}
	// The commit of a task started by hand is read while it runs.
	for _, t := range st.tasks {
		if _, known := st.reviewed[t.Ref.Number]; of.base == nil || known || taskEnded(t.Step) || !listed[strings.ToLower(t.Ref.Repo)] || r.rhythmHost == nil {
			continue
		}
		commit, ok := r.rhythmRead(ctx, t.Ref.Repo, func() (string, error) {
			commit, _, err := r.rhythmHost.Commit(ctx, t.Ref.Repo, repositories.Base(t.Ref.Repo))
			return commit, err
		})
		if ok {
			if err := note(rhythmNote{Note: noteReviewed, Repo: t.Ref.Repo, Task: t.Ref.Number, Commit: commit}); err != nil {
				return err
			}
		}
	}

	type candidate struct {
		config.RepoRhythm
		due time.Time
	}
	var due []candidate
	for _, rh := range rhythms {
		if at := st.due(kind, rh, now); !at.After(now) {
			due = append(due, candidate{rh, at})
		}
	}
	slices.SortStableFunc(due, func(a, b candidate) int { return a.due.Compare(b.due) })
	running := ""
	for _, t := range st.tasks {
		if _, ok := rhythmStarted(t); ok && !taskEnded(t.Step) {
			running = t.Ref.String()
		}
	}
	for _, c := range due {
		held := func(code, reason string) error {
			// The task that is waited for is named anew when it is another one.
			if last := st.held[strings.ToLower(c.Repo)]; last.Code == code && last.Due.Equal(c.due) &&
				(code != protocol.RhythmWaiting || last.Reason == reason) {
				return nil
			}
			r.log.Info("a task that is due does not start", "kind", kind, "repo", c.Repo, "reason", reason)
			return note(rhythmNote{Note: noteHeld, Repo: c.Repo, Due: c.due, Code: code, Reason: reason})
		}
		code, reason, err := rhythmBlocked(ctx, r.store, st, kind, c.Repo, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("rhythm %s of %s: %w", kind, c.Repo, err))
			continue
		}
		if code == "" && running != "" {
			code, reason = protocol.RhythmWaiting, "it waits until "+running+", which a rhythm started, has ended"
		}
		if code == "" && of.base != nil && r.rhythmHost == nil {
			code, reason = protocol.RhythmUnread, "the dispatcher does not read GitHub"
		}
		if code != "" {
			if err := held(code, reason); err != nil {
				return err
			}
			continue
		}
		var input, commit string
		var skip string
		if of.base == nil {
			input, skip, err = r.logStart(ctx, kind, of.log, c.RepoRhythm, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rhythm %s of %s: %w", kind, c.Repo, err))
				continue
			}
		} else {
			base := repositories.Base(c.Repo)
			var ok bool
			commit, ok = r.rhythmRead(ctx, c.Repo, func() (string, error) {
				commit, _, err := r.rhythmHost.Commit(ctx, c.Repo, base)
				if err != nil {
					return "", err
				}
				input, err = of.base(ctx, r.rhythmHost, c.Repo)
				return commit, err
			})
			if !ok {
				if err := held(protocol.RhythmUnread, "GitHub could not be read"); err != nil {
					return err
				}
				continue
			}
			var last store.FlowTask
			for _, t := range st.tasks {
				if strings.EqualFold(t.Ref.Repo, c.Repo) && t.Step == flow.StepDone && !t.Changed.Before(last.Changed) {
					last = t
				}
			}
			if st.reviewed[last.Ref.Number] == commit {
				skip = fmt.Sprintf("%s has no commit since %s", base, last.Ref)
			}
		}
		if skip != "" {
			r.log.Info("a task that is due is skipped", "kind", kind, "repo", c.Repo, "reason", skip)
			if err := note(rhythmNote{Note: noteSkipped, Repo: c.Repo, Due: c.due, Reason: skip, Commit: commit}); err != nil {
				return err
			}
			continue
		}
		ref, started, err := StartTask(ctx, r.store, r.flows, TaskRequest{
			Kind: kind, Repo: c.Repo, Cause: causeRhythm + now.Format(time.RFC3339Nano), Input: input,
			Now: func() time.Time { return now }, byRhythm: true,
		})
		if err != nil {
			if err := held(protocol.RhythmRefused, err.Error()); err != nil {
				return err
			}
			continue
		}
		running = ref.String()
		if started {
			r.log.Info("a rhythm started a task", "kind", kind, "task", running)
			if of.base != nil {
				if err := note(rhythmNote{Note: noteReviewed, Repo: c.Repo, Task: ref.Number, Commit: commit}); err != nil {
					return err
				}
			}
		}
	}
	return errors.Join(errs...)
}

// logStart is what the session of a kind about the log is told, or why its
// start is skipped.
func (r *Reactor) logStart(ctx context.Context, kind string, of *logRhythm, rh config.RepoRhythm,
	now time.Time) (input, skip string, err error) {
	since, err := of.since(ctx, r.store, rh.Repo, rh.Rhythm, now)
	if err != nil {
		return "", "", err
	}
	found, err := r.store.IssueSessionEnded(ctx, rh.Repo, since, of.findings)
	if err != nil {
		return "", "", err
	}
	if !found {
		what := "no session of an issue ended"
		if of.findings {
			what = "no review had a finding"
		}
		return "", what + " since " + since.UTC().Format(time.RFC3339), nil
	}
	input, err = of.input(ctx, r.store, rh.Repo, since, now)
	return input, "", err
}

// rhythmRead reads of GitHub for a repository. A read that failed is logged and
// tried again after a wait that doubles.
func (r *Reactor) rhythmRead(ctx context.Context, repo string, read func() (string, error)) (string, bool) {
	now := r.now()
	r.mu.Lock()
	wait, waits := r.rhythmRetries[repo]
	r.mu.Unlock()
	if waits && now.Before(wait.at) {
		return "", false
	}
	value, err := read()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			r.log.Warn("GitHub not read for a rhythm", "repo", repo, "error", err)
		}
		next := min(max(2*wait.wait, closeRetry), closeRetryMax)
		r.rhythmRetries[repo] = retry{at: now.Add(next), wait: next}
		return "", false
	}
	delete(r.rhythmRetries, repo)
	return value, true
}

// RhythmStatuses are the rhythms of the repositories with when each is due next
// and why none starts, as far as the store knows.
func RhythmStatuses(ctx context.Context, s *store.Store, rhythms func(kind string) []config.RepoRhythm,
	now time.Time) ([]protocol.ReadRhythm, error) {
	var out []protocol.ReadRhythm
	for _, kind := range slices.Sorted(maps.Keys(rhythmKinds)) {
		of := rhythms(kind)
		if len(of) == 0 {
			continue
		}
		st, err := loadRhythms(ctx, s, kind)
		if err != nil {
			return nil, err
		}
		for _, rh := range of {
			repo := strings.ToLower(rh.Repo)
			due := st.due(kind, rh, now)
			status := protocol.ReadRhythm{
				Repo: rh.Repo, Kind: kind, EveryDays: rh.EveryDays, EveryWeeks: rh.EveryWeeks, At: rh.At, TimeZone: rh.TimeZone, NextDue: due,
			}
			status.Code, status.Reason, err = rhythmBlocked(ctx, s, st, kind, rh.Repo, now)
			if err != nil {
				return nil, err
			}
			// What only the reaction loop can tell, of the start that is due.
			if held := st.held[repo]; status.Code == "" && held.Due.Equal(due) && !due.After(now) {
				status.Code, status.Reason = held.Code, held.Reason
			}
			if skipped := st.skipped[repo]; !skipped.At.IsZero() && due.Equal(rh.After(served(kind, rh.Rhythm, skipped.At))) {
				status.Skipped = skipped.Reason
			}
			out = append(out, status)
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.ReadRhythm) int { return strings.Compare(a.Repo, b.Repo) })
	return out, nil
}
