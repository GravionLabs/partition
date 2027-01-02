// The breakdown label: a breakdown.requested in the log starts a task of the
// kind breakdown once nothing holds it back; once its issues are written, the
// label comes off the Feature. What was started and what is over is in the log.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of no item that the breakdown label writes.
const (
	// EventBreakdownStarted records the task of a request.
	EventBreakdownStarted = "breakdown.started"
	// EventBreakdownClosed records that nothing more follows from a request.
	EventBreakdownClosed = "breakdown.closed"
)

// Prefixes of their keys; the key of the breakdown.requested follows.
const (
	keyBreakdownStarted = "breakdown-started/"
	keyBreakdownClosed  = "breakdown-closed/"
)

// Outcomes of EventBreakdownClosed beside those of a plan and the step of a
// task that failed or was dropped.
const (
	// breakdownRunning: a task of an earlier request of the Feature goes on.
	breakdownRunning = "task_running"
	// breakdownNotAsked: at the start the Feature was closed or gone, was no
	// Feature any more or had lost the label.
	breakdownNotAsked = "not_asked"
)

// BreakdownTracker reads the Features with the breakdown label and takes the
// label off; *github.Client is one.
type BreakdownTracker interface {
	// BreakdownFeature is github.ErrNotAsked when the issue asks for no
	// breakdown any more.
	BreakdownFeature(ctx context.Context, item store.ItemRef, label string) (github.Feature, error)
	RemoveBreakdownLabel(ctx context.Context, item store.ItemRef, label string) error
}

type breakdownStarted struct {
	Request   string           `json:"request"`
	Breakdown events.Breakdown `json:"breakdown"`
	Task      store.ItemRef    `json:"task"`
}

// breakdownLog is what the log says of the requests and their tasks.
type breakdownLog struct {
	requests []store.Event
	asked    []events.Breakdown
	// latest is the key of the latest request of each issue.
	latest map[labeledIssue]string
	// started are the records of the started tasks by the key of their request,
	// closed the keys of the requests that are over.
	started map[string]breakdownStarted
	closed  map[string]bool
}

func readBreakdownLog(ctx context.Context, s repoEventStore) (breakdownLog, error) {
	log := breakdownLog{started: map[string]breakdownStarted{}, closed: map[string]bool{}}
	var err error
	log.requests, log.asked, log.latest, err = labelRequests(ctx, s, events.BreakdownRequested,
		func(b events.Breakdown) labeledIssue { return labeledIssue{b.Repo, b.Issue} })
	if err != nil || len(log.requests) == 0 {
		return log, err
	}
	started, _, err := requestRecords(ctx, s, EventBreakdownStarted)
	if err != nil {
		return log, err
	}
	for _, payload := range started {
		var task breakdownStarted
		if err := json.Unmarshal(payload, &task); err != nil {
			return log, fmt.Errorf("%s: %w", EventBreakdownStarted, err)
		}
		log.started[task.Request] = task
	}
	closed, _, err := requestRecords(ctx, s, EventBreakdownClosed)
	for key := range closed {
		log.closed[strings.TrimPrefix(key, keyBreakdownClosed)] = true
	}
	return log, err
}

// breakdownStore is what the breakdowns need of the store.
type breakdownStore interface {
	rhythmReadStore
	taskReadStore
	eventByKeyStore
	appendStore
}

// breakdownSettings are those of the repositories that the breakdowns follow.
type breakdownSettings interface {
	Repositories() []string
	Accepting(repo string) bool
	BreakdownIssues(repo string) bool
	BreakdownLabel(repo string) string
}

// breakdownIssues writes the sub-issues, as RefinementTracker says.
type breakdownIssues interface {
	RefinedIssue(ctx context.Context, repo string, number int) (events.RefinedIssue, error)
	FindRefinement(ctx context.Context, repo, mark string, since time.Time) (int, error)
	CreateProposal(ctx context.Context, repo string, p events.NewProposal) (int, error)
	LinkSubIssue(ctx context.Context, parent, repo string, number int) error
	AddBlockers(ctx context.Context, repo string, number int, blockers []string) error
}

