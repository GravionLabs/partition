package flow

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/protocol"
)

// StepWait is the step of an item that waits for a cause that ends by itself at
// a known time. It has no session.
const StepWait = "wait"

// TimerWait ends the wait of StepWait.
const TimerWait = "wait"

// DefaultWaitLimitHours holds when the policy leaves it out.
const DefaultWaitLimitHours = 48

// maxCause bounds, in characters, what an item keeps of the cause it waits for.
const maxCause = 300

// waiting is what the state of an item keeps of its wait.
type waiting struct {
	Wait *waitState `json:"wait,omitempty"`
	// Waited says that the item has waited once: a cause that is still there
	// hands it over. Giving the item back starts anew.
	Waited bool `json:"waited,omitempty"`
}

// waitState is the wait in progress.
type waitState struct {
	Until time.Time `json:"until"`
	Cause string    `json:"cause"`
	// Job is the fix session for red checks that runs again after the wait;
	// without it the head is reviewed.
	Job *Job `json:"job,omitempty"`
}

// awaitFindings follows a verdict changes whose findings all rest on a cause
// that ends at a time. It reports false when the verdict is followed as ever.
func (d *decider) awaitFindings(r sessionResult) (Decision, bool) {
	if !d.waits() || len(r.Findings) == 0 || (r.Commit != "" && r.Commit != d.st.Head) {
		return Decision{}, false
	}
	var until time.Time
	var cause string
	for _, f := range r.Findings {
		end, ok := f.Until.Time()
		if !ok {
			return Decision{}, false
		}
		if end.After(until) {
			until, cause = end, f.Text
		}
	}
	return d.await(until, cause, nil)
}

// awaitFix follows a fix session that says that only such a cause is left. job
// is its session and solving says that it solved a conflict.
func (d *decider) awaitFix(r sessionResult, job *Job, solving bool) (Decision, bool) {
	var w struct {
		Until protocol.EndTime `json:"until"`
		Cause string           `json:"cause"`
	}
	if !d.waits() || r.HeadCommit == "" || json.Unmarshal(r.Wait, &w) != nil {
		return Decision{}, false
	}
	until, ok := w.Until.Time()
	if !ok {
		return Decision{}, false
	}
	// No verdict asked for the fix of red checks.
	redChecks := !solving && !d.st.FixAsked && d.st.Approved == r.HeadCommit
	d.moveHead(r.HeadCommit)
	if !redChecks {
		job = nil
	}
	return d.await(until, w.Cause, job)
}

// waits says whether the flow knows the wait.
func (d *decider) waits() bool { return d.delivers && !d.ignoresWaits }

// await waits until the cause has ended. A cause that is still there after a
// wait, or that ends later than the policy waits, hands the item over. It
// reports false for a time that has passed before the item ever waited.
func (d *decider) await(until time.Time, cause string, job *Job) (Decision, bool) {
	cause = plainLine(cause, maxCause)
	until = until.UTC()
	said := dataLine(cause, maxCause)
	if said == "" {
		said = "it named no cause"
	}
	hours := d.policy.WaitLimitHours
	if hours <= 0 {
		hours = DefaultWaitLimitHours
	}
	switch {
	case d.st.Waited:
		return d.handover(CodeCauseRemains, fmt.Sprintf(
			"the item has waited once for a cause that ends by itself, and a session says again that one is there until %s: %s",
			until.Format(time.RFC3339), said)), true
	case !until.After(d.ev.Time):
		return Decision{}, false
	case until.After(d.ev.Time.Add(time.Duration(hours) * time.Hour)):
		return d.handover(CodeWaitTooLong, fmt.Sprintf(
			"the cause ends at %s, which is later than the %d hours an item waits: %s", until.Format(time.RFC3339), hours, said)), true
	}
	d.leaveMerge()
	// The sessions that changed nothing could not: they count no more.
	d.st.FixFrom, d.st.FixAsked, d.st.Unchanged = "", false, false
	d.st.Wait = &waitState{Until: until, Cause: cause, Job: job}
	return d.to(StepWait, nil, Action{Kind: ActionTimer, Name: TimerWait, At: until}), true
}

// waited follows an item that waits: the timer ends the wait, a person may end
// it at once, and a new head of the pull request is reviewed without it.
func (d *decider) waited() Decision {
	switch d.ev.Type {
	case EventTimerFired:
		var t Timer
		if json.Unmarshal(d.ev.Payload, &t) != nil || d.st.Wait == nil || t.Name != TimerWait || !t.At.Equal(d.st.Wait.Until) {
			return d.stay()
		}
		job := d.st.Wait.Job
		d.st.Wait, d.st.Waited = nil, true
		if job == nil || d.st.Approved != d.st.Head {
			return d.review()
		}
		d.beginFix(d.st.Head, false)
		return d.session(StepFix, *job)
	case EventItemResumed:
		if d.ev.Source != SourceDispatcher {
			return d.stay()
		}
		d.st.Wait = nil
		return d.resumed()
	}
	head := d.st.Head
	dec := d.pullEvent()
	if d.st.Head != head && dec.Step == StepWait {
		d.st.Wait = nil
		return d.review()
	}
	return dec
}

// waitScope asks a review or fix session to say when what stands in the way
// ends by itself.
func (d *decider) waitScope(job *Job) string {
	if !d.waits() {
		return ""
	}
	return "\n\n" + d.part(job, partWait) + "\n"
}

// plainLine is a text of a session on one line, without control characters and
// cut to a number of characters.
func plainLine(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, text)
	return cut(strings.Join(strings.Fields(text), " "), limit)
}
