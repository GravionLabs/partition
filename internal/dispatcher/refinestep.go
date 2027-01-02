// What a refine run does next, decided from what the log holds and the time.
// None of these functions reads or writes anything; the routine refine carries
// out what they say. Beside them stand flow.DecideRun, which ends a run,
// flow.DecideRefined, which writes a version, planRelease, which releases, and
// refineFacts.due, which starts a run.

package dispatcher

import (
	"cmp"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// refineTaskStep is what follows for the task of one issue of a run.
type refineTaskStep string

const (
	// refineTaskOver: its end is recorded.
	refineTaskOver refineTaskStep = "over"
	// refineTaskHeld: it is not started, and is not to be now.
	refineTaskHeld  refineTaskStep = "held"
	refineTaskStart refineTaskStep = "start"
	// refineTaskRuns: it goes on.
	refineTaskRuns refineTaskStep = "runs"
	// refineTaskDrop: it runs for a discarded run.
	refineTaskDrop refineTaskStep = "drop"
	// refineTaskEnd: it has ended, which is to be recorded.
	refineTaskEnd refineTaskStep = "end"
)

// taskStep decides about the task of an issue, nil when there is none.
// accepting says that the repository is switched on.
func (r refineRun) taskStep(issue int, task *store.CauseTask, accepting bool) refineTaskStep {
	_, ended := r.ended[issue]
	switch {
	case ended:
		return refineTaskOver
	case task == nil && (r.discarded || !accepting):
		return refineTaskHeld
	case task == nil:
		return refineTaskStart
	case slices.Contains(flow.TaskSteps(), task.Step):
		return refineTaskEnd
	case r.discarded:
		return refineTaskDrop
	}
	return refineTaskRuns
}

// taskEnd is the record of the task of an issue that ended, with the reason and
// the verdict its events give.
func (r refineRun) taskEnd(issue int, task store.CauseTask, reason, verdict string) refineRecord {
	record := refineRecord{Repo: r.repo, Run: r.number, Issue: issue, Task: task.Ref.String(), Step: task.Step, Reason: reason}
	if task.Step == flow.StepDone {
		record.Verdict = verdict
	} else if reason == "" && task.Step == flow.StepDropped {
		record.Reason = "the task was dropped"
	}
	return record
}

// afterTasks is the type and the record of the event that follows from the ends
// of the tasks, an empty type while none does. running says that a task of the
// run has not ended.
func (r refineRun) afterTasks(running bool) (typ string, record refineRecord) {
	record = refineRecord{Repo: r.repo, Run: r.number}
	switch {
	case r.discarded && running:
		return "", record
	case r.discarded:
		record.Outcome = refineDropped
		return EventRefineClosed, record
	case len(r.ended) < len(r.issues):
		return "", record
	}
	for _, e := range r.ended {
		if e.refined() {
			return EventRefineReady, record
		}
	}
	record.Outcome, record.Reasons = refineNothingLeft, map[int]string{}
	for n, e := range r.ended {
		if e.Verdict == protocol.RefinementClosed {
			e.Reason = "it was closed when its task read it"
		}
		record.Reasons[n] = cmp.Or(e.Reason, e.Step)
	}
	return EventRefineClosed, record
}

// refineAnswerStep is what follows for the answers of a run; the zero one
// waits.
type refineAnswerStep struct {
	// record is the round whose session ended and is to be recorded, 0 for none.
	record int
	// idle says that nothing follows until there is another answer or task.
	idle bool
	// start are the answers the next session is given, none when none starts.
	start []refineReply
}

// answerStep decides what follows from the answers of a run, its tasks on them
// by round and what was recorded of these.
func answerStep(answers []refineReply, tasks map[int]store.CauseTask, answered []refineAnswered, accepting bool,
	now time.Time) refineAnswerStep {
	recorded, tried, worked := map[int]bool{}, map[int64]bool{}, map[int64]bool{}
	for _, a := range answered {
		recorded[a.Round] = true
		for _, id := range a.Comments {
			tried[id] = true
			if !a.Failed {
				worked[id] = true
			}
		}
	}
	for round := 1; round <= len(tasks); round++ {
		task, ok := tasks[round]
		if !ok || recorded[round] {
			continue
		}
		if !slices.Contains(flow.TaskSteps(), task.Step) {
			return refineAnswerStep{}
		}
		return refineAnswerStep{record: round}
	}

	var pending []refineReply
	fresh, last := false, time.Time{}
	for _, a := range answers {
		if worked[a.ID] {
			continue
		}
		pending = append(pending, a)
		fresh = fresh || !tried[a.ID]
		if a.At.After(last) {
			last = a.At
		}
	}
	// After a failed session only a new answer starts the next one.
	if !fresh || len(tasks) >= answerSessions {
		return refineAnswerStep{idle: true}
	}
	// A repository that is switched off starts nothing: the answers wait.
	if now.Sub(last) < answerWait || !accepting {
		return refineAnswerStep{}
	}
	return refineAnswerStep{start: pending}
}

// refineWriteStep is what follows for the direct write of an issue of a run.
type refineWriteStep string

const (
	// refineWriteNone: there is no version, or it is dealt with.
	refineWriteNone refineWriteStep = "none"
	// refineWriteLater: something else comes first.
	refineWriteLater refineWriteStep = "later"
	// refineWriteLook: flow.DecideRefined says whether it is written.
	refineWriteLook refineWriteStep = "look"
)

// writeStep decides whether the version of an issue is looked at for a direct
// write. waits says that its last write failed a short time ago.
func (r refineRun) writeStep(issue int, log refineShown, waits bool) refineWriteStep {
	hasVersion := r.ended[issue].Step == flow.StepDone || log.versions[issue].Text != nil
	switch {
	case !hasVersion || log.writing[issue].done != nil || log.released[issue]:
		return refineWriteNone
	// A release that is not finished writes the issue itself.
	case log.asked[issue] || waits:
		return refineWriteLater
	}
	return refineWriteLook
}

// showDue says whether the collecting issue of a run that was last read at read
// is looked at again. The news that a run was discarded does not wait.
func (r refineRun) showDue(read, now time.Time) bool {
	return r.discarded || now.Sub(read) >= refineStates
}

// saidDiscarded says that nothing is left to write for a discarded run: its
// collecting issue says so, or there is none. Every issue has its version before
// the collecting issue is created, so without a version there is none.
func (r refineRun) saidDiscarded(log refineShown) bool {
	return r.discarded && (log.last != nil && log.last.Discarded || log.collecting == 0 && len(log.versions) == 0)
}

// commentsDue says that the texts of versions are not in the collecting issue
// yet.
func (s refineShown) commentsDue() bool {
	return s.last == nil || s.last.Rounds < len(s.answered)
}

// bodyDue says that the collecting issue does not show the body with the hash.
func (s refineShown) bodyDue(hash string) bool {
	return s.last == nil || s.last.BodySHA256 != hash || s.last.Rounds != len(s.answered)
}
