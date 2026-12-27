// A session of the flows draft and report is started anew for the user who has
// the item now.

package flow

import (
	"encoding/json"
	"slices"
)

// DraftV2 is the flow "draft" v2: v1, for an item whose user can change. It
// hears of EventJobDropped, so the dispatcher stops the session of the user
// before, and starts it anew for the user of the item.
type DraftV2 struct{ Draft }

// Version implements Flow.
func (DraftV2) Version() int { return 2 }

// Subscribes implements Flow.
func (f DraftV2) Subscribes() []string { return append(f.Draft.Subscribes(), EventJobDropped) }

// Decide implements Flow.
func (f DraftV2) Decide(item Item, ev Event, policy Policy) Decision {
	return decideForUser(f.Draft, item, ev, policy, StepImplement)
}

// ReportV2 is the flow "report" v2: v1 with the rule of DraftV2.
type ReportV2 struct{ Report }

// Version implements Flow.
func (ReportV2) Version() int { return 2 }

// Subscribes implements Flow.
func (f ReportV2) Subscribes() []string { return append(f.Report.Subscribes(), EventJobDropped) }

// Decide implements Flow.
func (f ReportV2) Decide(item Item, ev Event, policy Policy) Decision {
	return decideForUser(f.Report, item, ev, policy, StepInvestigate, StepCheck)
}

// decideForUser decides like prev, with the session in flight being that of the
// user of the item, so whatever runs it again runs it for that user. After
// EventJobDropped in one of the session steps it starts the session anew. That
// does not count, as the one it replaces did.
func decideForUser(prev Flow, item Item, ev Event, policy Policy, sessionSteps ...string) Decision {
	d := &decider{version: draftRules, item: item, ev: ev, policy: policy}
	if len(item.State) > 0 {
		// prev hands over an item whose state cannot be read.
		if err := json.Unmarshal(item.State, &d.st); err != nil {
			return prev.Decide(item, ev, policy)
		}
	}
	if d.st.Job != nil {
		d.st.Job.User = d.user()
		state, err := json.Marshal(d.st)
		if err != nil {
			panic(err) // defaultState always marshals
		}
		item.State = state
	}
	if ev.Type != EventJobDropped {
		return prev.Decide(item, ev, policy)
	}
	if ev.Source != SourceDispatcher || d.st.Job == nil || !slices.Contains(sessionSteps, item.Step) {
		return d.stay()
	}
	job := *d.st.Job
	job.Counted = false
	return d.to(item.Step, []Job{job})
}
