package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// startReview is the prompt of the first review of a pull request.
func startReview(t *testing.T, f flow.Flow, policy flow.Policy) string {
	t.Helper()
	item := flow.Item{Repo: "o/r", Number: 7, Step: flow.StepReview, State: json.RawMessage(`{"branch":"b","pull":12,"head":"` + commitA + `","read":9}`)}
	d := f.Decide(item, flow.Event{Position: 10, Source: flow.SourceDispatcher, Type: flow.EventPullRead,
		Payload: json.RawMessage(`{"request":9,"pull":12,"head":"` + commitA + `"}`)}, policy)
	if len(d.Jobs) != 1 || d.Jobs[0].Role != flow.RoleReview {
		t.Fatalf("decision %+v, want a review", d)
	}
	return d.Jobs[0].Prompt
}

// A policy with a review prompt of its own cannot leave the evidence out: the
// flow asks for it, so what the rule judges was always asked for. The request
// holds the shape, for a worker that does not know the field.
func TestEveryReviewIsAskedForItsEvidence(t *testing.T) {
	own := flow.DefaultPolicy("owner", "main")
	own.Prompts[flow.RoleReview] = "Look at #{pull}."
	for name, policy := range map[string]flow.Policy{"default": flow.DefaultPolicy("owner", "main"), "own": own} {
		prompt := startReview(t, flow.Default{}, policy)
		for _, want := range []string{
			"#12", "criteria of the issue one by one", "Run the tests that show the criteria", "see that a new test fails", "could not run",
			"Add the field `evidence` to your result object, also when the shape you were given elsewhere does not name it",
			`"criterion": `, `"met": `, `"test": `, `"path": `, `"symbol": `, `"note": `,
		} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s: the prompt lacks %q:\n%s", name, want, prompt)
			}
		}
	}
	if _, ok := flow.DefaultPrompts()["evidence"]; ok {
		t.Error("the evidence is a prompt of the policy")
	}
}

// What a review writes goes into a comment, so it is bounded.
func TestTheReasonOfAMissingEvidenceIsBounded(t *testing.T) {
	entries := make([]string, 200)
	for i := range entries {
		entries[i] = `{"criterion":"` + strings.Repeat("é", 5000) + `","met":false}`
	}
	item := flow.Item{Repo: "o/r", Number: 7, Step: flow.StepReview,
		State: json.RawMessage(`{"branch":"b","pull":12,"head":"` + commitA + `","unproven":"it gave no evidence for the criteria","job":{"role":"review"}}`)}
	d := flow.Default{}.Decide(item, flow.Event{Position: 10, Source: flow.SourceDispatcher, Type: flow.EventJobResult,
		Payload: json.RawMessage(`{"outcome":"succeeded","result":{"verdict":"approve","commit":"` + commitA + `","evidence":[` + strings.Join(entries, ",") + `]}}`),
	}, flow.DefaultPolicy("owner", "main"))
	h := d.Handover()
	if h == nil || !strings.Contains(h.Reason, "is not met") || len([]rune(h.Reason)) > 1300 {
		t.Errorf("handover %+v", h)
	}
}

// A read that found no answer does not hold up the review: only a conflict that
// is known is solved first.
func TestAReadWithoutAnAnswerStartsTheReview(t *testing.T) {
	item := flow.Item{Repo: "o/r", Number: 7, Step: flow.StepReview, State: json.RawMessage(`{"branch":"b","pull":12,"head":"` + commitA + `","read":9}`)}
	d := flow.Default{}.Decide(item, flow.Event{Position: 10, Source: flow.SourceDispatcher, Type: flow.EventPullRead,
		Payload: json.RawMessage(`{"request":9,"pull":12,"head":"` + commitA + `","conflict":false,"error":"the code host does not know yet"}`)},
		flow.DefaultPolicy("owner", "main"))
	if len(d.Jobs) != 1 || d.Jobs[0].Role != flow.RoleReview {
		t.Errorf("decision %+v, want a review", d)
	}
}
