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

// Outcomes of EventPlanClosed.
const (
	planRemoved    = "label_removed"
	planKept       = "label_kept"
	planSuperseded = "superseded"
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

type planClosed struct {
	Request string `json:"request"`
	Outcome string `json:"outcome"`
}

type planIssue struct {
	repo  string
	issue int
}

// planRequests returns the requests of all issues in order, and the key of the
// latest one of each issue.
func (r *Reactor) planRequests(ctx context.Context) ([]store.Event, []events.Plan, map[planIssue]string, error) {
	all, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, events.PlanRequested, time.Time{})
	if err != nil {
		return nil, nil, nil, err
	}
	plans, latest := make([]events.Plan, len(all)), map[planIssue]string{}
	for i, ev := range all {
		if err := json.Unmarshal(ev.Payload, &plans[i]); err != nil {
			return nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		latest[planIssue{plans[i].Repo, plans[i].Issue}] = ev.Key
	}
	return all, plans, latest, nil
}

// planKeys are the keys of the events of a type of the dispatcher, with their
// payloads.
func (r *Reactor) planKeys(ctx context.Context, typ string) (map[string]json.RawMessage, []store.Event, error) {
	all, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
	if err != nil {
		return nil, nil, err
	}
	keys := map[string]json.RawMessage{}
	for _, ev := range all {
		keys[ev.Key] = ev.Payload
	}
	return keys, all, nil
}

// plansRoutine starts the planning tasks that are asked for and closes the
// requests of those that have ended.
func (r *Reactor) plansRoutine() routine {
	calls := newCallRetries(r.now)
	return routine{name: "plans", every: r.sweep, onEvent: true, run: func(ctx context.Context) error {
		return errors.Join(r.startPlans(ctx), r.finishPlans(ctx, calls))
	}}
}

// startPlans starts the task of the latest request of each issue that has none.
// The request is the cause, so a stop before the record starts no second task.
func (r *Reactor) startPlans(ctx context.Context) error {
	ctx, set := r.pin(ctx)
	requests, plans, latest, err := r.planRequests(ctx)
	if err != nil || len(requests) == 0 {
		return err
	}
	started, _, err := r.planKeys(ctx, EventPlanStarted)
	if err != nil {
		return err
	}
	for i, ev := range requests {
		p := plans[i]
		if _, ok := started[keyPlanStarted+ev.Key]; ok || latest[planIssue{p.Repo, p.Issue}] != ev.Key || !set.Accepting(p.Repo) {
			continue
		}
		task, _, err := StartTask(ctx, r.store, r.flows, TaskRequest{
			Kind: flow.KindPlan, Repo: p.Repo, Cause: ev.Key, Input: "#" + strconv.Itoa(p.Issue),
		})
		if err != nil {
			return fmt.Errorf("planning %s#%d: %w", p.Repo, p.Issue, err)
		}
		if err := r.appendPlan(ctx, EventPlanStarted, keyPlanStarted+ev.Key,
			planStarted{Request: ev.Key, Plan: p, Task: task}); err != nil {
			return err
		}
		r.log.Info("planning started", "item", store.ItemRef{Repo: p.Repo, Number: p.Issue}.String(), "task", task.String())
	}
	return nil
}

// finishPlans closes the requests whose tasks have ended. A task that is done
// takes the plan label off its issue, unless a newer request waits for it; a
// task that failed or was dropped leaves it, and only a change of the text or
// of the label asks again.
func (r *Reactor) finishPlans(ctx context.Context, calls callRetries) error {
	_, started, err := r.planKeys(ctx, EventPlanStarted)
	if err != nil || len(started) == 0 {
		return err
	}
	closed, _, err := r.planKeys(ctx, EventPlanClosed)
	if err != nil {
		return err
	}
	_, _, latest, err := r.planRequests(ctx)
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
		outcome := task.Step
		switch task.Step {
		case flow.StepDone:
			if latest[planIssue{issue.Repo, issue.Number}] != s.Request {
				outcome = planSuperseded
				break
			}
			if r.plans == nil || calls.waits(s.Request) {
				continue
			}
			removed, err := r.plans.RemovePlanLabel(ctx, issue, s.Plan.Label, s.Plan.TextSHA256)
			calls.tried(s.Request, err)
			if err != nil {
				r.log.Warn("removing the plan label failed", "item", issue.String(), "error", err)
				failed = errors.Join(failed, ctx.Err())
				continue
			}
			outcome = planKept
			if removed {
				outcome = planRemoved
			}
		case flow.StepFailed:
			r.log.Warn("planning failed; the label stays", "item", issue.String(), "task", s.Task.String())
		case flow.StepDropped:
		default:
			continue
		}
		if err := r.appendPlan(ctx, EventPlanClosed, keyPlanClosed+s.Request,
			planClosed{Request: s.Request, Outcome: outcome}); err != nil {
			return err
		}
	}
	return failed
}

// appendPlan records what was done, also when the context has ended meanwhile.
func (r *Reactor) appendPlan(ctx context.Context, typ, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	return err
}
