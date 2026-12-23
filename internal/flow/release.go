package flow

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// A release is a run of the flow KindRelease for one repository (ADR 0008). It
// runs no session and writes nothing to GitHub in the steps built so far: it
// takes a commit of the base and waits there.

// NameRelease is the name of the flow of a release.
const NameRelease = "release"

// Steps of a release besides StepNew. StepBuilding, StepTesting and
// StepPreparing are reached and not built yet.
const (
	StepChoosing  = "choosing"
	StepBuilding  = "building"
	StepTesting   = "testing"
	StepPreparing = "preparing"
	StepReleased  = "released"
	StepEmpty     = "empty"
	StepStopped   = "stopped"
)

// Event types of a release, all written by the dispatcher.
const (
	// EventReleaseRequested starts a release.
	EventReleaseRequested = "release.requested"
	// EventReleaseStop takes a release back.
	EventReleaseStop = "release.stop_requested"
	// EventBaseRead is the answer to ActionReadBase; its payload is a BaseRead.
	EventBaseRead = "release.base_read"
	// EventReleaseMerged says that a release merged its commit into the
	// default branch; its payload is a ReleaseMerged. No step built so far
	// writes it.
	EventReleaseMerged = "release.merged"
)

// ReleaseBaseWait is the time until a release that waits reads the base again.
const ReleaseBaseWait = 2 * time.Minute

// ReleaseEndSteps returns the final steps of a release.
func ReleaseEndSteps() []string { return []string{StepReleased, StepFailed, StepStopped, StepEmpty} }

// ReleaseSettings are the settings of the section release of a repository.
type ReleaseSettings struct {
	// CandidateWorkflow builds a candidate; empty takes the commit as one.
	CandidateWorkflow string `json:"candidate_workflow,omitempty"`
	// ReleaseWorkflow is followed after the merge; empty ends there.
	ReleaseWorkflow string `json:"release_workflow,omitempty"`
	// Test says that a session tries the candidate.
	Test bool `json:"test"`
	// Faults says who releases the issues of faults: propose.
	Faults string `json:"faults"`
}

// ReleaseCommit is one commit of a base that a release may take.
type ReleaseCommit struct {
	Commit string `json:"commit"`
	// Checks is success or failure as for a base, empty while they are not
	// done.
	Checks string `json:"checks,omitempty"`
	// Item is the item whose pull request was merged with the commit, zero
	// for none.
	Item int `json:"item,omitempty"`
}

// BaseRead is the answer to ActionReadBase.
type BaseRead struct {
	// Request is the position of the event whose decision asked for the read.
	Request int64 `json:"request"`
	// Commits are those of the base that the default branch and the last merged
	// release do not have, the newest first.
	Commits []ReleaseCommit `json:"commits"`
	// Error says why nothing is known.
	Error string `json:"error,omitempty"`
}

// ReleaseMerged is the payload of EventReleaseMerged.
type ReleaseMerged struct {
	Commit string `json:"commit"`
}

// ReleaseState is the state of a release.
type ReleaseState struct {
	// Commit is the one the release took, Items are the items of the release.
	Commit string `json:"commit,omitempty"`
	Items  []int  `json:"items,omitempty"`
	// Waiting says what the release waits for.
	Waiting string `json:"waiting,omitempty"`
	// Reason says why it ended.
	Reason string `json:"reason,omitempty"`
}

// Release is the flow of a release, v1. It stays at version 1 while its parts
// are built: no repository had a release section before.
type Release struct{}

// Name implements Flow.
func (Release) Name() string { return NameRelease }

// Version implements Flow.
func (Release) Version() int { return 1 }

// Roles implements Flow.
func (Release) Roles() []string { return nil }

// Subscribes implements Flow.
func (Release) Subscribes() []string {
	return []string{EventReleaseRequested, EventReleaseStop, EventBaseRead, EventTimerFired}
}

