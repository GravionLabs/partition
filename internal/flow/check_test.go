package flow_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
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
// older versions do not have it, and other sessions are not given it.
func TestEveryImplementSessionOfV9ChecksItsWork(t *testing.T) {
	own := flow.DefaultPolicy("owner", "main")
	own.Prompts[flow.RoleImplement] = "Build #{item}."
	for name, policy := range map[string]flow.Policy{"default": flow.DefaultPolicy("owner", "main"), "own": own} {
		// It stands before the push; a prompt without that section has it at its end.
		work, push := startImplement(t, flow.DefaultV8{}, policy), ""
		if at := strings.Index(work, "\n## Push and open the pull request\n"); at >= 0 {
			work, push = work[:at], work[at:]
		} else if name == "default" {
			t.Fatalf("the default prompt has no section for the push:\n%s", work)
		}
		prompt := startImplement(t, flow.DefaultV9{}, policy)
		check, ok := strings.CutPrefix(prompt, work)
		check, before := strings.CutSuffix(check, push)
		if !ok || !before {
			t.Fatalf("%s: the check does not stand before the push:\n%s", name, prompt)
		}
		for _, want := range []string{"## Before you push", "acceptance criteria",
			"Name in the pull request, for each criterion, the test or the place"} {
			if !strings.Contains(check, want) {
				t.Errorf("%s: the check lacks %q:\n%s", name, want, check)
			}
		}
		// The checks of the pull request are the run of the gate.
		if strings.Contains(check, "Run the gate") {
			t.Errorf("%s: the check still asks for the gate:\n%s", name, check)
		}
		if review := startReview(t, flow.DefaultV9{}, policy); strings.Contains(review, "## Before you push") {
			t.Errorf("%s: a review is given the check:\n%s", name, review)
		}
	}
}

// The check is a short list: at most eight points, each one line and each for
// a kind of finding of its own.
func TestTheCheckHasAPointPerKind(t *testing.T) {
	seen := map[protocol.FindingKind]bool{}
	list := false
	own := flow.DefaultPolicy("owner", "main")
	own.Prompts[flow.RoleImplement] = "Build #{item}."
	for _, line := range strings.Split(strings.TrimSpace(startImplement(t, flow.DefaultV9{}, own)), "\n") {
		point, ok := strings.CutPrefix(line, "- `")
		if !ok {
			// Nothing follows the list, so no point runs over a second line.
			if list {
				t.Errorf("a line that is no point after the list: %q", line)
			}
			continue
		}
		list = true
		name, _, _ := strings.Cut(point, "`: ")
		kind := protocol.FindingKind(name)
		if !slices.Contains(protocol.FindingKinds, kind) || kind == "other" || seen[kind] {
			t.Errorf("the point %q is not for a kind of its own", line)
		}
		seen[kind] = true
	}
	if len(seen) == 0 || len(seen) > 8 {
		t.Errorf("%d points, want 1 to 8", len(seen))
	}
}

// The same results give the same decisions as in v8. Only the prompt of an
// implement session differs, by the check.
func TestTheCheckChangesNoDecision(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	policy.Prompts[flow.RoleImplement] = "Build #{item}."
	check, _ := strings.CutPrefix(startImplement(t, flow.DefaultV9{}, policy), startImplement(t, flow.DefaultV8{}, policy))
	quoted := strings.Trim(string(must(json.Marshal(check))), `"`)
	s := loadSuite(t, flow.DefaultV8{})
	compared, checked := 0, 0
	compare := func(item flow.Item, ev flow.Event, policy flow.Policy, where string) {
		t.Helper()
		want := string(must(json.Marshal(decide(flow.DefaultV8{}, item, ev, policy))))
		got := string(must(json.Marshal(decide(flow.DefaultV9{}, item, ev, policy))))
		if strings.Contains(got, quoted) {
			checked++
			got = strings.ReplaceAll(got, quoted, "")
		}
		compared++
		if got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", where, got, want)
		}
	}
	for i, item := range s.contract.Items {
		for _, ev := range s.contract.Events {
			compare(item, ev, s.policy, fmt.Sprintf("item %d (%s), %s at %d", i, item.Step, ev.Type, ev.Position))
		}
	}
	for _, seq := range s.sequences {
		policy, item := s.policy, seq.Item
		if seq.Policy != nil {
			policy = *seq.Policy
		}
		for i, st := range seq.Steps {
			compare(item, st.Event, policy, fmt.Sprintf("%s, event %d", seq.Name, i))
			item = flow.Apply(item, decide(flow.DefaultV8{}, item, st.Event, policy))
		}
	}
	if compared == 0 || checked == 0 {
		t.Errorf("%d decisions compared, %d with the check, want some of each", compared, checked)
	}
}
