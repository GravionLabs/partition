package flow_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// Notes change no decision: a verdict with them is followed as one without, and
// no later session is told of them.
func TestNotesChangeNoDecisionAndReachNoSession(t *testing.T) {
	const notes = `,"notes":[{"text":"Rename the helper.","path":"sum.go"}]}`
	withNotes := func(result string) string { return strings.TrimSuffix(result, "}") + notes }
	decide := func(result string) flow.Decision {
		r, _ := newRunOf(t, flow.DefaultV18{}, narrowPolicy())
		r.implemented("")
		r.reviewed()
		return r.result(result)
	}
	for name, result := range map[string]string{
		"approve": approves(commitA),
		"changes": sendsBack(commitA, "the sum is off by one"),
	} {
		if got, want := decide(withNotes(result)), decide(result); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: with notes %+v, without %+v", name, got, want)
		}
	}

	r, _ := newRunOf(t, flow.DefaultV18{}, narrowPolicy())
	r.implemented("")
	r.reviewed()
	fix := job(t, r.result(withNotes(sendsBack(commitA, "the sum is off by one"))), flow.RoleFix)
	for role, prompt := range map[string]string{"fix": fix.Prompt, "review": r.fixed(commitB).Prompt} {
		if !strings.Contains(prompt, "the sum is off by one") || strings.Contains(prompt, "Rename the helper") {
			t.Errorf("the prompt of the %s:\n%s", role, prompt)
		}
	}
}

func TestATrialReportsEachPointAndAShortSummary(t *testing.T) {
	policy := flow.Policy{PromptsAtJob: true}
	holds(t, "the prompt of acceptance", policy.Prompt(flow.KindAcceptance), "one entry per point you tried",
		`"items": [{"item"`, `"main_path": {"result"`, "`works` for works, `fails` for does not work and `untried` for could not be tried",
		"at most three sentences")
	holds(t, "the prompt of candidate", policy.Prompt(flow.KindCandidate), "at most three sentences")
}
