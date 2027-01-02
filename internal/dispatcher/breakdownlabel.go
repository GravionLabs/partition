// The breakdown label: a breakdown.requested in the log starts a task of the
// kind breakdown once nothing holds it back; once its issues are written, the
// label comes off the Feature. What was started and what is over is in the log.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
// label off: *github.Issues and *github.Client together are one.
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
	latest map[planIssue]string
	// started are the records of the started tasks by the key of their request,
	// closed the keys of the requests that are over.
	started map[string]breakdownStarted
	closed  map[string]bool
}

func (r *Reactor) breakdownLog(ctx context.Context) (breakdownLog, error) {
	log := breakdownLog{latest: map[planIssue]string{}, started: map[string]breakdownStarted{}, closed: map[string]bool{}}
	var err error
	if log.requests, err = r.store.RepoEventsSince(ctx, events.SourceGitHub, events.BreakdownRequested, time.Time{}); err != nil || len(log.requests) == 0 {
		return log, err
	}
	log.asked = make([]events.Breakdown, len(log.requests))
	for i, ev := range log.requests {
		if err := json.Unmarshal(ev.Payload, &log.asked[i]); err != nil {
			return log, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		log.latest[planIssue{log.asked[i].Repo, log.asked[i].Issue}] = ev.Key
	}
	started, _, err := r.planKeys(ctx, EventBreakdownStarted)
	if err != nil {
		return log, err
	}
	for _, payload := range started {
		var s breakdownStarted
		if err := json.Unmarshal(payload, &s); err != nil {
			return log, fmt.Errorf("%s: %w", EventBreakdownStarted, err)
		}
		log.started[s.Request] = s
	}
	closed, _, err := r.planKeys(ctx, EventBreakdownClosed)
	for key := range closed {
		log.closed[strings.TrimPrefix(key, keyBreakdownClosed)] = true
	}
	return log, err
}

// breakdownsRoutine writes the issues of the done breakdowns, starts those that
// are asked for and closes the requests of those that have ended. The writes
// and the calls about the label have waits of their own.
func (r *Reactor) breakdownsRoutine() routine {
	writes, labels := newCallRetries(r.now), newCallRetries(r.now)
	return routine{name: "breakdowns", every: r.sweep, onEvent: true, run: func(ctx context.Context) error {
		return errors.Join(r.writeBreakdowns(ctx, writes), r.startBreakdowns(ctx, labels), r.finishBreakdowns(ctx, labels))
	}}
}

// startBreakdowns starts the task of the latest request of each Feature that
// has none. The request is the cause, so one request starts one task. A request
// that is held back stays open and is looked at again at the next pass.
func (r *Reactor) startBreakdowns(ctx context.Context, calls callRetries) error {
	if r.labels == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	log, err := r.breakdownLog(ctx)
	if err != nil || len(log.requests) == 0 {
		return err
	}
	var failed error
	for i, ev := range log.requests {
		p := log.asked[i]
		_, started := log.started[ev.Key]
		if started || log.closed[ev.Key] || log.latest[planIssue{p.Repo, p.Issue}] != ev.Key ||
			!set.Accepting(p.Repo) || set.BreakdownLabel(p.Repo) == "" {
			continue
		}
		if err := r.startBreakdown(ctx, calls, log, ev.Key, p); err != nil {
			failed = errors.Join(failed, fmt.Errorf("breaking down %s#%d: %w", p.Repo, p.Issue, err))
		}
	}
	return failed
}

func (r *Reactor) startBreakdown(ctx context.Context, calls callRetries, log breakdownLog, request string, p events.Breakdown) error {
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
	running, err := r.breakdownGoesOn(ctx, log, p)
	if err != nil {
		return err
	}
	if running {
		return r.closeBreakdown(ctx, request, breakdownRunning)
	}
	// A pause, another breakdown of the repository and the cost limits hold it.
	code, _, err := rhythmBlocked(ctx, r.store, limitReadsOf(r.store), rhythmState{tasks: tasks}, flow.KindBreakdown, p.Repo, r.now())
	if err != nil || code != "" || calls.waits(request) {
		return err
	}
	feature, err := r.labels.BreakdownFeature(ctx, issue, p.Label)
	if errors.Is(err, github.ErrNotAsked) {
		return r.closeBreakdown(ctx, request, breakdownNotAsked)
	}
	if err != nil {
		r.retryLabel(calls, request, "reading the Feature of a breakdown failed", issue, err)
		return ctx.Err()
	}
	calls.tried(request, nil)
	task, _, err := StartTask(ctx, r.store, r.flows, TaskRequest{
		Kind: flow.KindBreakdown, Repo: p.Repo, Cause: request, Input: BreakdownInput(feature), Now: r.now,
	})
	if err != nil {
		return err
	}
	r.log.Info("breakdown started", "item", issue.String(), "task", task.String())
	return r.recordStarted(ctx, breakdownStarted{Request: request, Breakdown: p, Task: task})
}

// breakdownGoesOn reports whether a task of an earlier request of the Feature
// has not ended or its issues are still to be written.
func (r *Reactor) breakdownGoesOn(ctx context.Context, log breakdownLog, p events.Breakdown) (bool, error) {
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

// finishBreakdowns closes the requests whose tasks have ended. A task that is
// done and whose issues are written takes the label off its Feature; one that
// failed or was dropped leaves it, as does one whose issues were not written.
func (r *Reactor) finishBreakdowns(ctx context.Context, calls callRetries) error {
	if r.labels == nil {
		return nil
	}
	log, err := r.breakdownLog(ctx)
	if err != nil {
		return err
	}
	var failed error
	for request, s := range log.started {
		if log.closed[request] {
			continue
		}
		if err := r.finishBreakdown(ctx, calls, log, s); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", s.Task, err))
		}
	}
	return failed
}

func (r *Reactor) finishBreakdown(ctx context.Context, calls callRetries, log breakdownLog, s breakdownStarted) error {
	task, err := r.store.GetItem(ctx, s.Task)
	if err != nil {
		return err
	}
	issue := store.ItemRef{Repo: s.Breakdown.Repo, Number: s.Breakdown.Issue}
	switch task.Step {
	case flow.StepFailed:
		r.log.Warn("the breakdown failed; the label stays", "item", issue.String(), "task", s.Task.String())
		return r.closeBreakdown(ctx, s.Request, task.Step)
	case flow.StepDropped:
		return r.closeBreakdown(ctx, s.Request, task.Step)
	case flow.StepDone:
	default:
		return nil
	}
	ended, err := r.store.EventByKey(ctx, store.SourceDispatcher, keyBreakdownEnded+s.Task.String())
	if err != nil || ended == nil || calls.waits(s.Request) {
		return err
	}
	if ended.Type != EventBreakdownWritten {
		return r.closeBreakdown(ctx, s.Request, planKept)
	}
	// The label is that of a newer request: one with its own task, or one that
	// is held back and still waits for it.
	latest := log.latest[planIssue{issue.Repo, issue.Number}]
	if _, started := log.started[latest]; latest != s.Request && (started || !log.closed[latest]) {
		return r.closeBreakdown(ctx, s.Request, planSuperseded)
	}
	if err := r.labels.RemoveBreakdownLabel(ctx, issue, s.Breakdown.Label); err != nil {
		r.retryLabel(calls, s.Request, "removing the breakdown label failed", issue, err)
		return ctx.Err()
	}
	calls.tried(s.Request, nil)
	return r.closeBreakdown(ctx, s.Request, planRemoved)
}

// retryLabel makes the next call for a request wait, longer each time.
func (r *Reactor) retryLabel(calls callRetries, request, what string, issue store.ItemRef, err error) {
	calls.tried(request, err)
	r.log.Warn(what, "item", issue.String(), "error", err)
}

func (r *Reactor) recordStarted(ctx context.Context, s breakdownStarted) error {
	return r.appendPlan(ctx, EventBreakdownStarted, keyBreakdownStarted+s.Request, s)
}

func (r *Reactor) closeBreakdown(ctx context.Context, request, outcome string) error {
	return r.appendPlan(ctx, EventBreakdownClosed, keyBreakdownClosed+request,
		planClosed{Request: request, Outcome: outcome})
}
