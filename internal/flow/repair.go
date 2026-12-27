package flow

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Events of the claims of DefaultV5 and of its repair sessions.
const (
	// EventClaimed and EventClaimRefused are the answers to a claim action;
	// their payload is a Claim. They are appended in the transaction of the
	// decision that asked.
	EventClaimed      = "item.claimed"
	EventClaimRefused = "item.claim_refused"
	// EventRepairSession is appended with every repair session; its payload
	// holds the cause, the reason and their number so far.
	EventRepairSession = "item.repair_session"
)

// Claim is the payload of EventClaimed and EventClaimRefused.
type Claim struct {
	// Request is the position of the event whose decision asked for it.
	Request int64  `json:"request"`
	Name    string `json:"name"`
	// Until is when the claim ends by itself.
	Until time.Time `json:"until"`
	// By is the item (owner/name#n) that holds a refused claim.
	By string `json:"by,omitempty"`
}

// ClaimBase is the claim on the red base of a repository: only the item that
// holds it starts a repair session for the base.
const ClaimBase = "base"

// Causes of a repair session.
const (
	causeBase     = "base"
	causeSession  = "session"
	causeMerge    = "merge"
	causeChecks   = "checks"
	causeConflict = "conflict"
)

const (
	// MaxRepairs is the number of repair sessions of an item, also those that
	// run again after a lost lease.
	MaxRepairs = 2
	// maxClaim bounds a claim whose item never gives it back. It is far longer
	// than a repair takes, the wait for a worker included.
	maxClaim = 24 * time.Hour
	// maxDiagnosis bounds what a repair session adds to the reason of a
	// handover, which becomes a comment.
	maxDiagnosis = 4000
)

// DefaultV5 is the flow "default" v5. It decides like v4, except that a repair
// session looks at a technical disturbance before a person does: red checks on
// a red base, a session that failed twice, a merge call that failed for good,
// checks that never finished and a used conflict budget. It gives the item back
// to where it stopped, or hands it over with its diagnosis. It approves no code:
// what it pushed is reviewed.
//
// The step repair is optional; with it off v5 decides like v4.
type DefaultV5 struct{ DefaultV4 }

// Version implements Flow.
func (DefaultV5) Version() int { return 5 }

// Roles implements Flow.
func (f DefaultV5) Roles() []string { return append(f.DefaultV4.Roles(), RoleRepair) }

// OptionalSteps implements OptionalSteps.
func (f DefaultV5) OptionalSteps() []string { return append(f.DefaultV4.OptionalSteps(), StepRepair) }

// Subscribes implements Flow.
func (f DefaultV5) Subscribes() []string {
	return append(f.DefaultV4.Subscribes(), EventClaimed, EventClaimRefused)
}

// Decide implements Flow.
func (f DefaultV5) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// repairState is the disturbance a repair session looks at.
type repairState struct {
	Cause string `json:"cause"`
	// Reason is why the item would have been handed over.
	Reason string `json:"reason"`
	// Head is the head the session started with.
	Head string `json:"head,omitempty"`
	// Stopped is the session that failed twice; Solving says that it solved a
	// conflict.
	Stopped *Job `json:"stopped,omitempty"`
	Solving bool `json:"solving,omitempty"`
	// Waiting says that the merge waited for a red base.
	Waiting bool `json:"waiting,omitempty"`
}

// repairCode is the code of a handover for the reason an item had stopped for,
// by the cause of its repair. The state keeps the cause, so an item in repair
// has its code whatever version wrote the state.
func repairCode(cause string) string {
	switch cause {
	case causeBase:
		return CodeBaseRed
	case causeSession:
		return CodeSessionFailed
	case causeMerge:
		return CodeMergeFailed
	case causeChecks:
		return CodeChecksTimeout
	case causeConflict:
		return CodeConflictBudgetUsed
	}
	return CodeStateUnreadable
}

// mayRepair says whether a repair session for the cause may start.
func (d *decider) mayRepair(cause string) bool {
	return d.version >= 5 && !d.reviewOff() && !slices.Contains(d.policy.StepsOff, StepRepair) &&
		strings.TrimSpace(d.policy.Prompt(RoleRepair)) != "" &&
		d.st.RepairSessions < MaxRepairs && !slices.Contains(d.st.Repaired, cause)
}

