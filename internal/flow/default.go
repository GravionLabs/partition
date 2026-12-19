package flow

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Event types the default flow reacts to or writes. They are the types of
// internal/events and internal/store; the flow does not import those.
const (
	EventItemAccepted    = "item.accepted"
	EventJobResult       = "job.result"
	EventJobLeaseLost    = "job.lease_lost"
	EventPullHeadChanged = "pull_request.head_changed"
	EventChecksCompleted = "checks.completed"
	EventPullClosed      = "pull_request.closed"
	// EventStepChanged is appended with every change of the step.
	EventStepChanged = "item.step_changed"
)

// Steps of the default flow besides StepNew.
const (
	StepImplement = "implement"
	StepReview    = "review"
	StepFix       = "fix"
	StepMerge     = "merge"
	StepHandover  = "handover"
)

// Roles of the sessions of the default flow; the prompts are keyed by them.
const (
	RoleImplement = "implement"
	RoleReview    = "review"
	RoleFix       = "fix"
)

// Result shapes of the protocol the sessions are asked for.
const (
	resultPullRequest = "pull_request"
	resultVerdict     = "verdict"
	resultCommits     = "commits"
)

// Defaults of DefaultPolicy, the rules of ADR 0029 of GravionLabs/skills: at
// most five worker sessions per item, from the fourth on the strong tier.
const (
	DefaultBudget     = 5
	DefaultStrongFrom = 4
	DefaultHarness    = "claude"
	DefaultTier       = "standard"
	DefaultStrongTier = "strong"
)

//go:embed prompts/*.md
var prompts embed.FS

// DefaultPrompts returns the prompts of internal/flow/prompts by role.
func DefaultPrompts() map[string]string {
	out := map[string]string{}
	for _, role := range []string{RoleImplement, RoleReview, RoleFix} {
		data, err := prompts.ReadFile("prompts/" + role + ".md")
		if err != nil {
			panic(err)
		}
		out[role] = string(data)
	}
	return out
}

// DefaultPolicy returns the policy of the default flow for a user and a base
// branch, with the prompts of internal/flow/prompts.
func DefaultPolicy(user, base string) Policy {
	return Policy{
		User: user, Base: base, Harness: DefaultHarness, Tier: DefaultTier, StrongTier: DefaultStrongTier,
		Budget: DefaultBudget, StrongFrom: DefaultStrongFrom, Prompts: DefaultPrompts(),
	}
}

// Default is the flow "default" v1: implement, review, fix and review again
// until a review approves the head, then the merge step. A worker session
// counts against the budget, a review does not; a session the budget does not
// allow is never started, the item is handed over instead.
type Default struct{}

// Name implements Flow.
func (Default) Name() string { return "default" }

// Version implements Flow.
func (Default) Version() int { return 1 }

// Subscribes implements Flow.
func (Default) Subscribes() []string {
	return []string{
		EventItemAccepted, EventJobResult, EventJobLeaseLost,
		EventPullHeadChanged, EventChecksCompleted, EventPullClosed,
	}
}

// defaultState is the state of an item of the default flow.
type defaultState struct {
	RequiredTags []string `json:"required_tags,omitempty"`
	// Branch is the branch of the pull request.
	Branch string `json:"branch,omitempty"`
	Pull   int    `json:"pull,omitempty"`
	// Head is the head commit of the pull request as last seen.
	Head string `json:"head,omitempty"`
	// Checks is the conclusion of the checks of Head; empty while unknown.
	Checks string `json:"checks,omitempty"`
	// Approved is the commit the last approving review approved.
	Approved string `json:"approved,omitempty"`
	// Job is the session in flight, enqueued again when its lease is lost.
	Job *Job `json:"job,omitempty"`
}

// Payloads of the events the default flow reads.
type (
	acceptedPayload struct {
		RequiredTags []string `json:"required_tags"`
	}
	pullPayload struct {
		Pull       int    `json:"pull"`
		Head       string `json:"head"`
		HeadRef    string `json:"head_ref"`
		Conclusion string `json:"conclusion"`
	}
	resultPayload struct {
		Outcome string          `json:"outcome"`
		Result  json.RawMessage `json:"result"`
		Summary string          `json:"summary"`
	}
	sessionResult struct {
		Number     int    `json:"number"`
		Branch     string `json:"branch"`
		HeadCommit string `json:"head_commit"`
		Verdict    string `json:"verdict"`
		Commit     string `json:"commit"`
		Findings   []struct {
			Text string `json:"text"`
			Path string `json:"path"`
			Line int    `json:"line"`
		} `json:"findings"`
	}
)

