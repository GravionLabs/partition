package flow

import (
	"slices"
	"strings"
	"testing"
)

func TestTheRolesWithAPromptHaveADefaultThatPasses(t *testing.T) {
	roles := PromptRoles(Builtin())
	for _, want := range []string{RoleImplement, RoleReview, RoleRepair, RoleSyncReview, RoleCheckReport, KindAcceptance} {
		if !slices.Contains(roles, want) {
			t.Errorf("no role %s in %v", want, roles)
		}
	}
	// What a flow adds to a prompt is no role, so nobody edits it.
	for _, part := range []string{"check", "evidence", "kind", "repeat-review", "reproduction", "reproduction-review"} {
		if slices.Contains(roles, part) {
			t.Errorf("the appended part %s can be edited", part)
		}
	}
	for _, role := range roles {
		data, err := prompts.ReadFile("prompts/" + role + ".md")
		if err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		if err := CheckPrompt(role, string(data)); err != nil {
			t.Errorf("the default is refused: %v", err)
		}
	}
}

func TestAPromptThatCannotServeIsRefused(t *testing.T) {
	full := strings.Join(Placeholders(RoleImplement), " ")
	for name, c := range map[string]struct{ text, want string }{
		"empty":        {"  \n", "the prompt is empty"},
		"too long":     {full + strings.Repeat("x", MaxPromptBytes), "more than"},
		"a NUL":        {full + "\x00", "NUL"},
		"a lacking it": {strings.Replace(full, "{branch}", "", 1), "lacks {branch}"},
	} {
		if err := CheckPrompt(RoleImplement, c.text); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	// The flow appends the findings and the input of these by itself.
	if got := Placeholders(RoleCheckReport); slices.Contains(got, "{findings}") {
		t.Errorf("check-report needs %v", got)
	}
}

// A job carries the version of the stored prompt it was made from.
func TestAJobNamesTheVersionOfItsPrompt(t *testing.T) {
	policy := DefaultPolicy("owner", "main")
	policy.Prompts[RoleImplement] = "Stored for {item}."
	policy.PromptVersions = map[string]int64{RoleImplement: 41}
	d := Default{}.Decide(Item{Repo: "acme/widgets", Number: 7, Step: StepNew},
		Event{Position: 1, Type: EventItemAccepted, Payload: []byte(`{"number":7}`)}, policy)
	if len(d.Jobs) != 1 || d.Jobs[0].PromptVersion != 41 || d.Jobs[0].Prompt != "Stored for 7." {
		t.Fatalf("jobs %+v", d.Jobs)
	}
	if err := Check(Item{Repo: "acme/widgets", Number: 7, Step: StepNew}, policy, d); err != nil {
		t.Fatal(err)
	}
}