// repair starts a repair session for the cause, or hands the item over for the
// reason when none may start.
func (d *decider) repair(cause, reason string) Decision {
	if !d.mayRepair(cause) {
		if d.st.RepairNote != "" {
			reason += "; " + d.st.RepairNote
		}
		return d.handover(repairCode(cause), reason)
	}
	r := &repairState{Cause: cause, Reason: reason, Waiting: !d.st.BaseDeadline.IsZero()}
	switch {
	case cause == causeSession:
		r.Stopped, r.Solving = d.st.Job, d.st.Solving
	case d.st.Failure != "":
		r.Reason += "; last: " + d.st.Failure
	}
	d.leaveMerge()
	d.adoptOpened()
	d.st.Solving, d.st.Failure, d.st.Cancelled, d.st.Read = false, "", 0, 0
	r.Head = d.st.Head
	d.st.Repair = r
	d.st.Repaired = append(d.st.Repaired, cause)
	return d.repairSession()
}

// repairSession enqueues the session for the disturbance of the state. It runs
// detached at the head of the pull request, so a worktree that still holds the
// branch is no obstacle; without a pull request it gets the branch.
func (d *decider) repairSession() Decision {
	ref := d.st.Head
	if ref == "" {
		ref = d.st.Branch
	}
	job, ok := d.job(RoleRepair, ref, resultVerdict, d.disturbance())
	if !ok {
		return d.unrepaired("the policy has no prompt for a repair session")
	}
	d.st.RepairSessions++
	dec := d.session(StepRepair, job)
	payload, err := json.Marshal(map[string]any{
		"cause": d.st.Repair.Cause, "reason": d.st.Repair.Reason, "pull": d.st.Pull, "head": d.st.Head,
		"repairs": d.st.RepairSessions, "budget": MaxRepairs,
	})
	if err != nil {
		panic(err)
	}
	dec.Events = append(dec.Events, NewEvent{Type: EventRepairSession, Key: "repair_session", Payload: payload})
	return dec
}

// disturbance tells a repair session why it runs and what is known.
func (d *decider) disturbance() string {
	r := d.st.Repair
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, "- "+format+"\n", args...) }
	line("why the item stopped: %s", r.Reason)
	if d.st.Pull == 0 {
		line("pull request: none is known; the branch is %s, if it was pushed", d.st.Branch)
	} else {
		line("pull request: #%d, branch %s, head %s", d.st.Pull, d.st.Branch, d.st.Head)
		checks := map[string]string{"": "not finished or not known", "success": "green"}
		state, ok := checks[d.st.Checks]
		if !ok {
			state = "red"
		}
		line("checks of this head as last seen: %s", state)
		if d.st.Approved != "" && d.st.Approved == d.st.Head {
			line("a review approved this head")
		} else {
			line("no review approved this head")
		}
	}
	if r.Stopped != nil {
		fmt.Fprintf(&b, "\nThe %s session that failed had the task below. It is there so that you understand what happened; the task itself is not yours.\n\n%s\n",
			r.Stopped.Role, strings.TrimSpace(r.Stopped.Prompt))
	}
	return b.String()
}

// unrepaired follows a repair session that ended without a verdict: the item is
// handed over for the reason it had stopped for. With a red base it waits
// instead, as without a repair, and the next item may look at the base.
func (d *decider) unrepaired(how string) Decision {
	rep := d.st.Repair
	if rep.Cause != causeBase || d.reviewOff() {
		return d.handover(repairCode(rep.Cause), rep.Reason+"; "+how)
	}
	d.st.Job, d.st.Repair, d.st.Cancelled = nil, nil, 0
	d.st.RepairNote = how
	var free []Action
	if d.st.Held {
		d.st.Held = false
		free = append(free, Action{Kind: ActionRelease, Name: ClaimBase, At: d.ev.Time.UTC()})
	}
	dec := d.goOn(rep, "")
	dec.Actions = append(free, dec.Actions...)
	return dec
}

// repairLost enqueues a repair session again whose lease was lost; it counts as
// a new one.
func (d *decider) repairLost() Decision {
	const lost = "the lease of its repair session was lost"
	if d.reviewOff() || d.st.RepairSessions >= MaxRepairs {
		return d.unrepaired(lost)
	}
	return d.repairSession()
}

// repaired follows the result of a repair session: its verdict, and the faults
// it reported, which hold nothing up.
func (d *decider) repaired(r sessionResult, summary string) Decision {
	report := d.reported(r.Faults)
	dec := d.repairVerdict(r, summary)
	dec.Actions = append(dec.Actions, report...)
	return dec
}

