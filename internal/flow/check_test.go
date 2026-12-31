package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// startImplement is the prompt of the implement session of a new item.
func startImplement(t *testing.T, f flow.Flow, policy flow.Policy) string {
	t.Helper()
	d := f.Decide(flow.Item{Repo: "o/r", Number: 7, Step: flow.StepNew},
		flow.Event{Position: 1, Source: flow.SourceDispatcher, Type: flow.EventItemAccepted, Payload: json.RawMessage(`{}`)}, policy)
	if len(d.Jobs) != 1 || d.Jobs[0].Role != flow.RoleImplement {
		t.Fatalf("decision %+v, want an implement session", d)
	}
	return d.Jobs[0].Prompt
}

// A policy with an implement prompt of its own cannot leave the check out,
// and other sessions are not given it.
func TestEveryImplementSessionChecksItsWork(t *testing.T) {
	own := flow.DefaultPolicy("owner", "main")
	own.Prompts[flow.RoleImplement] = "Build #{item}."
	for name, policy := range map[string]flow.Policy{"default": flow.DefaultPolicy("owner", "main"), "own": own} {
		// It stands before the push; a prompt without that section has it at its end.
		prompt := startImplement(t, flow.Default{}, policy)
		at := strings.Index(prompt, "\n## Before you push\n")
		if at < 0 {
			t.Fatalf("%s: the prompt has no check:\n%s", name, prompt)
		}
		check, _, push := strings.Cut(prompt[at:], "\n## Push and open the pull request\n")
		if push != (name == "default") {
			t.Fatalf("%s: the check does not stand before the push:\n%s", name, prompt)
		}
		for _, want := range []string{"## Before you push", "for each acceptance criterion of the issue, the test or the place"} {
			if !strings.Contains(check, want) {
				t.Errorf("%s: the check lacks %q:\n%s", name, want, check)
			}
		}
		// The checks of the pull request are the run of the gate.
		if strings.Contains(check, "Run the gate") {
			t.Errorf("%s: the check still asks for the gate:\n%s", name, check)
		}
		if review := startReview(t, flow.Default{}, policy); strings.Contains(review, "## Before you push") {
			t.Errorf("%s: a review is given the check:\n%s", name, review)
		}
	}
}
