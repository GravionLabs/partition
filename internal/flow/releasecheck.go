// The check after a release (#540): a task of KindReleaseCheck tries what was
// published. The release does not wait for it and nothing of it comes back.

package flow

import (
	"encoding/json"
	"strconv"
)

// EventCheckStarted is the answer to ActionStartCheck; its payload is a
// CheckStarted. No version of the flow of a release subscribes to it.
const EventCheckStarted = "release.check_started"

// CheckCause starts the cause of the task of a check, before the number of its
// release.
const CheckCause = "release-check-"

// CheckStarted names the task that checks a release.
type CheckStarted struct {
	Request int64 `json:"request"`
	Task    int   `json:"task"`
}

// ReleaseV2 is the flow of a release, v2: that of v1, and a release that ends
// as released starts the check the release section names.
type ReleaseV2 struct{ Release }

// Version implements Flow.
func (ReleaseV2) Version() int { return 2 }

// Decide implements Flow.
func (r ReleaseV2) Decide(item Item, ev Event, policy Policy) Decision {
	d := r.Release.Decide(item, ev, policy)
	if d.Step != StepReleased || item.Step == StepReleased || policy.Release == nil || policy.Release.Check == "" {
		return d
	}
	var st ReleaseState
	if err := json.Unmarshal(d.State, &st); err != nil {
		return d // the decision wrote it
	}
	commit := st.Merge
	if commit == "" {
		commit = st.Commit
	}
	if commit != "" {
		d.Actions = append(d.Actions, Action{Kind: ActionStartCheck, Head: commit, Name: CheckCause + strconv.Itoa(item.Number)})
	}
	return d
}
