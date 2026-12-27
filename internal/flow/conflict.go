package flow

import (
	_ "embed" // for conflictPrompt
	"encoding/json"
	"fmt"
	"strings"
)

// conflictPrompt is the default prompt of a fix session that only solves a
// conflict. It is no role: a policy with a fix prompt of its own, also a stored
// one, has that one here too.
//
//go:embed prompts/conflict.md
var conflictPrompt string

// conflictJob builds the fix session that solves the conflict the findings name.
func (d *decider) conflictJob(findings string) (Job, bool) {
	text := d.policy.Prompt(RoleFix)
	if d.policy.Prompts[RoleFix] == "" && strings.TrimSpace(text) != "" {
		text = conflictPrompt
	}
	return d.jobOf(text, RoleFix, d.st.Branch, resultCommits, findings)
}

// conflictOfV1 follows a merge v1 found refused for a conflict: the session
// counts against the budget.
func (d *decider) conflictOfV1() Decision {
	d.leaveMerge()
	d.beginFix(d.st.Head, false)
	job, ok := d.conflictJob("- the pull request conflicts with " + d.policy.Base + "; merge " + d.policy.Base +
		" into " + d.st.Branch + " and resolve the conflict\n")
	if !ok {
		return d.handover(CodeNoPrompt, "the policy has no prompt for the "+RoleFix+" session")
	}
	return d.session(StepFix, job)
}

// solveConflict starts a session that brings the base into the branch. It
// counts against the conflict budget: other merges caused it, not the work.
func (d *decider) solveConflict() Decision {
	d.leaveMerge()
	budget := d.policy.ConflictBudget
	if budget <= 0 {
		budget = DefaultConflictBudget
	}
	if d.st.Conflicts >= budget {
		return d.repair(causeConflict, fmt.Sprintf("conflict: #%d conflicts with %s again after %d sessions that solved conflicts",
			d.st.Pull, d.policy.Base, d.st.Conflicts))
	}
	job, ok := d.conflictJob("- the pull request conflicts with " + d.policy.Base + "; merge " +
		d.policy.Base + " into " + d.st.Branch + " and resolve the conflict. Keep what both sides meant, remove what is there twice after the merge, and change nothing else\n")
	if !ok {
		return d.handover(CodeNoPrompt, "the policy has no prompt for the "+RoleFix+" session")
	}
	job.Counted = false
	d.beginFix(d.st.Head, false)
	d.st.Conflicts++
	d.st.Solving = true
	dec := d.session(StepFix, job)
	payload, err := json.Marshal(map[string]any{"pull": d.st.Pull, "head": d.st.Head, "conflicts": d.st.Conflicts, "budget": budget})
	if err != nil {
		panic(err)
	}
	dec.Events = append(dec.Events, NewEvent{Type: EventConflictSession, Key: "conflict_session", Payload: payload})
	return dec
}
