package flow_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// Point 4 of ADR 0017, proposed: no setting lets a release reach the default branch
// without the approval of a person. The test drives a release with every
// combination of its settings, each empty or set, on the way where all goes
// well. The settings are read from the type, so a new one is covered, or
// fails here when the test does not know how to set it.
func TestNoReleaseSettingMergesWithoutTheApprovalOfAPerson(t *testing.T) {
	fields := reflect.TypeFor[flow.ReleaseSettings]()
	for combination := range 1 << fields.NumField() {
		var settings flow.ReleaseSettings
		for i := range fields.NumField() {
			if combination&(1<<i) == 0 {
				continue
			}
			switch v := reflect.ValueOf(&settings).Elem().Field(i); v.Interface().(type) {
			case string:
				v.SetString("release")
			case bool:
				v.SetBool(true)
			case []string:
				v.Set(reflect.ValueOf([]string{"linux"}))
			default:
				t.Fatalf("the test cannot set %s of the release settings", fields.Field(i).Name)
			}
		}
		for _, f := range []flow.Flow{flow.Release{}, flow.ReleaseV2{}} {
			policy := flow.DefaultPolicy("owner", "release/next")
			policy.Release = &settings
			r := &releaseDrive{t: t, flow: f, policy: policy, step: flow.StepNew,
				now: time.Date(2030, 1, 2, 9, 0, 0, 0, time.UTC)}
			r.send("dispatcher", flow.EventReleaseRequested, nil)
			r.settle()
			// What is no approval of the waiting candidate by the dispatcher.
			r.send("github", flow.EventReleaseApprove, flow.ReleaseApproval{User: "owner", Commit: commitA})
			r.send("dispatcher", flow.EventReleaseApprove, flow.ReleaseApproval{User: "owner", Commit: commitB})
			r.send("dispatcher", flow.EventReleaseContinue, nil)
			r.settle()
			if r.step != flow.StepApproval || r.merges != 0 {
				t.Fatalf("v%d %+v without an approval: %s, %d merges", f.Version(), settings, r.step, r.merges)
			}
			r.send("dispatcher", flow.EventReleaseApprove, flow.ReleaseApproval{User: "owner", Commit: commitA})
			if r.merges != 1 {
				t.Fatalf("v%d %+v with an approval: %s, %d merges", f.Version(), settings, r.step, r.merges)
			}
		}
	}
}

// releaseDrive answers what a release asks for as the dispatcher does when all
// goes well, and counts the merges it asks for.
type releaseDrive struct {
	t       *testing.T
	flow    flow.Flow
	policy  flow.Policy
	step    string
	state   json.RawMessage
	now     time.Time
	actions []flow.Action
	merges  int
}

func (r *releaseDrive) send(source, typ string, payload any) {
	r.t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		r.t.Fatal(err)
	}
	r.now = r.now.Add(time.Second)
	d := r.flow.Decide(flow.Item{Repo: "GravionLabs/sandbox", Number: 3, Step: r.step, State: r.state},
		flow.Event{Source: source, Type: typ, Time: r.now, Payload: body}, r.policy)
	r.step = d.Step
	if d.State != nil {
		r.state = d.State
	}
	for _, a := range d.Actions {
		if a.Kind == flow.ActionMergeRelease {
			r.merges++
		}
	}
	r.actions = append(r.actions, d.Actions...)
}

// settle answers the actions until the release waits for its approval or asks
// for nothing more; a few timers of the approval step are part of it.
func (r *releaseDrive) settle() {
	r.t.Helper()
	for range 30 {
		if len(r.actions) == 0 {
			return
		}
		a := r.actions[0]
		r.actions = r.actions[1:]
		switch a.Kind {
		case flow.ActionReadBase:
			r.send("dispatcher", flow.EventBaseRead, flow.BaseRead{Commits: []flow.ReleaseCommit{{Commit: commitA, Checks: "success", Item: 7}}})
		case flow.ActionStartRun:
			r.send("dispatcher", flow.EventRunStarted, flow.RunStarted{Run: &flow.ReleaseRun{ID: 1}})
		case flow.ActionReadRun:
			r.send("dispatcher", flow.EventRunRead, flow.RunRead{Status: "completed", Conclusion: "success",
				Updated: r.now, Candidate: &flow.Candidate{Commit: commitA}})
		case flow.ActionStartTest:
			var st flow.ReleaseState
			if err := json.Unmarshal(r.state, &st); err != nil {
				r.t.Fatal(err)
			}
			r.send("dispatcher", flow.EventTestStarted, flow.TestStarted{Attempt: st.Attempt, Task: 1})
			r.send("dispatcher", flow.EventTestEnded, flow.TestEnded{Attempt: st.Attempt, Task: 1, Step: flow.StepDone,
				Report: &protocol.CandidateReportResult{Commit: commitA}})
		case flow.ActionOpenRelease:
			r.send("dispatcher", flow.EventReleaseOpened, flow.ReleaseOpened{Branch: a.Name, Pull: 5})
		case flow.ActionReadRelease:
			r.send("dispatcher", flow.EventReleaseRead, flow.ReleaseRead{Pull: 5, Head: commitA, Checks: "success"})
		case flow.ActionTimer:
			r.send("dispatcher", flow.EventTimerFired, flow.Timer{Name: a.Name, At: a.At})
		default:
			if !slices.Contains([]string{flow.ActionCloseRelease, flow.ActionStartCheck, flow.ActionMergeRelease}, a.Kind) {
				r.t.Fatalf("no answer for %s", a.Kind)
			}
		}
	}
}
