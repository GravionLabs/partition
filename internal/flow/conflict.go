package flow

import (
	"encoding/json"
	"fmt"
	"strings"
)

// conflictJob builds the fix session that solves the conflict the findings name.
// Its text is the stored partConflict, else a fix prompt the policy has of its
// own, also a stored one, else the built-in partConflict.
func (d *decider) conflictJob(findings string) (Job, bool) {
	text, version := d.policy.Prompt(RoleFix), d.policy.PromptVersions[RoleFix]
	if d.policy.Prompts[partConflict] != "" || d.policy.Prompts[RoleFix] == "" && strings.TrimSpace(text) != "" {
		text, version = d.policy.part(partConflict), d.policy.PromptVersions[partConflict]
	}
	job, ok := d.jobOf(text, RoleFix, d.st.Branch, resultCommits, findings)
	job.PromptVersion = version
	return job, ok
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

// reviewScope tells a review what the flow takes care of itself, and
// what an earlier review approved already.
func (d *decider) reviewScope(job *Job) string {
	text := d.part(job, partReviewConflict) + "\n"
	if d.st.Settled != "" {
		text += "\n" + d.part(job, partReviewAfterConflict, "{commit}", d.st.Settled) + "\n"
	}
	return text
}

// pullRead follows the answer to the read before a review: a conflict is
// solved first. A read without an answer does not hold up the review; the
// read before the merge finds the conflict then.
func (d *decider) pullRead() Decision {
	var r PullRead
	if err := json.Unmarshal(d.ev.Payload, &r); err != nil || d.ev.Source != SourceDispatcher ||
		d.st.Read == 0 || r.Request != d.st.Read || r.Pull != d.st.Pull {
		return d.stay()
	}
	d.st.Read = 0
	// Right after a push the read may still find the head before it, and a new
	// head may have come since: a conflict counts only for the head the review
	// is meant for. A head the flow does not know yet comes with its event.
	if r.Conflict && r.Head == d.st.Head {
		return d.solveConflict()
	}
	return d.startReview()
}
