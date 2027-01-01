package flow_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

var waitNow = time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)

const youngPackage = "acme-flow 2 is younger than the minimum release age"

// timedAt asks for changes whose only finding ends at a time.
func timedAt(until time.Time) string {
	return `{"verdict":"changes","commit":"` + commitA + `","findings":[{"text":"` + youngPackage + `","until":"` + until.Format(time.RFC3339) + `"}]}`
}

// waitingAt is an item of the latest flow whose review has just run.
func waitingAt(t *testing.T, f flow.Flow) *run {
	t.Helper()
	r, _ := newRunOf(t, f, flow.DefaultPolicy("owner", "main"))
	r.now = waitNow
	r.implemented()
	r.reviewed()
	return r
}

// waits expects a wait until a time, with nothing but its timer.
func waits(t *testing.T, r *run, d flow.Decision, until time.Time) {
	t.Helper()
	want := []flow.Action{{Kind: flow.ActionTimer, Name: flow.TimerWait, At: until}}
	if d.Step != flow.StepWait || len(d.Jobs) != 0 || len(d.Actions) != 1 || d.Actions[0].Kind != want[0].Kind ||
		d.Actions[0].Name != want[0].Name || !d.Actions[0].At.Equal(until) {
		t.Fatalf("decision %+v, want only the timer of a wait until %s", d, until)
	}
	if state := string(r.item.State); !strings.Contains(state, youngPackage) || !strings.Contains(state, until.Format(time.RFC3339)) {
		t.Errorf("state %s, want the cause and the time", state)
	}
}

func (r *run) timeIsUp(until time.Time) flow.Decision {
	r.t.Helper()
	r.now = until
	return r.event(flow.EventTimerFired, `{"name":"wait","at":"`+until.Format(time.RFC3339)+`"}`)
}

func handsOver(t *testing.T, d flow.Decision, code string) {
	t.Helper()
	if h := d.Handover(); h == nil || h.Code != code || len(d.Jobs) != 0 {
		t.Fatalf("decision %+v, want the handover %s", d, code)
	}
}

