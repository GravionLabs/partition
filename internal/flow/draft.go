package flow

import (
	"encoding/json"
	"fmt"
)

// Draft is the flow "draft" v1: one implement session, and its pull request is
// handed over to a person, who reviews and merges it. It starts no review and
// no fix session and never asks for a merge.
//
// A session that failed or lost its lease runs again within the budget. One
// its worker stopped runs again without counting, as in DefaultV2, whose
// priority the sessions have too.
type Draft struct{}

// draftRules is the version of the default flow whose rules for a session the
// draft flow shares: the priority of a job and what a cancelled session gives.
const draftRules = 2

// Name implements Flow.
func (Draft) Name() string { return "draft" }

// Version implements Flow.
func (Draft) Version() int { return 1 }

// Roles implements Flow.
func (Draft) Roles() []string { return []string{RoleImplement} }

// Subscribes implements Flow. The pull request is known only from the result
// that hands the item over, so no event of a pull request matters.
func (Draft) Subscribes() []string {
	return []string{EventItemAccepted, EventJobResult, EventJobLeaseLost}
}

// Decide implements Flow.
func (Draft) Decide(item Item, ev Event, policy Policy) Decision {
	d := &decider{version: draftRules, item: item, ev: ev, policy: policy}
	if item.Step != StepNew && item.Step != StepImplement {
		return d.stay()
	}
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &d.st); err != nil {
			return d.handover(CodeStateUnreadable, "the state of the item cannot be read: "+err.Error())
		}
	}
	switch {
	case item.Step == StepNew && ev.Type == EventItemAccepted:
		return d.accepted()
	case item.Step == StepImplement && ev.Type == EventJobResult:
		return d.draftResult()
	case item.Step == StepImplement && ev.Type == EventJobLeaseLost:
		return d.leaseLost()
	}
	return d.stay()
}

// draftResult follows the result of the implement session: its pull request
// goes to a person, a session that did not succeed runs again.
func (d *decider) draftResult() Decision {
	// A result is written by the store; one from elsewhere is no session's.
	if d.st.Job == nil || d.ev.Source != SourceDispatcher {
		return d.stay()
	}
	var p resultPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil {
		return d.handover(CodeResultUnusable, "the result of the implement session cannot be read")
	}
	if p.Outcome != "succeeded" {
		reason := "the implement session ended " + p.Outcome
		if p.Summary != "" {
			reason += ": " + p.Summary
		}
		if p.Outcome == "cancelled" {
			return d.cancelled(reason)
		}
		if d.item.SessionsUsed >= d.policy.Budget {
			return d.handover(CodeBudgetUsed, fmt.Sprintf("the budget of %d worker sessions is used; last: %s", d.policy.Budget, reason))
		}
		d.st.Cancelled = 0
		return d.session(StepImplement, *d.st.Job)
	}
	var r sessionResult
	if err := json.Unmarshal(p.Result, &r); err != nil {
		return d.handover(CodeResultUnusable, "the result of the implement session cannot be read")
	}
	if r.Number <= 0 || r.HeadCommit == "" {
		return d.handover(CodeResultUnusable, "the implement session named no pull request")
	}
	d.st.Cancelled, d.st.Pull = 0, r.Number
	d.moveHead(r.HeadCommit)
	return d.handover(CodePersonMerges, fmt.Sprintf("a person reviews and merges #%d at %s", r.Number, r.HeadCommit))
}
