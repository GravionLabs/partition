package flow_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// evidenceText is what v6 adds to the prompt of every review.
func evidenceText(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("prompts/evidence.md")
	if err != nil {
		t.Fatal(err)
	}
	return "\n" + strings.TrimSpace(string(data)) + "\n"
}

// Apart from the text it adds to a review, version 6 decides like version 5
// when every approval has its evidence.
func TestTheDefaultFlowV6DecidesLikeV5ButForTheEvidence(t *testing.T) {
	added := strings.Trim(string(must(json.Marshal(evidenceText(t)))), `"`)
	reviews, approvals := 0, 0
	compare := func(item flow.Item, ev flow.Event, policy flow.Policy, where string) {
		t.Helper()
		with := ev
		if text := string(ev.Payload); strings.Contains(strings.ReplaceAll(text, " ", ""), `"verdict":"approve"`) {
			approvals++
			var p map[string]any
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatal(err)
			}
			p["result"].(map[string]any)["evidence"] = []map[string]any{{"criterion": "1", "met": true, "test": "TestA"}}
			with.Payload = must(json.Marshal(p))
		}
		five := must(json.Marshal(flow.DefaultV5{}.Decide(item, ev, policy)))
		six := string(must(json.Marshal(flow.DefaultV6{}.Decide(item, with, policy))))
		if strings.Contains(six, added) {
			reviews++
		}
		if got := strings.ReplaceAll(six, added, ""); got != string(five) {
			t.Errorf("%s: v5 decides\n%s\nv6\n%s", where, five, got)
		}
	}
	for _, f := range []flow.Flow{flow.DefaultV4{}, flow.DefaultV5{}} {
		s := loadSuite(t, f)
		items := s.contract.Items
		if f.Version() == 4 {
			items = nil // those of v5 hold them
		}
		for i, item := range items {
			for _, ev := range s.contract.Events {
				compare(item, ev, s.policy, fmt.Sprintf("v%d item %d (%s), %s at %d", f.Version(), i, item.Step, ev.Type, ev.Position))
			}
		}
		for _, seq := range s.sequences {
			policy, item := s.policy, seq.Item
			if seq.Policy != nil {
				policy = *seq.Policy
			}
			for i, st := range seq.Steps {
				compare(item, st.Event, policy, fmt.Sprintf("v%d %s, event %d", f.Version(), seq.Name, i))
				item = flow.Apply(item, decide(flow.DefaultV5{}, item, st.Event, policy))
			}
		}
	}
	if reviews == 0 || approvals == 0 {
		t.Errorf("%d reviews and %d approvals compared, want some of each", reviews, approvals)
	}
}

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
func TestEveryReviewOfV6IsAskedForItsEvidence(t *testing.T) {
	own := flow.DefaultPolicy("owner", "main")
	own.Prompts[flow.RoleReview] = "Look at #{pull}."
	for name, policy := range map[string]flow.Policy{"default": flow.DefaultPolicy("owner", "main"), "own": own} {
		prompt := startReview(t, flow.DefaultV6{}, policy)
		for _, want := range []string{
			"#12", "criteria of the issue one by one", "Run the gate", "see that a new test fails", "could not run",
			"Add the field `evidence` to your result object, also when the shape you were given elsewhere does not name it",
			`"criterion": `, `"met": `, `"test": `, `"path": `, `"symbol": `, `"note": `,
		} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s: the prompt lacks %q:\n%s", name, want, prompt)
			}
		}
		if old := startReview(t, flow.DefaultV5{}, policy); strings.Contains(strings.ToLower(old), "evidence") {
			t.Errorf("%s: v5 asks for evidence:\n%s", name, old)
		}
	}
	if _, ok := flow.DefaultPrompts()["evidence"]; ok {
		t.Error("the evidence is a prompt of the policy")
	}
}

// A review runs what shows a criterion and leaves the rest to the checks, for
// which the merge waits. The evidence, which comes after it, offers the gate or
// the tests that matter, so the prompt says which of the two to take.
func TestAReviewLeavesTheGateToTheChecks(t *testing.T) {
	prompt := startReview(t, flow.DefaultV10{}, flow.DefaultPolicy("owner", "main"))
	own, evidence, found := strings.Cut(prompt, "## Evidence")
	if !found || !strings.Contains(evidence, "or at least the tests that matter for the criteria") {
		t.Fatalf("the evidence does not follow with its choice:\n%s", prompt)
	}
	for _, want := range []string{
		"run only the tests that show a criterion", "what this task asks you to take back", "Run nothing else",
		"not the gate the repository names in its AGENTS.md", "not its full suite", "not its end-to-end tests", "not a release build",
		"The checks of the pull request run them, and nothing is merged before they are green",
		"the choice between the gate and the tests that matter, take the tests",
		"Say in the `note` of a criterion what you did not run",
	} {
		if !strings.Contains(own, want) {
			t.Errorf("the review prompt lacks %q:\n%s", want, own)
		}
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
	d := flow.DefaultV6{}.Decide(item, flow.Event{Position: 10, Source: flow.SourceDispatcher, Type: flow.EventJobResult,
		Payload: json.RawMessage(`{"outcome":"succeeded","result":{"verdict":"approve","commit":"` + commitA + `","evidence":[` + strings.Join(entries, ",") + `]}}`),
	}, flow.DefaultPolicy("owner", "main"))
	h := d.Handover()
	if h == nil || !strings.Contains(h.Reason, "is not met") || len([]rune(h.Reason)) > 1300 {
		t.Errorf("handover %+v", h)
	}
}
