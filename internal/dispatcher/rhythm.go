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
	"github.com/GravionLabs/partition/internal/events"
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
// loadRhythms reads it, its methods decide from it.
type rhythmState struct {
	// set, held and skipped are the last of their note by repository in lower
	// case, reviewed by number of the task.
	set, held, skipped map[string]rhythmNote
	reviewed           map[int]string
	// last is the position of the last note of a repository.
	last  map[string]int64
	tasks []store.FlowTask
}

func newRhythmState(tasks ...store.FlowTask) rhythmState {
	return rhythmState{
		set: map[string]rhythmNote{}, held: map[string]rhythmNote{}, skipped: map[string]rhythmNote{},
		reviewed: map[int]string{}, last: map[string]int64{}, tasks: tasks,
	}
}

// add takes a note of the log in, the oldest first.
func (st *rhythmState) add(n rhythmNote, position int64) {
	repo := strings.ToLower(n.Repo)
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
}

func loadRhythms(ctx context.Context, s *store.Store, kind string) (rhythmState, error) {
	st := newRhythmState()
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventRhythm, time.Time{})
	if err != nil {
		return st, err
	}
	for _, ev := range all {
		var n rhythmNote
		if err := json.Unmarshal(ev.Payload, &n); err != nil {
			return st, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if n.Kind == kind {
			st.add(n, ev.Position)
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
	st.add(n, position)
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

// due is when the rhythm of a repository is due: counted from the latest of
// the last task that is done, also one started by hand, the last start by the
// rhythm, whatever became of it, and the last skip. A task that is done counts
// with its end, and with its start for a kind about the log, so that one that
// ran past midnight leaves no date out. Without one it is the next time of day
// after the rhythm was set, or after now before it was seen.
func (st rhythmState) due(kind string, r config.RepoRhythm, now time.Time) time.Time {
	repo := strings.ToLower(r.Repo)
	from := st.skipped[repo].At
	later := func(t time.Time) {
		if t.After(from) {
			from = t
		}
	}
	for _, t := range st.tasks {
		// A pattern's observation is about its pattern and moves no rhythm.
		if !strings.EqualFold(t.Ref.Repo, r.Repo) || patternStarted(t.Cause) {
			continue
		}
		if t.Step == flow.StepDone {
			if rhythmKinds[kind].log != nil {
				later(t.Started)
			} else {
				later(t.Changed)
			}
		}
		if at, ok := rhythmStarted(t); ok {
			later(at)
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

// changes are the notes to write of rhythms that were first seen, changed or
// removed since the last ones.
func (st rhythmState) changes(rhythms []config.RepoRhythm) []rhythmNote {
	var out []rhythmNote
	listed := map[string]bool{}
	for _, rh := range rhythms {
		repo := strings.ToLower(rh.Repo)
		listed[repo] = true
		if set := st.set[repo]; set.Rhythm == nil || *set.Rhythm != rh.Rhythm {
			out = append(out, rhythmNote{Note: noteSet, Repo: rh.Repo, Rhythm: &rh.Rhythm})
		}
	}
	for _, repo := range slices.Sorted(maps.Keys(st.set)) {
		if set := st.set[repo]; !listed[repo] && set.Rhythm != nil {
			out = append(out, rhythmNote{Note: noteSet, Repo: set.Repo})
		}
	}
	return out
}

// rhythmStart is a start that is due.
type rhythmStart struct {
	config.RepoRhythm
	due time.Time
}

// starts are the starts that are due at now, in the order in which they became
// due.
func (st rhythmState) starts(kind string, rhythms []config.RepoRhythm, now time.Time) []rhythmStart {
	var out []rhythmStart
	for _, rh := range rhythms {
		if at := st.due(kind, rh, now); !at.After(now) {
			out = append(out, rhythmStart{rh, at})
		}
	}
	slices.SortStableFunc(out, func(a, b rhythmStart) int { return a.due.Compare(b.due) })
	return out
}

// running is the task the dispatcher started by itself that has not ended,
// empty without one.
func (st rhythmState) running() string {
	running := ""
	for _, t := range st.tasks {
		if _, ok := rhythmStarted(t); (ok || patternStarted(t.Cause)) && !taskEnded(t.Step) {
			running = t.Ref.String()
		}
	}
	return running
}

// heldBefore says that the log has already why a due start does not take place.
func (st rhythmState) heldBefore(start rhythmStart, code, reason string) bool {
	last := st.held[strings.ToLower(start.Repo)]
	// The task that is waited for is named anew when it is another one.
	return last.Code == code && last.Due.Equal(start.due) && (code != protocol.RhythmWaiting || last.Reason == reason)
}

// unchanged says why a start about the base branch is skipped at its commit,
// empty when the last task that is done was about another one.
func (st rhythmState) unchanged(repo, base, commit string) string {
	var last store.FlowTask
	for _, t := range st.tasks {
		if strings.EqualFold(t.Ref.Repo, repo) && t.Step == flow.StepDone && !t.Changed.Before(last.Changed) {
			last = t
		}
	}
	if st.reviewed[last.Ref.Number] != commit {
		return ""
	}
	return fmt.Sprintf("%s has no commit since %s", base, last.Ref)
}

// status is what a person is shown of a rhythm. code and reason are those of
// rhythmHolds.
func (st rhythmState) status(kind string, rh config.RepoRhythm, code, reason string, now time.Time) protocol.ReadRhythm {
	repo := strings.ToLower(rh.Repo)
	due := st.due(kind, rh, now)
	status := protocol.ReadRhythm{
		Repo: rh.Repo, Kind: kind, EveryDays: rh.EveryDays, EveryWeeks: rh.EveryWeeks, At: rh.At, TimeZone: rh.TimeZone,
		NextDue: due, Code: code, Reason: reason,
	}
	// What only the reaction loop can tell, of the start that is due.
	if held := st.held[repo]; code == "" && held.Due.Equal(due) && !due.After(now) {
		status.Code, status.Reason = held.Code, held.Reason
	}
	if skipped := st.skipped[repo]; !skipped.At.IsZero() && due.Equal(rh.After(skipped.At)) {
		status.Skipped = skipped.Reason
	}
	return status
}

// rhythmHolds are what can hold back the tasks of a kind in a repository,
// whenever they are due.
type rhythmHolds struct {
	repo   string
	pauses store.Pauses
	tasks  []store.FlowTask
	// proposals is the number of open proposals, for a kind that waits for them.
	proposals int
	day       *store.CostDay
	// costs says which cost limits of the kind are passed, empty when none is.
	costs string
}

// blocked says why no task starts: a code and words for a person, both empty
// when nothing holds it back.
func (h rhythmHolds) blocked() (code, reason string) {
	if paused := pausedReason(h.pauses, h.repo); paused != "" {
		return protocol.RhythmPaused, paused
	}
	for _, t := range h.tasks {
		if strings.EqualFold(t.Ref.Repo, h.repo) && !taskEnded(t.Step) {
			return protocol.RhythmOpen, t.Ref.String() + " still runs"
		}
	}
	if h.proposals >= maxOpenProposals {
		return protocol.RhythmProposals, fmt.Sprintf("%d proposals are open: close or finish some", h.proposals)
	}
	if h.day != nil && h.day.Reached() {
		return protocol.RhythmDailyLimit, "the cost limit of the day is reached"
	}
	if h.costs != "" {
		return protocol.RhythmCostLimit, h.costs + ": a start by hand with --allow-cost goes past it"
	}
	return "", ""
}

// readRhythmHolds reads what can hold a task of a kind back, in the order of
// blocked, and no further once something does.
func readRhythmHolds(ctx context.Context, s *store.Store, st rhythmState, kind, repo string, now time.Time) (rhythmHolds, error) {
	h := rhythmHolds{repo: repo, tasks: st.tasks}
	pauses, err := s.Pauses(ctx)
	if err != nil {
		return h, err
	}
	h.pauses = pauses
	for _, read := range []func() error{
		func() error {
			if kind != flow.KindObserve {
				return nil
			}
			return s.InTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
				h.proposals, err = s.OpenProposalsTx(ctx, tx, repo, events.ProposalWritten, events.ProposalState, reviewEntry, breakdownEntry)
				return err
			})
		},
		func() (err error) { h.day, err = s.CostDay(ctx); return err },
		func() (err error) {
			if !slices.Contains(config.CostLimitKinds(), kind) {
				return nil
			}
			var runs []store.TaskRun
			var week float64
			if err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
				runs, week, err = taskRuns(ctx, s, tx, repo, kind, now)
				return err
			}); err != nil {
				return err
			}
			h.costs, err = costsPassed(ctx, s, kind, runs, week)
			return err
		},
	} {
		if code, _ := h.blocked(); code != "" {
			return h, nil
		}
		if err := read(); err != nil {
			return h, err
		}
	}
	return h, nil
}

// rhythmBlocked says why no task of a kind starts in a repository now, whenever
// it is due: a code and words for a person, both empty when nothing does.
func rhythmBlocked(ctx context.Context, s *store.Store, st rhythmState, kind, repo string, now time.Time) (string, string, error) {
	holds, err := readRhythmHolds(ctx, s, st, kind, repo, now)
	if err != nil {
		return "", "", err
	}
	code, reason := holds.blocked()
	return code, reason, nil
}

// startBlocked says why a start that is due does not take place: code and
// reason are those of rhythmHolds, running that of rhythmState. unread says
// that the kind needs GitHub and the dispatcher does not read it.
func startBlocked(code, reason, running string, unread bool) (string, string) {
	switch {
	case code != "":
		return code, reason
	case running != "":
		return protocol.RhythmWaiting, "it waits until " + running + ", which the dispatcher started by itself, has ended"
	case unread:
		return protocol.RhythmUnread, "the dispatcher does not read GitHub"
	}
	return "", ""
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
	listed := map[string]bool{}
	for _, rh := range rhythms {
		listed[strings.ToLower(rh.Repo)] = true
	}
	for _, n := range st.changes(rhythms) {
		if err := note(n); err != nil {
			return err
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

	var errs []error
	running := st.running()
	for _, c := range st.starts(kind, rhythms, now) {
		held := func(code, reason string) error {
			if st.heldBefore(c, code, reason) {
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
		code, reason = startBlocked(code, reason, running, of.base != nil && r.rhythmHost == nil)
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
			skip = st.unchanged(c.Repo, base, commit)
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
			if failed := held(protocol.RhythmRefused, err.Error()); failed != nil {
				return failed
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
			code, reason, err := rhythmBlocked(ctx, s, st, kind, rh.Repo, now)
			if err != nil {
				return nil, err
			}
			out = append(out, st.status(kind, rh, code, reason, now))
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.ReadRhythm) int { return strings.Compare(a.Repo, b.Repo) })
	return out, nil
}