// Decide implements Flow.
func (r Release) Decide(item Item, ev Event, policy Policy) Decision {
	stay := Decision{Step: item.Step}
	// Only the dispatcher says anything about a release.
	if ev.Source != "dispatcher" || slices.Contains(ReleaseEndSteps(), item.Step) {
		return stay
	}
	var st ReleaseState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return r.end(item, ev, ReleaseState{}, StepFailed, "the state of the release cannot be read")
		}
	}
	switch {
	case ev.Type == EventReleaseStop:
		return r.end(item, ev, st, StepStopped, "a person stopped it")
	case ev.Type == EventReleaseRequested && item.Step == StepNew:
		if policy.User == "" || policy.Release == nil {
			return r.end(item, ev, st, StepFailed, "the repository "+item.Repo+" has no release section")
		}
		st.Waiting = "the read of the base"
		return r.to(item, ev, st, StepChoosing, "", Action{Kind: ActionReadBase})
	case ev.Type == EventBaseRead && item.Step == StepChoosing:
		return r.choose(item, ev, policy, st)
	case ev.Type == EventTimerFired && item.Step == StepChoosing:
		var timer Timer
		if err := json.Unmarshal(ev.Payload, &timer); err != nil || timer.Name != TimerBase {
			return stay
		}
		return r.to(item, ev, st, StepChoosing, "", Action{Kind: ActionReadBase})
	}
	return stay
}

// choose takes the newest commit of the base with green checks. Without one
// the release reads the base again later; with no commit at all it is empty.
func (r Release) choose(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	var read BaseRead
	if err := json.Unmarshal(ev.Payload, &read); err != nil {
		return r.end(item, ev, st, StepFailed, "the read of the base cannot be read")
	}
	again := Action{Kind: ActionTimer, Name: TimerBase, At: ev.Time.Add(ReleaseBaseWait).UTC()}
	if read.Error != "" {
		st.Waiting = "a read of the base that works; the last one failed: " + read.Error
		return r.to(item, ev, st, StepChoosing, "", again)
	}
	if len(read.Commits) == 0 {
		st.Waiting = ""
		return r.end(item, ev, st, StepEmpty, "the base holds nothing new")
	}
	green := slices.IndexFunc(read.Commits, func(c ReleaseCommit) bool {
		return c.Checks == "success"
	})
	if green < 0 {
		head := read.Commits[0]
		state := "they are not done"
		if head.Checks == "failure" {
			state = "they failed"
		}
		st.Waiting = fmt.Sprintf("green checks of a new commit of the base; at the head %s %s", short(head.Commit), state)
		return r.to(item, ev, st, StepChoosing, "", again)
	}
	st.Commit = read.Commits[green].Commit
	st.Items = nil
	for _, c := range slices.Backward(read.Commits[green:]) {
		if c.Item > 0 && !slices.Contains(st.Items, c.Item) {
			st.Items = append(st.Items, c.Item)
		}
	}
	if policy.Release == nil {
		return r.end(item, ev, st, StepFailed, "the policy of the release has no release section")
	}
	step := StepPreparing
	switch {
	case policy.Release.CandidateWorkflow != "":
		step = StepBuilding
	case policy.Release.Test:
		step = StepTesting
	}
	st.Waiting = "the step " + step + " is not built yet; end the release with partition release stop"
	return r.to(item, ev, st, step, "")
}

// to is a decision that leaves the release in a step with the actions.
func (Release) to(item Item, ev Event, st ReleaseState, step, reason string, actions ...Action) Decision {
	state, err := json.Marshal(st)
	if err != nil {
		panic(err) // strings and numbers only
	}
	d := Decision{Step: step, State: state, Actions: actions}
	if step != item.Step {
		change := map[string]any{"from": item.Step, "to": step, "at": ev.Time.UTC().Format(time.RFC3339Nano)}
		if reason != "" {
			change["reason"] = reason
		}
		payload, err := json.Marshal(change)
		if err != nil {
			panic(err)
		}
		d.Events = []NewEvent{{Type: EventStepChanged, Key: "step_changed", Payload: payload}}
	}
	return d
}

// end is a decision that ends the release; the reason is in its state and in
// the log.
func (r Release) end(item Item, ev Event, st ReleaseState, step, reason string) Decision {
	st.Waiting, st.Reason = "", reason
	return r.to(item, ev, st, step, reason)
}

// short is the start of a commit id, as people write it.
func short(commit string) string {
	return commit[:min(len(commit), 12)]
}
