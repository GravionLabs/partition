package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// roleModel is the valid file with the key added to the role review.
func roleModel(key string) string {
	return strings.Replace(validFile, "review: {harness: codex}", "review: {harness: codex"+key+"}", 1)
}

func TestAPolicyNamesTheModelOfARole(t *testing.T) {
	for key, want := range map[string]string{
		"":                              "",
		", model: claude-opus-5":        "claude-opus-5",
		`, model: "vendor/model:1[1m]"`: "vendor/model:1[1m]",
	} {
		f, err := LoadMoved(writeFile(t, roleModel(key)), flow.Builtin())
		if err != nil {
			t.Fatalf("%q: %v", key, err)
		}
		_, _, p, err := f.Route("GravionLabs/other", nil)
		if err != nil || p.Roles["review"] != (flow.RoleOverride{Harness: "codex", Model: want}) || p.Roles["implement"].Model != "" {
			t.Errorf("%q: %+v, %v", key, p.Roles, err)
		}
	}
	// The model alone, and an alias of one.
	content := strings.Replace(validFile, "fix: {}", "fix: {model: &m some-model}\n      repair: {model: *m}", 1)
	f, err := LoadMoved(writeFile(t, content), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	_, _, p, err := f.Route("GravionLabs/other", nil)
	if err != nil || p.Roles["fix"].Model != "some-model" || p.Roles["repair"].Model != "some-model" {
		t.Errorf("%+v, %v", p.Roles, err)
	}
}

func TestLoadRefusesAModelThatIsNoName(t *testing.T) {
	for _, value := range []string{
		`""`, "", "~", `"a model"`, `" m"`, `"m "`, `"a\tb"`, `"a\nb"`, `"a\u0000b"`, `"a\u007fb"`, `"a\u00a0b"`, "[m]", "{a: b}",
	} {
		path := writeFile(t, roleModel(", model: "+value))
		_, err := LoadMoved(path, flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), "flows.careful.roles.review.model: is not the name of a model") {
			t.Errorf("%q: %v", value, err)
		}
	}
}
