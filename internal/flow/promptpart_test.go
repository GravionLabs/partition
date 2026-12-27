package flow_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// storing is a policy with a stored text for each of the names, whose version is
// its place in the list.
func storing(policy flow.Policy, names ...string) flow.Policy {
	policy.Prompts, policy.PromptVersions = maps.Clone(policy.Prompts), map[string]int64{}
	for i, name := range names {
		policy.Prompts[name] = "Stored " + name + " for #{item}."
		policy.PromptVersions[name] = int64(i + 1)
	}
	return policy
}

// Every text a flow adds can be stored: the session gets the stored one, filled,
// in the place of the built-in one, and the job names its version.
func TestAStoredTextTakesThePlaceOfWhatTheFlowAdds(t *testing.T) {
	refused := func(policy flow.Policy, payload string) flow.Job {
		return job(t, refusal(t, policy, payload), flow.RoleFix)
	}
	implement := func(policy flow.Policy) flow.Job {
		_, d := newRunOf(t, flow.DefaultV18{}, policy)
		return job(t, d, flow.RoleImplement)
	}
	review := func(policy flow.Policy, state string) flow.Job {
		return job(t, stopped(t, policy, flow.StepReview, `{"branch":"b","pull":12,"head":"`+commitB+`","read":9`+state+`}`,
			flow.EventPullRead, `{"request":9,"pull":12,"head":"`+commitB+`"}`), flow.RoleReview)
	}
	plain := func() flow.Policy { return flow.DefaultPolicy("owner", "main") }
	const settled = `,"settled":"` + commitA + `"`
	for name, get := range map[string]func() flow.Job{
		"check":        func() flow.Job { return implement(storing(plain(), "check")) },
		"reproduction": func() flow.Job { return implement(storing(bugPolicy(), "reproduction")) },
		"pictures":     func() flow.Job { return implement(storing(picturesPolicy(), "pictures")) },
		"reproduction-again": func() flow.Job {
			r, _ := newRunOf(t, flow.DefaultV18{}, storing(bugPolicy(), "reproduction-again"))
			return job(t, r.implemented(""), flow.RoleImplement)
		},
		"review-conflict":             func() flow.Job { return review(storing(plain(), "review-conflict"), "") },
		"review-after-conflict":       func() flow.Job { return review(storing(plain(), "review-after-conflict"), settled) },
		"evidence":                    func() flow.Job { return review(storing(plain(), "evidence"), "") },
		"evidence-again":              func() flow.Job { return review(storing(plain(), "evidence-again"), `,"unproven":"it gave none"`) },
		"kind":                        func() flow.Job { return review(storing(plain(), "kind"), "") },
		"reproduction-review":         func() flow.Job { return review(storing(bugPolicy(), "reproduction-review"), "") },
		"reproduction-after-conflict": func() flow.Job { return review(storing(bugPolicy(), "reproduction-after-conflict"), settled) },
		"reproduction-missing":        func() flow.Job { return review(storing(bugPolicy(), "reproduction-missing"), "") },
		"pictures-review":             func() flow.Job { return review(storing(picturesPolicy(), "pictures-review"), "") },
		"pictures-again": func() flow.Job {
			return review(storing(picturesPolicy(), "pictures-again"), `,"unseen":"it named none"`)
		},
		"repeat-review": func() flow.Job {
			return review(storing(narrowPolicy(), "repeat-review"), `,"sent_back":{"commit":"`+commitA+`","findings":[{"text":"x"}]}`)
		},
	} {
		got := get()
		if want := "\nStored " + name + " for #7.\n"; name != "reproduction-after-conflict" && !strings.Contains(got.Prompt, want) ||
			!strings.Contains(got.Prompt, strings.TrimSpace(want)) {
			t.Errorf("%s: the stored text is not in its place:\n%s", name, got.Prompt)
		}
		if first, _, _ := strings.Cut(strings.TrimSpace(ownPrompt(t, name)), "\n"); strings.Contains(got.Prompt, first) && !strings.Contains(first, "{") {
			t.Errorf("%s: the built-in text is there too:\n%s", name, got.Prompt)
		}
		if got.PromptVersion != 0 || !maps.Equal(got.PartVersions, map[string]int64{name: 1}) {
			t.Errorf("%s: versions %d and %v", name, got.PromptVersion, got.PartVersions)
		}
	}
	// The text for a conflict stands in for that of fix, also for a stored one.
	for _, names := range [][]string{{"conflict"}, {"conflict", flow.RoleFix}} {
		got := refused(storing(plain(), names...), `"reason":"conflict"`)
		if got.Prompt != "Stored conflict for #7." || got.PromptVersion != 1 || len(got.PartVersions) != 0 {
			t.Errorf("%v: %+v", names, got)
		}
	}
}

// A prompt stored before the parts could be changed keeps its effect: what was
// added to it is still added, and that of fix is still used for a conflict.
func TestAStoredPromptOfARoleStillGetsWhatTheFlowAdds(t *testing.T) {
	policy := storing(flow.DefaultPolicy("owner", "main"), flow.RoleImplement, flow.RoleReview, flow.RoleFix)
	for role, c := range map[string]struct {
		prompt string
		added  []string
	}{
		flow.RoleImplement: {startImplement(t, flow.DefaultV18{}, policy), []string{"check"}},
		flow.RoleReview:    {startReview(t, flow.DefaultV18{}, policy), []string{"evidence", "kind"}},
	} {
		if !strings.HasPrefix(c.prompt, "Stored "+role+" for #7.") {
			t.Errorf("%s: the stored text is not used:\n%s", role, c.prompt)
		}
		for _, name := range c.added {
			if !strings.Contains(c.prompt, strings.TrimSpace(ownPrompt(t, name))) {
				t.Errorf("%s: %s is no longer added:\n%s", role, name, c.prompt)
			}
		}
	}
	if got := job(t, refusal(t, policy, `"reason":"conflict"`), flow.RoleFix); got.Prompt != "Stored fix for #7." || got.PromptVersion != 3 {
		t.Errorf("the session of a conflict: %+v", got)
	}
}

// Each file of prompts/ is the prompt of a role or a part, so none of them is
// used without a place to change it.
func TestEveryPromptFileHasANameToChangeItBy(t *testing.T) {
	files, err := os.ReadDir("prompts")
	if err != nil {
		t.Fatal(err)
	}
	names := flow.PromptNames(flow.Builtin())
	var got []string
	for _, file := range files {
		got = append(got, strings.TrimSuffix(filepath.Base(file.Name()), ".md"))
	}
	slices.Sort(names)
	slices.Sort(got)
	if !slices.Equal(got, names) {
		t.Errorf("files %v, names %v", got, names)
	}
	roles := flow.PromptRoles(flow.Builtin())
	for _, part := range flow.PromptParts() {
		for _, role := range part.Roles {
			if !slices.Contains(roles, role) {
				t.Errorf("%s is for the unknown role %s", part.Name, role)
			}
		}
	}
}
