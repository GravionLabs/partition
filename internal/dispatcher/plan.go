// The planning tasks (#154). A plan.requested in the log starts a task of the
// kind plan; once the task is done, the plan label comes off the issue. What
// was started and what is over is in the log. The calls to the tracker name the
// issue, never the task (ADR 0006).

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of no item that the planning writes.
const (
	// EventPlanStarted records the task of a request.
	EventPlanStarted = "plan.started"
	// EventPlanClosed records that nothing more follows from a request.
	EventPlanClosed = "plan.closed"
)

// Prefixes of their keys; the key of the plan.requested follows.
const (
	keyPlanStarted = "plan-started/"
	keyPlanClosed  = "plan-closed/"
)

// PlanTracker takes the plan label off an issue.
type PlanTracker interface {
	// RemovePlanLabel removes the label when the title and text of the issue
	// still have the hash, and reports whether it did.
	RemovePlanLabel(ctx context.Context, item store.ItemRef, label, textSHA256 string) (bool, error)
}

type planStarted struct {
	Request string        `json:"request"`
	Plan    events.Plan   `json:"plan"`
	Task    store.ItemRef `json:"task"`
}

// planStore is what the plans need of the store.
type planStore interface {
	repoEventStore
	appendStore
	itemStore
}

// planSettings say which repositories start new tasks.
type planSettings interface{ Accepting(repo string) bool }

// plans is the routine that starts the planning tasks that are asked for and
// closes the requests of those that have ended.
type plans struct {
	store    planStore
	settings func() planSettings
	// tracker takes the label off; nil leaves it.
	tracker   PlanTracker
	startTask func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error)
	log       *slog.Logger
	// calls holds the wait of the removals that failed, by request.
	calls callRetries
}

func (r plans) routine(every time.Duration) routine {
	return routine{name: "plans", every: every, onEvent: true, run: func(ctx context.Context) error {
		return errors.Join(r.start(ctx), r.finish(ctx))
	}}
}

func (r plans) requests(ctx context.Context) ([]store.Event, []events.Plan, map[labeledIssue]string, error) {
	return labelRequests(ctx, r.store, events.PlanRequested, func(p events.Plan) labeledIssue { return labeledIssue{p.Repo, p.Issue} })
}

// planStarts says whether a request starts its task now: it has none, no newer
// one of the issue replaces it, and the repository is not switched off.
func planStarts(started, newest, accepting bool) bool { return !started && newest && accepting }

// planEnd is what ends a request whose task is in the step: requestRemoved takes
// the label off. over is false while the task goes on. A task that failed or was
// dropped leaves the label, and a newer request waits for it.
func planEnd(step string, newest bool) (outcome string, over bool) {
	switch step {
	case flow.StepDone:
		if !newest {
			return requestSuperseded, true
		}
		return requestRemoved, true
	case flow.StepFailed, flow.StepDropped:
		return step, true
	}
	return "", false
}

// start starts the task of the latest request of each issue that has none.
// The request is the cause, so a stop before the record starts no second task.
func (r plans) start(ctx context.Context) error {
	set := r.settings()
	requests, asked, latest, err := r.requests(ctx)
	if err != nil || len(requests) == 0 {
		return err
	}
	started, _, err := requestRecords(ctx, r.store, EventPlanStarted)
	if err != nil {
		return err
	}
	for i, ev := range requests {
		p := asked[i]
		_, has := started[keyPlanStarted+ev.Key]
		if !planStarts(has, latest[labeledIssue{p.Repo, p.Issue}] == ev.Key, set.Accepting(p.Repo)) {
			continue
		}
		task, _, err := r.startTask(ctx, TaskRequest{
			Kind: flow.KindPlan, Repo: p.Repo, Cause: ev.Key, Input: "#" + strconv.Itoa(p.Issue),
		})
		if err != nil {
			return fmt.Errorf("planning %s#%d: %w", p.Repo, p.Issue, err)
		}
		if err := recordRequest(ctx, r.store, EventPlanStarted, keyPlanStarted+ev.Key,
			planStarted{Request: ev.Key, Plan: p, Task: task}); err != nil {
			return err
		}
		r.log.Info("planning started", "item", store.ItemRef{Repo: p.Repo, Number: p.Issue}.String(), "task", task.String())
	}
	return nil
}

// finish closes the requests whose tasks have ended. A task that is done
// takes the plan label off its issue, unless a newer request waits for it; a
// task that failed or was dropped leaves it, and only a change of the text or
// of the label asks again.
func (r plans) finish(ctx context.Context) error {
	_, started, err := requestRecords(ctx, r.store, EventPlanStarted)
	if err != nil || len(started) == 0 {
		return err
	}
	closed, _, err := requestRecords(ctx, r.store, EventPlanClosed)
	if err != nil {
		return err
	}
	_, _, latest, err := r.requests(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, ev := range started {
		var s planStarted
		if err := json.Unmarshal(ev.Payload, &s); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if _, ok := closed[keyPlanClosed+s.Request]; ok {
			continue
		}
		task, err := r.store.GetItem(ctx, s.Task)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		issue := store.ItemRef{Repo: s.Plan.Repo, Number: s.Plan.Issue}
		outcome, over := planEnd(task.Step, latest[labeledIssue{issue.Repo, issue.Number}] == s.Request)
		if !over {
			continue
		}
		if outcome == flow.StepFailed {
			r.log.Warn("planning failed; the label stays", "item", issue.String(), "task", s.Task.String())
		}
		if outcome == requestRemoved {
			if r.tracker == nil || r.calls.waits(s.Request) {
				continue
			}
			removed, err := r.tracker.RemovePlanLabel(ctx, issue, s.Plan.Label, s.Plan.TextSHA256)
			r.calls.tried(s.Request, err)
			if err != nil {
				r.log.Warn("removing the plan label failed", "item", issue.String(), "error", err)
				failed = errors.Join(failed, ctx.Err())
				continue
			}
			if !removed {
				outcome = requestKept
			}
		}
		if err := recordRequest(ctx, r.store, EventPlanClosed, keyPlanClosed+s.Request,
			requestClosed{Request: s.Request, Outcome: outcome}); err != nil {
			return err
		}
	}
	return failed
}
