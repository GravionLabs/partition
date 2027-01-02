// Tasks that start on a rhythm a person set per repository (config.Rhythm). The
// routine rhythms looks at them, with the clock of the dispatcher: nothing of the
// system starts them. What it learns it writes to the log as rhythm.noted, so
// that it holds after a stop.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	// At is the time of the clock of the dispatcher.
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
	// since is the start of the period of a task that starts now, after the
	// tasks of the kind in the repository, the newest first.
	since func(runs []store.TaskRun, rhythm config.Rhythm, now time.Time) time.Time
	// findings says that a period without a finding of a review is skipped,
	// else one without an ended session of an issue.
	findings bool
}

var rhythmKinds = map[string]rhythmKind{
	flow.KindProjectReview: {base: func(ctx context.Context, host RhythmHost, repo string) (string, error) {
		open, declined, err := host.KnownIssues(ctx, repo)
		if err != nil {
			return "", err
		}
		return ProjectReviewInput(open, declined), nil
	}},
	flow.KindObserve: {log: &logRhythm{since: observeSince}},
	flow.KindLearn: {log: &logRhythm{findings: true, since: func(runs []store.TaskRun, _ config.Rhythm, now time.Time) time.Time {
		return learnSince(runs, now)
	}}},
}

// rhythmReadStore is what says when a rhythm is due and what holds it back;
// *store.Store is one.
type rhythmReadStore interface {
	repoEventStore
	settingsStore
	// FlowTasks returns the tasks of a flow in every repository, the oldest
	// first.
	FlowTasks(ctx context.Context, flowName, requested, changed string) ([]store.FlowTask, error)
	Pauses(ctx context.Context) (store.Pauses, error)
	CostDay(ctx context.Context) (*store.CostDay, error)
}

// rhythmStore is what the starts by a rhythm read and write; *store.Store is
// one.
type rhythmStore interface {
	rhythmReadStore
	appendStore
	IssueSessionEnded(ctx context.Context, repo string, since time.Time, findings bool) (bool, error)
}

// rhythmSettings are the rhythms and the base branches of the repositories.
type rhythmSettings interface {
	Rhythms(kind string) []config.RepoRhythm
	Base(repo string) string
}

// rhythmSchedule starts the tasks whose rhythm is due.
type rhythmSchedule struct {
	store  rhythmStore
	limits limitReads
	// input is what the session of a kind about the log is told of a period.
	input     func(ctx context.Context, kind, repo string, since, now time.Time) (string, error)
	startTask func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error)
	// host is nil while the dispatcher does not read GitHub.
	host RhythmHost
	now  func() time.Time
	log  *slog.Logger
	// retries holds the wait of each repository that could not be read.
	retries map[string]retry
	// observing is Reactor.observing.
	observing *sync.Mutex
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

