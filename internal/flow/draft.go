package flow

import (
	"encoding/json"
	"fmt"
)

// draftFlow is the flow "draft": one implement session, and its pull request is
// handed over to a person, who reviews and merges it. It starts no review and
// no fix session and never asks for a merge.
//
// A session that failed or lost its lease runs again within the budget. One
// its worker stopped runs again without counting, as in Default, whose priority
// the sessions have too. The pull request is known only from the result that
// hands the item over, so no event of a pull request matters.
//
// From v2 on the user of an item can change: EventJobDropped makes the
// dispatcher stop the session of the user before, and it starts anew for the
// user of the item.
var draftFlow = machine{
	steps: []machineStep{
		{Step: Step{Name: StepNew, Kind: StepKindStart}},
		{Step: Step{Name: StepImplement, Kind: StepKindSession, Role: RoleImplement}, prompt: RoleImplement, result: resultPullRequest},
		{Step: stepHandover},
		{Step: stepClosed},
	},
	ways: []machineWay{
		{Transition: mainWay(StepNew, StepImplement, "the item is accepted"), on: EventItemAccepted, rule: "accepted"},
		{Transition: way(StepImplement, StepImplement, "the session did not succeed"), on: EventJobResult, rule: "unsuccessful"},
		{Transition: mainWay(StepImplement, StepHandover, "the session opened a pull request; a person reviews and merges it"), on: EventJobResult, rule: "opened"},
		{Transition: way(StepImplement, StepImplement, "the session lost its lease"), on: EventJobLeaseLost, rule: "lease lost"},
		{Transition: way(StepImplement, StepImplement, "the item has another user"), on: EventJobDropped, rule: "dropped", since: 2},
		// Every rule and an unreadable state may hand over.
		{Transition: trouble(AnyStep, StepHandover, "the flow cannot go on")},
		{Transition: handoverClosed},
	},
	before: []machineBefore{{name: "job of the user", since: 2}},
	rules: map[string]rule{
		"accepted":     (*decider).draftAccepted,
		"unsuccessful": (*decider).draftUnsuccessful,
		"opened":       (*decider).draftOpened,
		"lease lost":   func(d *decider, _ machineStep) (Decision, bool) { return d.leaseLost(), true },
		"dropped":      (*decider).draftDropped,
	},
	prepares: map[string]func(*decider){"job of the user": (*decider).jobOfTheUser},
}

// Draft is the flow "draft" v1.
type Draft struct{}

// Name implements Flow.
func (Draft) Name() string { return "draft" }

// Version implements Flow.
func (Draft) Version() int { return 1 }

// Roles implements Flow.
func (f Draft) Roles() []string { return draftFlow.at(f.Version()).roles() }

// Subscribes implements Flow.
func (f Draft) Subscribes() []string { return draftFlow.at(f.Version()).subscribes() }

// Describe implements Describer.
func (f Draft) Describe() Description { return draftFlow.at(f.Version()).describe() }

// Decide implements Flow.
func (f Draft) Decide(item Item, ev Event, policy Policy) Decision {
	return draftFlow.at(f.Version()).decide(item, ev, policy)
}

// DraftV2 is the flow "draft" v2.
type DraftV2 struct{ Draft }

// Version implements Flow.
func (DraftV2) Version() int { return 2 }

// Subscribes implements Flow.
func (f DraftV2) Subscribes() []string { return draftFlow.at(f.Version()).subscribes() }

// Describe implements Describer.
func (f DraftV2) Describe() Description { return draftFlow.at(f.Version()).describe() }

// Decide implements Flow.
func (f DraftV2) Decide(item Item, ev Event, policy Policy) Decision {
	return draftFlow.at(f.Version()).decide(item, ev, policy)
}

// draftAccepted starts the session of the step for the accepted text.
func (d *decider) draftAccepted(to machineStep) (Decision, bool) {
	if !d.accept() {
		return Decision{}, false
	}
	job, ok := d.jobOf(d.policy.Prompt(to.prompt), to.Role, d.st.Branch, to.result, "")
	if !ok {
		return d.handover(CodeNoPrompt, "the policy has no prompt for the "+to.Role+" session"), true
	}
	return d.session(to.Name, job), true
}

// draftUnsuccessful runs a session again that did not succeed.
func (d *decider) draftUnsuccessful(to machineStep) (Decision, bool) {
	var p resultPayload
	if !d.ownSession() || json.Unmarshal(d.ev.Payload, &p) != nil || p.Outcome == "succeeded" {
		return Decision{}, false
	}
	reason := "the " + to.Role + " session ended " + p.Outcome
	if p.Summary != "" {
		reason += ": " + p.Summary
	}
	if p.Outcome == "cancelled" {
		return d.cancelled(reason), true
	}
	if d.item.SessionsUsed >= d.policy.Budget {
		return d.handover(CodeBudgetUsed, fmt.Sprintf("the budget of %d worker sessions is used; last: %s", d.policy.Budget, reason)), true
	}
	d.st.Cancelled = 0
	return d.session(to.Name, *d.st.Job), true
}

// draftOpened hands the pull request of the session to a person.
func (d *decider) draftOpened(machineStep) (Decision, bool) {
	if !d.ownSession() {
		return Decision{}, false
	}
	var p resultPayload
	var r sessionResult
	if json.Unmarshal(d.ev.Payload, &p) != nil || json.Unmarshal(p.Result, &r) != nil {
		return d.handover(CodeResultUnusable, "the result of the "+d.st.Job.Role+" session cannot be read"), true
	}
	if r.Number <= 0 || r.HeadCommit == "" {
		return d.handover(CodeResultUnusable, "the "+d.st.Job.Role+" session named no pull request"), true
	}
	d.st.Cancelled, d.st.Pull = 0, r.Number
	d.moveHead(r.HeadCommit)
	return d.handover(CodePersonMerges, fmt.Sprintf("a person reviews and merges #%d at %s", r.Number, r.HeadCommit)), true
}

// draftDropped starts the session anew that was dropped for the user before.
// That does not count, as the one it replaces did.
func (d *decider) draftDropped(to machineStep) (Decision, bool) {
	if !d.ownSession() {
		return Decision{}, false
	}
	job := *d.st.Job
	job.Counted = false
	return d.to(to.Name, []Job{job}), true
}

// ownSession says whether the event is the dispatcher's, of the session in
// flight: one from elsewhere is no session's.
func (d *decider) ownSession() bool { return d.st.Job != nil && d.ev.Source == SourceDispatcher }

// jobOfTheUser makes the session in flight that of the user of the item, so
// whatever runs it again runs it for that user.
func (d *decider) jobOfTheUser() {
	if d.st.Job != nil {
		d.st.Job.User = d.user()
	}
}