// The case of apmw#108: nothing but the age of a package stands in the way.
func TestAnItemWaitsForACauseThatEnds(t *testing.T) {
	until := waitNow.Add(5 * time.Hour)
	for name, say := range map[string]func(r *run) flow.Decision{
		"a review": func(r *run) flow.Decision { return r.result(timedAt(until)) },
		"a fix": func(r *run) flow.Decision {
			job(t, r.result(changesAt(commitA)), flow.RoleFix)
			return r.result(`{"head_commit":"` + commitA + `","wait":{"until":"` + until.Format(time.RFC3339) + `","cause":"` + youngPackage + `"}}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := waitingAt(t, flow.Default{})
			before := r.item.SessionsUsed
			if name == "a fix" {
				before++ // the fix itself
			}
			waits(t, r, say(r), until)
			if r.item.SessionsUsed != before {
				t.Errorf("%d sessions used, want %d", r.item.SessionsUsed, before)
			}
			r.goesOn(r.timeIsUp(until), commitA)
		})
	}
}

// A used budget does not hand over an item that only has to wait.
func TestAWaitNeedsNoBudget(t *testing.T) {
	until := waitNow.Add(time.Hour)
	r := waitingAt(t, flow.Default{})
	r.policy.Budget = r.item.SessionsUsed
	waits(t, r, r.result(timedAt(until)), until)
}

func TestACauseThatIsStillThereHandsTheItemOver(t *testing.T) {
	until := waitNow.Add(time.Hour)
	r := waitingAt(t, flow.Default{})
	waits(t, r, r.result(timedAt(until)), until)
	r.goesOn(r.timeIsUp(until), commitA)
	handsOver(t, r.result(timedAt(until.Add(time.Hour))), flow.CodeCauseRemains)

	// Given back, the item may wait again.
	r.goesOn(r.event(flow.EventItemResumed, `{}`), commitA)
	waits(t, r, r.result(timedAt(until.Add(time.Hour))), until.Add(time.Hour))
}

func TestTheSettingLimitsTheWait(t *testing.T) {
	for name, c := range map[string]struct {
		hours int
		after time.Duration
		waits bool
	}{
		"the default, at its end": {0, 48 * time.Hour, true},
		"the default, later":      {0, 48*time.Hour + time.Second, false},
		"a shorter setting":       {2, 3 * time.Hour, false},
		"a longer setting":        {72, 60 * time.Hour, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := waitingAt(t, flow.Default{})
			r.policy.WaitLimitHours = c.hours
			d := r.result(timedAt(waitNow.Add(c.after)))
			if c.waits {
				waits(t, r, d, waitNow.Add(c.after))
				return
			}
			handsOver(t, d, flow.CodeWaitTooLong)
		})
	}
}

func TestAPersonEndsTheWaitAtOnce(t *testing.T) {
	r := waitingAt(t, flow.Default{})
	waits(t, r, r.result(timedAt(waitNow.Add(time.Hour))), waitNow.Add(time.Hour))
	r.goesOn(r.event(flow.EventItemResumed, `{}`), commitA)
	// The timer of the wait that ended does nothing.
	if d := r.timeIsUp(waitNow.Add(time.Hour)); len(d.Jobs) != 0 || len(d.Actions) != 0 || d.Step != flow.StepReview {
		t.Errorf("decision %+v, want none", d)
	}
}

func TestANewHeadEndsTheWait(t *testing.T) {
	r := waitingAt(t, flow.Default{})
	r.result(timedAt(waitNow.Add(time.Hour)))
	r.goesOn(r.event(flow.EventPullHeadChanged, `{"pull":12,"head":"`+commitB+`"}`), commitB)
}

// A fix session for red checks runs again after the wait, as it may only have to
// run a job again.
func TestTheFixOfRedChecksRunsAgainAfterTheWait(t *testing.T) {
	until := waitNow.Add(time.Hour)
	r := waitingAt(t, flow.Default{})
	job(t, r.refused(r.result(approves(commitA)), flow.RefusedChecksFailed), flow.RoleFix)
	waits(t, r, r.result(`{"head_commit":"`+commitA+`","wait":{"until":"`+until.Format(time.RFC3339)+`","cause":"`+youngPackage+`"}}`), until)
	job(t, r.timeIsUp(until), flow.RoleFix)
}

func TestWhatIsNotOnlyACauseThatEndsIsFollowedAsEver(t *testing.T) {
	later := waitNow.Add(time.Hour).Format(time.RFC3339)
	for name, findings := range map[string]string{
		"one finding without a time": `{"text":"a","until":"` + later + `"},{"text":"b"}`,
		"a time that is none":        `{"text":"a","until":"tomorrow"}`,
		"a time that is no string":   `{"text":"a","until":5}`,
		"a time that has passed":     `{"text":"a","until":"` + waitNow.Add(-time.Hour).Format(time.RFC3339) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			r := waitingAt(t, flow.Default{})
			job(t, r.result(`{"verdict":"changes","commit":"`+commitA+`","findings":[`+findings+`]}`), flow.RoleFix)
		})
	}
}

func TestOnlyTheLatestVersionAsksForAndKnowsTheWait(t *testing.T) {
	for _, c := range []struct {
		flow flow.Flow
		asks bool
	}{{flow.Default{}, true}, {flow.DefaultV20{}, false}} {
		r, _ := newRunOf(t, c.flow, flow.DefaultPolicy("owner", "main"))
		r.now = waitNow
		r.implemented()
		prompts := []string{job(t, r.reviewed(), flow.RoleReview).Prompt}
		d := r.result(timedAt(waitNow.Add(time.Hour)))
		if waiting := d.Step == flow.StepWait; waiting != c.asks {
			t.Fatalf("v%d: decision %+v", c.flow.Version(), d)
		}
		if !c.asks {
			prompts = append(prompts, job(t, d, flow.RoleFix).Prompt)
		}
		asked := slices.ContainsFunc(prompts, func(p string) bool { return strings.Contains(p, `"wait"`) })
		if asked != c.asks {
			t.Errorf("v%d: asked %t, want %t", c.flow.Version(), asked, c.asks)
		}
	}
	// The fix session is asked too.
	r := waitingAt(t, flow.Default{})
	if p := job(t, r.result(changesAt(commitA)), flow.RoleFix).Prompt; !strings.Contains(p, `"wait"`) {
		t.Errorf("the fix session is not asked:\n%s", p)
	}
}