func loadRhythms(ctx context.Context, s rhythmReadStore, kind string) (rhythmState, error) {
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
func (st *rhythmState) note(ctx context.Context, s appendStore, n rhythmNote) error {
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
	// What only the routine rhythms can tell, of the start that is due.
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
func readRhythmHolds(ctx context.Context, s rhythmReadStore, limits limitReads, st rhythmState, kind, repo string, now time.Time) (rhythmHolds, error) {
	h := rhythmHolds{repo: repo, tasks: st.tasks}
	pauses, err := s.Pauses(ctx)
	if err != nil {
		return h, err
	}
	h.pauses = pauses
	for _, read := range []func() error{
		func() (err error) {
			if kind == flow.KindObserve {
				h.proposals, err = limits.openProposals(ctx, repo)
			}
			return err
		},
		func() (err error) { h.day, err = s.CostDay(ctx); return err },
		func() error {
			if !slices.Contains(config.CostLimitKinds(), kind) {
				return nil
			}
			runs, err := limits.taskRuns(ctx, kind, repo, now.Add(-costWeek))
			if err != nil {
				return err
			}
			counted, week := countedRuns(runs)
			h.costs, err = costsPassed(ctx, s, kind, counted, week)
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
func rhythmBlocked(ctx context.Context, s rhythmReadStore, limits limitReads, st rhythmState, kind, repo string, now time.Time) (string, string, error) {
	holds, err := readRhythmHolds(ctx, s, limits, st, kind, repo, now)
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

// rhythmsRoutine starts the tasks whose rhythm is due.
func (r *Reactor) rhythmsRoutine() routine {
	retries := map[string]retry{}
	return routine{name: "rhythms", every: r.sweep, onEvent: true, run: func(ctx context.Context) error {
		return r.startRhythms(ctx, retries)
	}}
}

// run starts the tasks whose rhythm is due, at most one task that a rhythm
// started of a kind running in the instance; the others wait in the order in
// which they became due.
func (r rhythmSchedule) run(ctx context.Context, set rhythmSettings) error {
	var errs []error
	for kind, of := range rhythmKinds {
		errs = append(errs, r.runKind(ctx, kind, of, set))
	}
	return errors.Join(errs...)
}

func (r rhythmSchedule) runKind(ctx context.Context, kind string, of rhythmKind, set rhythmSettings) error {
	// An observation reads only the store for its start, so no call to GitHub
	// holds the patterns up.
	if kind == flow.KindObserve {
		r.observing.Lock()
		defer r.observing.Unlock()
	}
	st, err := loadRhythms(ctx, r.store, kind)
	if err != nil {
		return err
	}
	p := &rhythmPass{rhythmSchedule: r, kind: kind, of: of, set: set, st: st, at: r.now().UTC(), running: st.running()}
	rhythms := set.Rhythms(kind)
	for _, n := range st.changes(rhythms) {
		if err := p.note(ctx, n); err != nil {
			return err
		}
	}
	if err := p.noteCommits(ctx, rhythms); err != nil {
		return err
	}
	var errs []error
	for _, c := range p.st.starts(kind, rhythms, p.at) {
		plan, err := p.plan(ctx, c)
		if err != nil {
			errs = append(errs, fmt.Errorf("rhythm %s of %s: %w", kind, c.Repo, err))
			continue
		}
		if err := p.carryOut(ctx, c, plan); err != nil {
			return err
		}
	}
	return errors.Join(errs...)
}

// rhythmPass is one look at the rhythms of a kind.
type rhythmPass struct {
	rhythmSchedule
	kind string
	of   rhythmKind
	set  rhythmSettings
	st   rhythmState
	// at is the time of the pass, running the task that a start waits for.
	at      time.Time
	running string
}

func (p *rhythmPass) note(ctx context.Context, n rhythmNote) error {
	n.Kind, n.At = p.kind, p.at
	return p.st.note(ctx, p.store, n)
}

// noteCommits notes the commit of the base for each running task that has none
// yet: that of one started by hand is read while it runs.
func (p *rhythmPass) noteCommits(ctx context.Context, rhythms []config.RepoRhythm) error {
	if p.of.base == nil || p.host == nil {
		return nil
	}
	for _, t := range p.st.tasks {
		_, known := p.st.reviewed[t.Ref.Number]
		if known || taskEnded(t.Step) || !slices.ContainsFunc(rhythms, func(rh config.RepoRhythm) bool { return strings.EqualFold(rh.Repo, t.Ref.Repo) }) {
			continue
		}
		commit, ok := p.read(ctx, t.Ref.Repo, func() (string, error) {
			commit, _, err := p.host.Commit(ctx, t.Ref.Repo, p.set.Base(t.Ref.Repo))
			return commit, err
		})
		if !ok {
			continue
		}
		if err := p.note(ctx, rhythmNote{Note: noteReviewed, Repo: t.Ref.Repo, Task: t.Ref.Number, Commit: commit}); err != nil {
			return err
		}
	}
	return nil
}

// rhythmPlan is what becomes of a start that is due: it is held back with a
// code and a reason, skipped with a reason, or started with an input.
type rhythmPlan struct {
	code, reason string
	skip         string
	input        string
	// commit is that of the base, for a kind about it.
	commit string
}

// plan reads what a start that is due needs and says what becomes of it.
func (p *rhythmPass) plan(ctx context.Context, c rhythmStart) (rhythmPlan, error) {
	code, reason, err := rhythmBlocked(ctx, p.store, p.limits, p.st, p.kind, c.Repo, p.at)
	if err != nil {
		return rhythmPlan{}, err
	}
	if code, reason = startBlocked(code, reason, p.running, p.of.base != nil && p.host == nil); code != "" {
		return rhythmPlan{code: code, reason: reason}, nil
	}
	if p.of.base == nil {
		return p.planLog(ctx, c.RepoRhythm)
	}
	base := p.set.Base(c.Repo)
	var input string
	commit, ok := p.read(ctx, c.Repo, func() (string, error) {
		commit, _, err := p.host.Commit(ctx, c.Repo, base)
		if err != nil {
			return "", err
		}
		input, err = p.of.base(ctx, p.host, c.Repo)
		return commit, err
	})
	if !ok {
		return rhythmPlan{code: protocol.RhythmUnread, reason: "GitHub could not be read"}, nil
	}
	return rhythmPlan{skip: p.st.unchanged(c.Repo, base, commit), input: input, commit: commit}, nil
}

// planLog is plan for a kind about the log.
func (p *rhythmPass) planLog(ctx context.Context, rh config.RepoRhythm) (rhythmPlan, error) {
	runs, err := p.limits.taskRuns(ctx, p.kind, rh.Repo, p.at)
	if err != nil {
		return rhythmPlan{}, err
	}
	since := p.of.log.since(runs, rh.Rhythm, p.at)
	found, err := p.store.IssueSessionEnded(ctx, rh.Repo, since, p.of.log.findings)
	if err != nil {
		return rhythmPlan{}, err
	}
	if !found {
		what := "no session of an issue ended"
		if p.of.log.findings {
			what = "no review had a finding"
		}
		return rhythmPlan{skip: what + " since " + since.UTC().Format(time.RFC3339)}, nil
	}
	input, err := p.input(ctx, p.kind, rh.Repo, since, p.at)
	return rhythmPlan{input: input}, err
}

// carryOut writes why a start is held back or skipped, or starts its task.
func (p *rhythmPass) carryOut(ctx context.Context, c rhythmStart, plan rhythmPlan) error {
	switch {
	case plan.code != "":
		return p.held(ctx, c, plan.code, plan.reason)
	case plan.skip != "":
		p.log.Info("a task that is due is skipped", "kind", p.kind, "repo", c.Repo, "reason", plan.skip)
		return p.note(ctx, rhythmNote{Note: noteSkipped, Repo: c.Repo, Due: c.due, Reason: plan.skip, Commit: plan.commit})
	}
	ref, started, err := p.startTask(ctx, TaskRequest{
		Kind: p.kind, Repo: c.Repo, Cause: causeRhythm + p.at.Format(time.RFC3339Nano), Input: plan.input,
		Now: func() time.Time { return p.at }, byRhythm: true,
	})
	if err != nil {
		return p.held(ctx, c, protocol.RhythmRefused, err.Error())
	}
	p.running = ref.String()
	if !started {
		return nil
	}
	p.log.Info("a rhythm started a task", "kind", p.kind, "task", p.running)
	if p.of.base == nil {
		return nil
	}
	return p.note(ctx, rhythmNote{Note: noteReviewed, Repo: c.Repo, Task: ref.Number, Commit: plan.commit})
}

// held notes why a start does not take place, once.
func (p *rhythmPass) held(ctx context.Context, c rhythmStart, code, reason string) error {
	if p.st.heldBefore(c, code, reason) {
		return nil
	}
	p.log.Info("a task that is due does not start", "kind", p.kind, "repo", c.Repo, "reason", reason)
	return p.note(ctx, rhythmNote{Note: noteHeld, Repo: c.Repo, Due: c.due, Code: code, Reason: reason})
}

// read reads of GitHub for a repository. A read that failed is logged and tried
// again after a wait that doubles.
func (r rhythmSchedule) read(ctx context.Context, repo string, read func() (string, error)) (string, bool) {
	now := r.now()
	wait, waits := r.retries[repo]
	if waits && now.Before(wait.at) {
		return "", false
	}
	value, err := read()
	if err != nil {
		if ctx.Err() == nil {
			r.log.Warn("GitHub not read for a rhythm", "repo", repo, "error", err)
		}
		next := min(max(2*wait.wait, closeRetry), closeRetryMax)
		r.retries[repo] = retry{at: now.Add(next), wait: next}
		return "", false
	}
	delete(r.retries, repo)
	return value, true
}

// rhythmStatuses are the rhythms of the repositories with when each is due next
// and why none starts, as far as the store knows.
func rhythmStatuses(ctx context.Context, s rhythmReadStore, limits limitReads, rhythms func(kind string) []config.RepoRhythm,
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
			code, reason, err := rhythmBlocked(ctx, s, limits, st, kind, rh.Repo, now)
			if err != nil {
				return nil, err
			}
			out = append(out, st.status(kind, rh, code, reason, now))
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.ReadRhythm) int { return strings.Compare(a.Repo, b.Repo) })
	return out, nil
}