// breakdowns is the routine that writes the issues of the done breakdowns,
// starts those that are asked for and closes the requests of those that have
// ended.
type breakdowns struct {
	store    breakdownStore
	settings func() breakdownSettings
	// tracker reads and removes the label; nil starts nothing. issues is nil
	// when no issue is written.
	tracker   BreakdownTracker
	issues    breakdownIssues
	limits    limitReads
	startTask func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error)
	now       func() time.Time
	log       *slog.Logger
	// writes holds the wait of the writes of issues that failed, by task, and
	// calls that of the calls about the label, by request.
	writes, calls callRetries
}

func (r breakdowns) routine(every time.Duration) routine {
	return routine{name: "breakdowns", every: every, onEvent: true, run: func(ctx context.Context) error {
		set := r.settings()
		return errors.Join(r.writeAll(ctx, set), r.start(ctx, set), r.finish(ctx))
	}}
}

// asks says whether a request still asks for a task: it has none, is not over
// and no newer one of the Feature replaces it.
func (l breakdownLog) asks(request string, p events.Breakdown) bool {
	_, started := l.started[request]
	return !started && !l.closed[request] && l.latest[labeledIssue{p.Repo, p.Issue}] == request
}

// end is what ends a started request whose task is in the step: requestRemoved
// takes the label off. written is the type of the event that ended the write of
// the issues, empty before it. over is false while there is more to come.
func (l breakdownLog) end(s breakdownStarted, step, written string) (outcome string, over bool) {
	switch {
	case step == flow.StepFailed || step == flow.StepDropped:
		return step, true
	case step != flow.StepDone || written == "":
		return "", false
	case written != EventBreakdownWritten:
		return requestKept, true
	}
	// The label is that of a newer request: one with its own task, or one that
	// is held back and still waits for it.
	latest := l.latest[labeledIssue{s.Breakdown.Repo, s.Breakdown.Issue}]
	if _, started := l.started[latest]; latest != s.Request && (started || !l.closed[latest]) {
		return requestSuperseded, true
	}
	return requestRemoved, true
}

// start starts the task of the latest request of each Feature that
// has none. The request is the cause, so one request starts one task. A request
// that is held back stays open and is looked at again at the next pass.
func (r breakdowns) start(ctx context.Context, set breakdownSettings) error {
	if r.tracker == nil {
		return nil
	}
	log, err := readBreakdownLog(ctx, r.store)
	if err != nil || len(log.requests) == 0 {
		return err
	}
	var failed error
	for i, ev := range log.requests {
		p := log.asked[i]
		if !log.asks(ev.Key, p) || !set.Accepting(p.Repo) || set.BreakdownLabel(p.Repo) == "" {
			continue
		}
		if err := r.startOne(ctx, log, ev.Key, p); err != nil {
			failed = errors.Join(failed, fmt.Errorf("breaking down %s#%d: %w", p.Repo, p.Issue, err))
		}
	}
	return failed
}

func (r breakdowns) startOne(ctx context.Context, log breakdownLog, request string, p events.Breakdown) error {
	issue := store.ItemRef{Repo: p.Repo, Number: p.Issue}
	tasks, err := r.store.FlowTasks(ctx, flow.KindBreakdown, flow.EventTaskRequested, flow.EventStepChanged)
	if err != nil {
		return err
	}
	// A stop between the start and its record left the task without one.
	for _, t := range tasks {
		if t.Cause == request {
			return r.recordStarted(ctx, breakdownStarted{Request: request, Breakdown: p, Task: t.Ref})
		}
	}
	running, err := r.goesOn(ctx, log, p)
	if err != nil {
		return err
	}
	if running {
		return r.close(ctx, request, breakdownRunning)
	}
	// A pause, another breakdown of the repository and the cost limits hold it.
	code, _, err := rhythmBlocked(ctx, r.store, r.limits, rhythmState{tasks: tasks}, flow.KindBreakdown, p.Repo, r.now())
	if err != nil || code != "" || r.calls.waits(request) {
		return err
	}
	feature, err := r.tracker.BreakdownFeature(ctx, issue, p.Label)
	if errors.Is(err, github.ErrNotAsked) {
		return r.close(ctx, request, breakdownNotAsked)
	}
	if err != nil {
		retryRequest(r.log, r.calls, request, "reading the Feature of a breakdown failed", issue, err)
		return ctx.Err()
	}
	r.calls.tried(request, nil)
	task, _, err := r.startTask(ctx, TaskRequest{
		Kind: flow.KindBreakdown, Repo: p.Repo, Cause: request, Input: BreakdownInput(feature), Now: r.now,
	})
	if err != nil {
		return err
	}
	r.log.Info("breakdown started", "item", issue.String(), "task", task.String())
	return r.recordStarted(ctx, breakdownStarted{Request: request, Breakdown: p, Task: task})
}