// decider holds the inputs of one decision.
type decider struct {
	item   Item
	ev     Event
	policy Policy
	st     defaultState
}

// Decide implements Flow.
func (Default) Decide(item Item, ev Event, policy Policy) Decision {
	d := &decider{item: item, ev: ev, policy: policy}
	if item.Step == StepHandover {
		return d.stay()
	}
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &d.st); err != nil {
			return d.handover("the state of the item cannot be read: " + err.Error())
		}
	}
	switch item.Step {
	case StepNew:
		if ev.Type == EventItemAccepted {
			return d.accepted()
		}
	case StepImplement, StepReview, StepFix:
		switch ev.Type {
		case EventJobResult:
			return d.result()
		case EventJobLeaseLost:
			return d.leaseLost()
		}
		return d.pullEvent()
	case StepMerge:
		return d.pullEvent()
	}
	return d.stay()
}

// stay leaves the item as it is.
func (d *decider) stay() Decision { return Decision{Step: d.item.Step} }

// to moves the item to a step with the state and jobs. A change of the step
// is mirrored to the tracker and appended as item.step_changed.
func (d *decider) to(step string, jobs []Job, actions ...Action) Decision {
	state, err := json.Marshal(d.st)
	if err != nil {
		panic(err) // defaultState always marshals
	}
	dec := Decision{Step: step, State: state, Jobs: jobs, Actions: actions}
	if step != d.item.Step {
		dec.Actions = append(dec.Actions, Action{Kind: ActionMirror, Step: step})
		payload, err := json.Marshal(map[string]any{"from": d.item.Step, "to": step, "at": d.ev.Time})
		if err != nil {
			panic(err)
		}
		dec.Events = append(dec.Events, NewEvent{Type: EventStepChanged, Key: "step_changed", Payload: payload})
	}
	return dec
}

// handover hands the item to a person: the final step.
func (d *decider) handover(reason string) Decision {
	d.st.Job = nil
	return d.to(StepHandover, nil, Action{Kind: ActionHandover, Reason: reason})
}

// user is the user the jobs of the item run for.
func (d *decider) user() string {
	if d.item.Owner != "" {
		return d.item.Owner
	}
	return d.policy.User
}

// session enqueues a session and moves to the step. A counted session the
// budget does not allow hands the item over instead; from StrongFrom on a
// counted session runs on the strong tier.
func (d *decider) session(step string, job Job) Decision {
	if job.Counted {
		if d.item.SessionsUsed >= d.policy.Budget {
			return d.handover(fmt.Sprintf("the budget of %d worker sessions is used; the next %s session is not started",
				d.policy.Budget, job.Role))
		}
		job.Tier = d.policy.Tier
		if d.item.SessionsUsed+1 >= d.policy.StrongFrom {
			job.Tier = d.policy.StrongTier
		}
	}
	d.st.Job = &job
	return d.to(step, []Job{job})
}

// job builds a session of a role with the prompt of the policy.
func (d *decider) job(role, ref, resultSchema, findings string) (Job, bool) {
	text, ok := d.policy.Prompts[role]
	if !ok || strings.TrimSpace(text) == "" {
		return Job{}, false
	}
	pull := ""
	if d.st.Pull > 0 {
		pull = strconv.Itoa(d.st.Pull)
	}
	prompt := strings.NewReplacer(
		"{repo}", d.item.Repo, "{item}", strconv.Itoa(d.item.Number), "{base}", d.policy.Base,
		"{branch}", d.st.Branch, "{pull}", pull, "{head}", d.st.Head, "{findings}", findings,
	).Replace(text)
	return Job{
		Role: role, Prompt: prompt, Ref: ref, Base: d.policy.Base, Tier: d.policy.Tier,
		Harness: d.policy.Harness, ResultSchema: resultSchema, RequiredTags: d.st.RequiredTags,
		User: d.user(), Counted: role != RoleReview,
	}, true
}

// start enqueues a session of a role, or hands over when the policy has no
// prompt for it.
func (d *decider) start(step, role, ref, resultSchema, findings string) Decision {
	job, ok := d.job(role, ref, resultSchema, findings)
	if !ok {
		return d.handover("the policy has no prompt for the " + role + " session")
	}
	if role == RoleReview {
		job.Tier = d.policy.StrongTier
	}
	return d.session(step, job)
}

func (d *decider) review() Decision {
	return d.start(StepReview, RoleReview, d.st.Head, resultVerdict, "")
}

func (d *decider) fix(findings string) Decision {
	return d.start(StepFix, RoleFix, d.st.Branch, resultCommits, findings)
}

