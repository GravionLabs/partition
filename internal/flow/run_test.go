package flow_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

// run is an item that goes through results of a version of the default flow.
type run struct {
	t        *testing.T
	flow     flow.Flow
	item     flow.Item
	policy   flow.Policy
	position int64
	// now is the time of the events.
	now time.Time
}

func newRunOf(t *testing.T, f flow.Flow, policy flow.Policy) (*run, flow.Decision) {
	t.Helper()
	r := &run{t: t, flow: f, policy: policy, item: flow.Item{Repo: "o/r", Number: 7, Step: flow.StepNew}}
	return r, r.event(flow.EventItemAccepted, `{}`)
}

func (r *run) event(typ, payload string) flow.Decision {
	r.t.Helper()
	r.position++
	d := r.flow.Decide(r.item, flow.Event{Position: r.position, Source: flow.SourceDispatcher,
		Type: typ, Time: r.now, Payload: json.RawMessage(payload)}, r.policy)
	if err := flow.Check(r.item, r.policy, d); err != nil {
		r.t.Fatal(err)
	}
	r.item = flow.Apply(r.item, d)
	return d
}

func (r *run) result(result string) flow.Decision {
	r.t.Helper()
	return r.event(flow.EventJobResult, `{"outcome":"succeeded","result":`+result+`}`)
}

// implemented is the result of an implement session.
func (r *run) implemented() flow.Decision {
	r.t.Helper()
	return r.result(`{"number":12,"head_commit":"` + commitA + `"}`)
}

// reviewed answers the read before a review and returns the decision that
// starts it.
func (r *run) reviewed() flow.Decision {
	r.t.Helper()
	return r.reviewedAt(commitA)
}

func (r *run) reviewedAt(head string) flow.Decision {
	r.t.Helper()
	d := r.event(flow.EventPullRead, fmt.Sprintf(`{"request":%d,"pull":12,"head":"%s"}`, r.position, head))
	if len(d.Jobs) != 1 || d.Jobs[0].Role != flow.RoleReview {
		r.t.Fatalf("decision %+v, want a review", d)
	}
	return d
}

func job(t *testing.T, d flow.Decision, role string) flow.Job {
	t.Helper()
	if len(d.Jobs) != 1 || d.Jobs[0].Role != role {
		t.Fatalf("decision %+v, want a %s session", d, role)
	}
	return d.Jobs[0]
}

// refused answers the merge d asks for with a refusal.
func (r *run) refused(d flow.Decision, reason string) flow.Decision {
	r.t.Helper()
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 {
		r.t.Fatalf("no merge: %+v", d)
	}
	return r.event(flow.EventMergeRefused, fmt.Sprintf(`{"request":%d,"pull":12,"reason":%q,"error":"why it is refused"}`, r.position, reason))
}
