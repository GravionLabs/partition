package flow

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

// An item accepted by one version and worked by the next: the stored policy
// holds no default, so its next session reads the changed one.
func TestADefaultPromptIsReadWhenTheJobIsMade(t *testing.T) {
	stored, err := json.Marshal(DefaultPolicy("owner", "main"))
	if err != nil {
		t.Fatal(err)
	}
	var policy Policy
	if err := json.Unmarshal(stored, &policy); err != nil {
		t.Fatal(err)
	}
	if len(policy.Prompts) != 0 {
		t.Fatalf("the stored policy holds the prompts %v", policy.Prompts)
	}
	before := promptFiles
	t.Cleanup(func() { promptFiles = before })
	promptFiles = fstest.MapFS{"prompts/implement.md": {Data: []byte("Changed for #{item}.")}}

	d := Default{}.Decide(Item{Repo: "acme/widgets", Number: 7, Step: StepNew},
		Event{Position: 1, Type: EventItemAccepted, Payload: json.RawMessage(`{"number":7}`)}, policy)
	if len(d.Jobs) != 1 || !strings.HasPrefix(d.Jobs[0].Prompt, "Changed for #7.") {
		t.Errorf("jobs %+v", d.Jobs)
	}
}

func TestThePromptOfAPolicy(t *testing.T) {
	own := map[string]string{RoleImplement: "Own."}
	for name, c := range map[string]struct {
		policy     Policy
		role, want string
	}{
		"its own":                     {Policy{Prompts: own, PromptsAtJob: true}, RoleImplement, "Own."},
		"the default":                 {Policy{Prompts: own, PromptsAtJob: true}, RoleFix, DefaultPrompts()[RoleFix]},
		"of an item accepted before":  {Policy{Prompts: own}, RoleFix, ""},
		"of a role without a default": {Policy{PromptsAtJob: true}, "nothing", ""},
	} {
		if got := c.policy.Prompt(c.role); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