// goesOn reports whether a task of an earlier request of the Feature
// has not ended or its issues are still to be written.
func (r breakdowns) goesOn(ctx context.Context, log breakdownLog, p events.Breakdown) (bool, error) {
	for request, s := range log.started {
		if log.closed[request] || s.Breakdown.Issue != p.Issue || !strings.EqualFold(s.Breakdown.Repo, p.Repo) {
			continue
		}
		task, err := r.store.GetItem(ctx, s.Task)
		if err != nil {
			return false, err
		}
		if !taskEnded(task.Step) {
			return true, nil
		}
		if task.Step != flow.StepDone {
			continue
		}
		due, err := r.store.EventByKey(ctx, store.SourceDispatcher, keyBreakdownDue+s.Task.String())
		if err != nil {
			return false, err
		}
		ended, err := r.store.EventByKey(ctx, store.SourceDispatcher, keyBreakdownEnded+s.Task.String())
		if err != nil || (due != nil && ended == nil) {
			return err == nil, err
		}
	}
	return false, nil
}

// finish closes the requests whose tasks have ended. A task that is
// done and whose issues are written takes the label off its Feature; one that
// failed or was dropped leaves it, as does one whose issues were not written.
func (r breakdowns) finish(ctx context.Context) error {
	if r.tracker == nil {
		return nil
	}
	log, err := readBreakdownLog(ctx, r.store)
	if err != nil {
		return err
	}
	var failed error
	for request, s := range log.started {
		if log.closed[request] {
			continue
		}
		if err := r.finishOne(ctx, log, s); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", s.Task, err))
		}
	}
	return failed
}

func (r breakdowns) finishOne(ctx context.Context, log breakdownLog, s breakdownStarted) error {
	task, err := r.store.GetItem(ctx, s.Task)
	if err != nil {
		return err
	}
	written := ""
	if task.Step == flow.StepDone {
		ended, err := r.store.EventByKey(ctx, store.SourceDispatcher, keyBreakdownEnded+s.Task.String())
		if err != nil || ended == nil || r.calls.waits(s.Request) {
			return err
		}
		written = ended.Type
	}
	issue := store.ItemRef{Repo: s.Breakdown.Repo, Number: s.Breakdown.Issue}
	outcome, over := log.end(s, task.Step, written)
	if !over {
		return nil
	}
	if outcome == flow.StepFailed {
		r.log.Warn("the breakdown failed; the label stays", "item", issue.String(), "task", s.Task.String())
	}
	if outcome != requestRemoved {
		return r.close(ctx, s.Request, outcome)
	}
	if err := r.tracker.RemoveBreakdownLabel(ctx, issue, s.Breakdown.Label); err != nil {
		retryRequest(r.log, r.calls, s.Request, "removing the breakdown label failed", issue, err)
		return ctx.Err()
	}
	r.calls.tried(s.Request, nil)
	return r.close(ctx, s.Request, outcome)
}

func (r breakdowns) recordStarted(ctx context.Context, s breakdownStarted) error {
	return recordRequest(ctx, r.store, EventBreakdownStarted, keyBreakdownStarted+s.Request, s)
}

func (r breakdowns) close(ctx context.Context, request, outcome string) error {
	return recordRequest(ctx, r.store, EventBreakdownClosed, keyBreakdownClosed+request,
		requestClosed{Request: request, Outcome: outcome})
}