func (d *decider) accepted() Decision {
	var p acceptedPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil {
		return d.stay()
	}
	d.st = defaultState{RequiredTags: p.RequiredTags, Branch: fmt.Sprintf("agent/%d-delivery", d.item.Number)}
	return d.start(StepImplement, RoleImplement, d.st.Branch, resultPullRequest, "")
}

// leaseLost enqueues the session in flight again; it counts as a new one.
func (d *decider) leaseLost() Decision {
	if d.st.Job == nil {
		return d.stay()
	}
	return d.session(d.item.Step, *d.st.Job)
}

func (d *decider) result() Decision {
	if d.st.Job == nil {
		return d.stay()
	}
	role := d.st.Job.Role
	var p resultPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil {
		return d.handover("the result of the " + role + " session cannot be read")
	}
	if p.Outcome != "succeeded" {
		reason := "the " + role + " session ended " + p.Outcome
		if p.Summary != "" {
			reason += ": " + p.Summary
		}
		return d.handover(reason)
	}
	var r sessionResult
	if err := json.Unmarshal(p.Result, &r); err != nil {
		return d.handover("the result of the " + role + " session cannot be read")
	}
	d.st.Job = nil
	switch role {
	case RoleImplement:
		if r.Number <= 0 || r.HeadCommit == "" {
			return d.handover("the implement session named no pull request")
		}
		d.st.Pull = r.Number
		d.moveHead(r.HeadCommit)
		return d.review()
	case RoleFix:
		if r.HeadCommit == "" {
			return d.handover("the fix session named no head commit")
		}
		d.moveHead(r.HeadCommit)
		return d.review()
	case RoleReview:
		return d.verdict(r)
	}
	return d.handover("a result of an unknown session " + role)
}

// verdict follows a review: changes give a fix; an approval of the head gives
// the merge step unless the checks of the head failed; an approval of an
// older commit gives a review of the head.
func (d *decider) verdict(r sessionResult) Decision {
	switch r.Verdict {
	case "changes":
		var b strings.Builder
		for _, f := range r.Findings {
			b.WriteString("- ")
			if f.Path != "" {
				b.WriteString(f.Path)
				if f.Line > 0 {
					b.WriteString(":" + strconv.Itoa(f.Line))
				}
				b.WriteString(": ")
			}
			b.WriteString(f.Text + "\n")
		}
		if b.Len() == 0 {
			b.WriteString("- the review asked for changes and named none\n")
		}
		return d.fix(b.String())
	case "approve":
		d.st.Approved = r.Commit
		facts := Facts{Head: d.st.Head, Checks: d.st.Checks, Approved: d.st.Approved}
		if ok, _, _ := CheckGates([]string{GateApprovedCommit}, facts); !ok {
			return d.review()
		}
		if d.st.Checks != "" && d.st.Checks != "success" {
			return d.fix("- the checks of " + d.st.Head + " ended " + d.st.Checks + "\n")
		}
		return d.to(StepMerge, nil, Action{
			Kind: ActionMerge, Pull: d.st.Pull, Head: d.st.Head, Gates: []string{GateChecksGreen, GateApprovedCommit},
		})
	}
	return d.handover("the review gave no verdict")
}

// moveHead records a new head; its checks are not known yet.
func (d *decider) moveHead(head string) {
	if head != d.st.Head {
		d.st.Head, d.st.Checks = head, ""
	}
}

// pullEvent follows the pull request of the item: a new head, its checks and
// a close without a merge. Events of another pull request are skipped.
func (d *decider) pullEvent() Decision {
	var p pullPayload
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil || d.st.Pull == 0 || p.Pull != d.st.Pull {
		return d.stay()
	}
	switch d.ev.Type {
	case EventPullClosed:
		return d.handover(fmt.Sprintf("pull request #%d was closed without a merge", d.st.Pull))
	case EventPullHeadChanged:
		if p.Head == "" || p.Head == d.st.Head {
			return d.stay()
		}
		d.moveHead(p.Head)
		if p.HeadRef != "" {
			d.st.Branch = p.HeadRef
		}
		if d.item.Step == StepMerge {
			return d.review()
		}
		return d.to(d.item.Step, nil)
	case EventChecksCompleted:
		if p.Head != d.st.Head || p.Conclusion == d.st.Checks {
			return d.stay()
		}
		d.st.Checks = p.Conclusion
		if d.item.Step == StepMerge && p.Conclusion != "success" {
			return d.fix("- the checks of " + d.st.Head + " ended " + p.Conclusion + "\n")
		}
		return d.to(d.item.Step, nil)
	}
	return d.stay()
}
