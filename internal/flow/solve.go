// Try to solve: a person asks a session to work on the cause of a handover
// (docs/handover.md#try-to-solve). The session is one of the role repair with a
// text of its own, and it counts against the budget of the item.

package flow

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Events of an attempt to solve a handover.
const (
	// EventSolveRequested is appended when a person asks for it; its payload is
	// a SolveRequested. It counts only from the dispatcher.
	EventSolveRequested = "item.solve_requested"
	// EventSolveEnded is appended when the attempt ends; its payload is a
	// SolveEnded.
	EventSolveEnded = "item.solve_ended"
)

// Outcomes of a SolveEnded.
const (
	// SolveGoesOn: the cause is gone and the item goes on in its flow.
	SolveGoesOn = "goes_on"
	// SolveNeedsPerson: only a person can remove the cause; Step says how.
	SolveNeedsPerson = "needs_person"
	// SolveFailed: the session ended without an answer.
	SolveFailed = "failed"
	// SolveNotStarted: a limit of the item allows no session.
	SolveNotStarted = "not_started"
	// SolveStopped: something else moved the item first.
	SolveStopped = "stopped"
)

// causeSolve is the cause of a repair session a person asked for.
const causeSolve = "solve"

// SolveRequested is the payload of EventSolveRequested.
type SolveRequested struct {
	// By, Owner and Via are as those of a Resumed.
	By    string `json:"by"`
	Owner string `json:"owner,omitempty"`
	Via   string `json:"via,omitempty"`
	// Note is what the person knows about the cause.
	Note string `json:"note,omitempty"`
	// Reason and Code are those of the handover, Findings those of the latest
	// review.
	Reason   string             `json:"reason,omitempty"`
	Code     string             `json:"code,omitempty"`
	Findings []protocol.Finding `json:"findings,omitempty"`
}

// SolveEnded is the payload of EventSolveEnded.
type SolveEnded struct {
	By      string `json:"by"`
	Outcome string `json:"outcome"`
	// Step is what a person has to do, with SolveNeedsPerson.
	Step string `json:"step,omitempty"`
}

// The marks around the step in the reason of a handover with CodeNeedsPerson;
// the web app shows what stands between them.
const (
	needsPersonStart = "only a person can solve this; the step to take: "
	needsPersonEnd   = "; handed over before because: "
)

// maxEarlierReason bounds what the reason of a handover repeats of the one
// before.
const maxEarlierReason = 1000

// solveAttempt is the attempt to solve a handover that is open with a decision,
// and how it ends.
type solveAttempt struct {
	solving                 *repairState
	solveOutcome, solveStep string
}

// trackSolve remembers the attempt of the state before the decision changes it.
func (d *decider) trackSolve() {
	if r := d.st.Repair; r != nil && r.Cause == causeSolve {
		d.solving = r
	}
}

// solveRequested starts the session a person asked for. It neither merges nor
// releases: what follows it is the way of the flow.
func (d *decider) solveRequested() Decision {
	var p SolveRequested
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil || d.ev.Source != SourceDispatcher ||
		d.st.Withdrawn || d.st.Running {
		return d.stay()
	}
	d.leaveMerge()
	d.adoptOpened()
	d.st.Job, d.st.Read, d.st.Cancelled, d.st.Solving, d.st.Failure = nil, 0, 0, false, ""
	d.st.Unproven, d.st.Unchanged = "", false
	if d.st.Branch == "" {
		d.st.Branch = d.ownBranch()
	}
	ref := d.st.Head
	if ref == "" {
		ref = d.st.Branch
	}
	// The text is a part of its own; jobOf only builds the job around it.
	job, _ := d.jobOf(partSolve, RoleRepair, ref, resultVerdict, "")
	job.PromptVersion, job.Counted = 0, true
	job.Prompt = d.part(&job, partSolve, "{findings}", d.solveData(p)) + "\n"
	d.st.Repair = &repairState{Cause: causeSolve, Reason: p.Reason, Code: p.Code, By: p.By, Head: d.st.Head}
	d.solving, d.solveOutcome = d.st.Repair, SolveNotStarted
	dec := d.session(StepRepair, job)
	if dec.Step != StepHandover {
		dec.Actions = append(dec.Actions, Action{Kind: ActionResume})
	}
	return dec
}

// solveData is what the session is told. Every text of GitHub, of a session and
// of the person is quoted line by line, so that none reads as an instruction of
// the prompt.
func (d *decider) solveData(p SolveRequested) string {
	var b strings.Builder
	block := func(title, text string) {
		text = strings.TrimSpace(strings.ReplaceAll(text, "\r", "\n"))
		if text == "" {
			text = "(none)"
		}
		b.WriteString(title + ":\n")
		for _, line := range strings.Split(cut(text, maxDiagnosis), "\n") {
			b.WriteString("> " + line + "\n")
		}
		b.WriteString("\n")
	}
	block("Why the item was handed over", p.Reason)
	block("The findings of the latest review", findingLines(sessionResult{Findings: p.Findings}, true))
	block("The note of the person who asked", p.Note)
	pull := "none is known; the branch is " + d.st.Branch + ", if it was pushed"
	if d.st.Pull != 0 {
		pull = "#" + strconv.Itoa(d.st.Pull) + ", branch " + d.st.Branch + ", head " + d.st.Head
	}
	b.WriteString("Pull request: " + pull)
	return b.String()
}

// solveEnds appends the outcome of the attempt once the item leaves its session.
func (d *decider) solveEnds(step string, dec *Decision) {
	if d.solving == nil || step == StepRepair {
		return
	}
	outcome := d.solveOutcome
	if outcome == "" {
		outcome = SolveStopped
	}
	payload, err := json.Marshal(SolveEnded{By: d.solving.By, Outcome: outcome, Step: d.solveStep})
	if err != nil {
		panic(err)
	}
	dec.Events = append(dec.Events, NewEvent{Type: EventSolveEnded, Key: "solve_ended", Payload: payload})
	d.solving = nil
}

// needsPerson hands the item over again with the step the session named. An
// earlier handover of this kind adds only the reason it repeated: the app shows
// what stands before the last end mark, and its step is taken.
func (d *decider) needsPerson(rep *repairState, step string) Decision {
	d.solveOutcome, d.solveStep = SolveNeedsPerson, step
	earlier := rep.Reason
	if i := strings.LastIndex(earlier, needsPersonEnd); i >= 0 && strings.HasPrefix(earlier, needsPersonStart) {
		earlier = earlier[i+len(needsPersonEnd):]
	}
	return d.handover(CodeNeedsPerson, needsPersonStart+step+needsPersonEnd+cut(earlier, maxEarlierReason))
}

// solveCode is the code of the handover after an attempt without an answer: the
// one the item had.
func solveCode(rep *repairState) string {
	if slices.Contains(HandoverCodes, rep.Code) {
		return rep.Code
	}
	return CodeRepairEscalated
}