// repairVerdict follows the verdict of a repair session. An approval says go
// on, and nothing about the code: a head no review approved is reviewed.
func (d *decider) repairVerdict(r sessionResult, summary string) Decision {
	rep := d.st.Repair
	if rep == nil {
		return d.handover(CodeRepairUnexpected, "the repair session answers no disturbance")
	}
	var end []Action
	if d.st.Held && rep.Cause == causeBase && (r.Verdict == "approve" || r.Verdict == "changes") {
		// The base was looked at: for the time of a wait no other item starts a
		// session for it.
		end = append(end, Action{Kind: ActionRelease, Name: ClaimBase, At: d.ev.Time.Add(d.baseTimeout()).UTC()})
	}
	var dec Decision
	switch r.Verdict {
	case "approve":
		d.st.Repair = nil
		d.st.RepairNote = "a repair session had given the item back before"
		if summary != "" {
			d.st.RepairNote += ": " + strings.TrimSuffix(summary, ".")
		}
		dec = d.goOn(rep, r.Commit)
	case "changes":
		// The claim runs out by itself: a person has the diagnosis now.
		d.st.Held = false
		text := strings.Join(strings.Fields(strings.ReplaceAll(findingLines(r, false), "\n- ", "; ")), " ")
		if text = strings.TrimPrefix(text, "- "); text == "" {
			text = "it named no finding"
		}
		text = cut(text, maxDiagnosis)
		dec = d.handover(CodeRepairEscalated, rep.Reason+"; a repair session looked at it and a person has to decide: "+strings.TrimSuffix(text, "."))
	default:
		return d.unrepaired("the repair session gave no verdict")
	}
	// A release of the decision itself, at a merge or a handover, comes later
	// and counts.
	dec.Actions = append(end, dec.Actions...)
	return dec
}

// goOn returns the item to where it stopped.
func (d *decider) goOn(rep *repairState, commit string) Decision {
	// An implement session that still has to name its reproduction runs again:
	// its pull request is no reason to go on to the review.
	if d.st.Unreproduced != "" && rep.Stopped != nil && rep.Stopped.Role == RoleImplement {
		return d.session(StepImplement, *rep.Stopped)
	}
	if d.st.Pull == 0 && !d.adoptOpened() {
		// Only an implement session stops without a pull request.
		if rep.Stopped == nil {
			return d.handover(repairCode(rep.Cause), rep.Reason)
		}
		return d.session(StepImplement, *rep.Stopped)
	}
	// A head GitHub reported meanwhile is newer than the one the session began
	// with.
	if commit != "" && rep.Head != "" && commit != rep.Head {
		d.moveHead(commit)
	}
	switch {
	case d.st.Approved != "" && d.st.Approved == d.st.Head:
		if rep.Waiting {
			// The checks of the base may run again: it is waited for anew.
			d.st.BaseDeadline = d.ev.Time.Add(d.baseTimeout()).UTC()
		}
		return d.requestMerge()
	case d.st.Head == rep.Head && rep.Stopped != nil && rep.Solving:
		return d.solveConflict()
	case d.st.Head == rep.Head && rep.Stopped != nil && rep.Stopped.Role == RoleFix:
		return d.session(StepFix, *rep.Stopped)
	}
	return d.review()
}

// baseTimeout is the longest wait for a red base.
func (d *decider) baseTimeout() time.Duration {
	minutes := d.policy.BaseTimeoutMinutes
	if minutes <= 0 {
		minutes = DefaultBaseTimeoutMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// claimBase asks for the claim on the red base.
func (d *decider) claimBase() Action {
	d.st.Claim = d.ev.Position
	return Action{Kind: ActionClaim, Name: ClaimBase, At: d.ev.Time.Add(maxClaim).UTC()}
}

// claimAnswer follows the answer to a claim on the red base: granted, a repair
// session starts; refused, the item waits for the base like before, or is
// handed over when the wait has ended. A claim the item no longer needs is given
// back.
func (d *decider) claimAnswer() Decision {
	var c Claim
	if err := json.Unmarshal(d.ev.Payload, &c); err != nil || d.ev.Source != SourceDispatcher || c.Name != ClaimBase {
		return d.stay()
	}
	if d.st.Claim == 0 || c.Request != d.st.Claim {
		if d.ev.Type == EventClaimed && !d.st.Held {
			return Decision{Step: d.item.Step, Actions: []Action{{Kind: ActionRelease, Name: ClaimBase, At: d.ev.Time.UTC()}}}
		}
		return d.stay()
	}
	d.st.Claim = 0
	if d.ev.Type == EventClaimed {
		d.st.Held = true
		return d.repair(causeBase, d.redBase())
	}
	if d.st.BaseExpired || !d.ev.Time.Before(d.st.BaseDeadline) {
		return d.handover(CodeBaseRed, d.redBase()+"; the repair session of "+c.By+" looked at the base")
	}
	return d.to(StepMerge, nil)
}

// releases gives the claim on the base back when the item leaves the flow for
// now: the next item that finds the base red may look at it. A session that
// still runs keeps it.
func (d *decider) releases(step string) []Action {
	if !d.st.Held || (step != StepMerged && !d.reset && (step != StepHandover || d.st.Running)) {
		return nil
	}
	d.st.Held = false
	return []Action{{Kind: ActionRelease, Name: ClaimBase, At: d.ev.Time.UTC()}}
}
