package flow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// EventTriaged holds the checked fields of a triage, a protocol.Triage. It is
// written by the flow of the task, and nothing after it reads the raw result of
// the session.
const EventTriaged = "task.triaged"

// Triage is the flow "triage" v1, that of the task of the kind KindTriage: one
// session without tools reads the text of a stranger and returns fixed fields.
// An issue gets one session, ever, so whatever ends it without a result ends
// the task as failed: a failed session, a lost lease and a cancelled one. The
// limits of the session are those of Policy.NoTools.
type Triage struct{}

type triageState struct {
	Job      *Job `json:"job,omitempty"`
	Dropping bool `json:"dropping,omitempty"`
	// Offered is TaskRequest.Offered.
	Offered []int            `json:"offered,omitempty"`
	Result  *protocol.Triage `json:"result,omitempty"`
}

// TriageState returns the checked fields of a task of the kind KindTriage, nil
// while there are none.
func TriageState(state json.RawMessage) (*protocol.Triage, error) {
	var st triageState
	if len(state) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(state, &st); err != nil {
		return nil, fmt.Errorf("the state of the task cannot be read: %w", err)
	}
	return st.Result, nil
}

// CheckTriage reads the result of a triage. A value that is not of its list is
// refused; a duplicate that was not offered is dropped, as is a repeated entry.
func CheckTriage(result json.RawMessage, offered []int) (protocol.Triage, error) {
	if err := protocol.ValidateResult(protocol.ResultTriage, result); err != nil {
		return protocol.Triage{}, err
	}
	var r protocol.Triage
	if err := json.Unmarshal(result, &r); err != nil {
		return protocol.Triage{}, errors.New("the result cannot be read")
	}
	duplicates, missing := []int{}, []string{}
	for _, n := range r.Duplicates {
		if slices.Contains(offered, n) && !slices.Contains(duplicates, n) {
			duplicates = append(duplicates, n)
		}
	}
	for _, m := range r.Missing {
		if !slices.Contains(missing, m) {
			missing = append(missing, m)
		}
	}
	r.Duplicates, r.Missing = duplicates, missing
	return r, nil
}

// Name implements Flow.
func (Triage) Name() string { return KindTriage }

// Version implements Flow.
func (Triage) Version() int { return 1 }

// TaskKind implements TaskFlow.
func (Triage) TaskKind() string { return KindTriage }

// Roles implements Flow.
func (Triage) Roles() []string { return []string{KindTriage} }

// Allows implements Restricted: the flow writes nothing, it only takes back its
// own job.
func (Triage) Allows(action string) bool { return action == ActionDropJob }

// Subscribes implements Flow.
func (Triage) Subscribes() []string { return Task{}.Subscribes() }

// Decide implements Flow.
func (f Triage) Decide(item Item, ev Event, policy Policy) Decision {
	stay := Decision{Step: item.Step}
	// Only the dispatcher says anything about a task.
	if ev.Source != SourceDispatcher || (item.Step != StepNew && item.Step != StepRunning) {
		return stay
	}
	var st triageState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return f.to(item, ev, st, StepFailed, "the state of the task cannot be read: "+err.Error())
		}
	}
	if item.Step == StepNew {
		if ev.Type != EventTaskRequested {
			return stay
		}
		return f.begin(item, ev, policy)
	}
	if st.Job == nil {
		return stay
	}
	switch ev.Type {
	case EventTaskDropped:
		st.Dropping = true
		d := f.to(item, ev, st, StepRunning, "")
		d.Actions = []Action{{Kind: ActionDropJob}}
		return d
	case EventJobDropped:
		if !st.Dropping {
			return stay
		}
		return f.to(item, ev, st, StepDropped, "")
	case EventJobLeaseLost:
		if st.Dropping {
			return f.to(item, ev, st, StepDropped, "")
		}
		return f.to(item, ev, st, StepFailed, "the lease of the session was lost, and a triage is not run again")
	case EventJobResult:
		return f.result(item, ev, st)
	}
	return stay
}

// begin asks for the one session of the task.
func (f Triage) begin(item Item, ev Event, policy Policy) Decision {
	var request TaskRequest
	if err := json.Unmarshal(ev.Payload, &request); err != nil {
		return f.to(item, ev, triageState{}, StepFailed, "the request of the task cannot be read")
	}
	if policy.User == "" {
		return f.to(item, ev, triageState{}, StepFailed, "the repository "+item.Repo+" is not configured")
	}
	template := policy.Prompt(KindTriage)
	if template == "" {
		return f.to(item, ev, triageState{}, StepFailed, "the policy has no prompt for "+KindTriage)
	}
	// Without limits the session would be one with tools.
	if policy.NoTools == nil {
		return f.to(item, ev, triageState{}, StepFailed, "the policy has no limits of a session without tools")
	}
	name := "task-" + strconv.Itoa(item.Number)
	branch := "agent/" + name
	// One pass: nothing the input holds is filled in again. A prompt of the
	// configuration that leaves the placeholder out gets the input too.
	prompt := strings.NewReplacer("{repo}", item.Repo, "{item}", name, "{base}", policy.Base, "{ref}", branch,
		"{input}", request.Input).Replace(template)
	if !strings.Contains(prompt, request.Input) {
		prompt = strings.TrimRight(prompt, "\n") + "\n\n" + request.Input + "\n"
	}
	limits := *policy.NoTools
	job := Job{
		Role: KindTriage, Prompt: prompt, PromptVersion: policy.PromptVersions[KindTriage], Ref: branch, Base: policy.Base,
		Tier: policy.Tier, Harness: policy.Harness, ResultSchema: protocol.ResultTriage, NoTools: &limits,
		RequiredTags: request.Needs, User: policy.User, Counted: true, Priority: PriorityTask,
	}
	if o, ok := policy.Roles[KindTriage]; ok {
		if o.Tier != "" {
			job.Tier = o.Tier
		}
		if o.Harness != "" {
			job.Harness = o.Harness
		}
		job.Model = o.Model
	}
	d := f.to(item, ev, triageState{Job: &job, Offered: request.Offered}, StepRunning, "")
	d.Jobs = []Job{job}
	return d
}

// result follows the end of the session.
func (f Triage) result(item Item, ev Event, st triageState) Decision {
	var p resultPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return f.to(item, ev, st, StepFailed, "the result of the session cannot be read")
	}
	if p.Outcome != "succeeded" {
		if st.Dropping && p.Outcome == "cancelled" {
			return f.to(item, ev, st, StepDropped, "")
		}
		reason := "the session ended " + p.Outcome
		if p.Summary != "" {
			reason += ": " + p.Summary
		}
		return f.to(item, ev, st, StepFailed, reason)
	}
	r, err := CheckTriage(p.Result, st.Offered)
	if err != nil {
		// The error quotes the result, which the reason of a step does not.
		return f.to(item, ev, st, StepFailed, "the result of the session is refused: it does not fit result-"+protocol.ResultTriage+".schema.json")
	}
	st.Result = &r
	d := f.to(item, ev, st, StepDone, "")
	payload, err := json.Marshal(r)
	if err != nil {
		panic(err) // strings, numbers and a bool only
	}
	d.Events = append(d.Events, NewEvent{Type: EventTriaged, Key: "triaged", Payload: payload})
	return d
}

// to is a decision that leaves the task in a step; the reason is in the log.
func (Triage) to(item Item, ev Event, st triageState, step, reason string) Decision {
	state, err := json.Marshal(st)
	if err != nil {
		panic(err) // strings and numbers only
	}
	// Task.decision writes the event of the step change, whatever the state.
	d := Task{}.decision(item, ev, taskState{}, step, reason, nil)
	d.State = state
	return d
}

// Describe implements Describer: that of a task.
func (Triage) Describe() Description { return Task{Kind: KindTriage}.Describe() }
