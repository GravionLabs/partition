package flow_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// assembledDir holds the prompts as a session gets them, one file per case, so
// that a review reads them whole.
const assembledDir = fixtures + "/prompts"

const writeAssembled = "go test ./internal/flow -run TestAssembledPrompts -update"

// stopped is the decision of the newest default flow on an item in its step.
func stopped(t *testing.T, policy flow.Policy, step, state, event, payload string) flow.Decision {
	t.Helper()
	item := flow.Item{Repo: "o/r", Number: 7, Step: step, SessionsUsed: 1, State: json.RawMessage(state)}
	return flow.Default{}.Decide(item, flow.Event{Position: 10, Source: flow.SourceDispatcher, Type: event,
		Payload: json.RawMessage(payload)}, policy)
}

// refusal is a refused merge of an approved head.
func refusal(t *testing.T, policy flow.Policy, payload string) flow.Decision {
	t.Helper()
	return stopped(t, policy, flow.StepMerge, `{"branch":"agent/7-delivery","pull":12,"head":"`+commitA+`","approved":"`+commitA+`","request":9}`,
		flow.EventMergeRefused, `{"request":9,"pull":12,"head":"`+commitA+`",`+payload+`}`)
}

// assembled are the prompts of the newest versions with the default prompts.
func assembled(t *testing.T) map[string]string {
	t.Helper()
	plain := func() flow.Policy { return flow.DefaultPolicy("owner", "main") }
	started := func(policy flow.Policy) *run {
		r, _ := newRunOf(t, flow.Default{}, policy)
		r.implemented()
		return r
	}
	prompt := func(d flow.Decision, role string) string { return job(t, d, role).Prompt }
	out := map[string]string{}

	_, d := newRunOf(t, flow.Default{}, plain())
	out["implement"] = prompt(d, flow.RoleImplement)
	_, d = newRunOf(t, flow.Draft{}, plain())
	out["implement-draft"] = prompt(d, flow.RoleImplement)

	out["review"] = prompt(started(plain()).reviewed(), flow.RoleReview)
	r := started(plain())
	r.reviewed()
	r.result(`{"verdict":"approve","commit":"` + commitA + `","findings":[]}`)
	out["review-unproven"] = prompt(r.reviewed(), flow.RoleReview)
	r = started(narrowPolicy())
	r.reviewed()
	out["fix"] = prompt(r.result(sendsBack(commitA, "the sum is off by one")), flow.RoleFix)
	out["review-after-fix"] = r.fixed(commitB).Prompt
	solved := `{"branch":"agent/7-delivery","pull":12,"head":"` + commitB + `","settled":"` + commitA + `","read":9%s}`
	read := `{"request":9,"pull":12,"head":"` + commitB + `"}`
	out["review-after-conflict"] = prompt(stopped(t, plain(), flow.StepReview, fmt.Sprintf(solved, ""), flow.EventPullRead, read), flow.RoleReview)

	out["fix-conflict"] = prompt(refusal(t, plain(), `"reason":"conflict"`), flow.RoleFix)
	out["fix-checks"] = prompt(refusal(t, plain(), `"reason":"checks_failed","base_checks":"success","failed_checks":["test"]`), flow.RoleFix)

	out["fix-train"] = prompt(refusal(t, plain(), `"reason":"checks_failed","base_checks":"success","failed_checks":["CI"],`+
		`"train_run":{"url":"https://github.com/o/r/actions/runs/52","failed_jobs":["browser"]}`), flow.RoleFix)

	approved := `{"branch":"agent/7-delivery","pull":12,"head":"` + commitA + `","approved":"` + commitA + `",`
	out["repair-base"] = prompt(stopped(t, plain(), flow.StepMerge, approved+`"checks":"failure","claim":9}`,
		flow.EventClaimed, `{"request":9,"name":"base"}`), flow.RoleRepair)
	out["repair-merge"] = prompt(stopped(t, plain(), flow.StepMerge, approved+`"checks":"success","request":9,"merge_failures":2}`,
		flow.EventMergeFailed, `{"request":9,"pull":12,"head":"`+commitA+`","error":"the call failed"}`), flow.RoleRepair)
	out["repair-conflict"] = prompt(stopped(t, plain(), flow.StepMerge, approved+`"request":9,"conflicts":5}`,
		flow.EventMergeRefused, `{"request":9,"pull":12,"head":"`+commitA+`","reason":"conflict"}`), flow.RoleRepair)
	out["repair-checks"] = prompt(stopped(t, plain(), flow.StepMerge, approved+`"request":9,"expired":true,"deadline":"2030-01-02T10:00:00Z"}`,
		flow.EventMergeRefused, `{"request":9,"pull":12,"head":"`+commitA+`","reason":"checks_pending"}`), flow.RoleRepair)
	r, _ = newRunOf(t, flow.Default{}, plain())
	r.event(flow.EventJobResult, `{"outcome":"failed"}`)
	out["repair-session"] = prompt(r.event(flow.EventJobResult, `{"outcome":"failed"}`), flow.RoleRepair)
	return out
}

// TestAssembledPrompts holds the files of assembledDir to what the flow gives a
// session; with -update it writes them.
func TestAssembledPrompts(t *testing.T) {
	prompts := assembled(t)
	placeholder := regexp.MustCompile(`\{[a-z]+\}`)
	for name, got := range prompts {
		if left := placeholder.FindString(got); left != "" {
			t.Errorf("%s: the placeholder %s is left", name, left)
		}
		path := filepath.Join(assembledDir, name+".md")
		if *updateDiagrams {
			if err := os.MkdirAll(assembledDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if want, err := os.ReadFile(path); err != nil || string(want) != got {
			t.Errorf("%s differs from the prompt of the flow (%v); write it with: %s", path, err, writeAssembled)
		}
	}
	files, err := filepath.Glob(filepath.Join(assembledDir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if _, ok := prompts[strings.TrimSuffix(filepath.Base(file), ".md")]; !ok {
			t.Errorf("%s is the prompt of no case", file)
		}
	}
}

// inOrder expects the texts in a prompt, each once and in this order.
func inOrder(t *testing.T, name, prompt string, texts ...string) {
	t.Helper()
	at := -1
	for _, text := range texts {
		i := strings.Index(prompt, text)
		if i <= at || strings.Count(prompt, text) != 1 {
			t.Errorf("%s: %q does not stand once in its place:\n%s", name, text, prompt)
		}
		at = i
	}
}

func TestWhatTheFlowAddsStandsBeforeThePush(t *testing.T) {
	prompts := assembled(t)
	const open = "\n## Push and open the pull request\n"
	inOrder(t, "implement", prompts["implement"], "\n## Before you push\n", open)
	inOrder(t, "fix", prompts["fix"], "\n## Findings\n", "\n## Push\n")
}

// A session that only solves a conflict is not told to bring the base in at
// most once; a fix prompt of the policy stays the prompt of every fix.
func TestTheSessionOfAConflictHasATextOfItsOwn(t *testing.T) {
	once := strings.ReplaceAll(sharedPrompt(t, "base-once"), "{base}", "main")
	prompts := assembled(t)
	if got := prompts["fix-conflict"]; strings.Contains(got, once) {
		t.Errorf("the session of a conflict is told:\n%s", got)
	}
	if !strings.Contains(prompts["fix"], once) {
		t.Errorf("the fix session is told:\n%s", prompts["fix"])
	}
	own := flow.DefaultPolicy("owner", "main")
	own.Prompts[flow.RoleFix] = "Mine: {findings}"
	if got := job(t, refusal(t, own, `"reason":"conflict"`), flow.RoleFix).Prompt; !strings.HasPrefix(got, "Mine: - the pull request conflicts") {
		t.Errorf("the prompt of the policy is replaced:\n%s", got)
	}
}

// ownPrompt is a default prompt as a session gets it, also one that is of no
// role.
func ownPrompt(t *testing.T, name string) string {
	t.Helper()
	text := flow.BuiltInPrompt(name)
	if text == "" {
		t.Fatalf("no default prompt %s", name)
	}
	return text
}

// sharedPrompt reads a text several default prompts share.
func sharedPrompt(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("prompts/shared/" + name + ".md")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

// A path would name the installation of one machine.
func TestNoPromptNamesASkillByAPath(t *testing.T) {
	for name, prompt := range assembled(t) {
		if strings.Contains(prompt, "SKILL.md") || strings.Contains(prompt, "skills/") {
			t.Errorf("%s names a skill by a path:\n%s", name, prompt)
		}
	}
}

func TestTheTextForAConflictIsNoRole(t *testing.T) {
	if slices.Contains(flow.PromptRoles(flow.Builtin()), "conflict") {
		t.Error("the text for a conflict is a role")
	}
}

// A text several default prompts share has one file, and each prompt is whole
// where a person reads it: no mark is left, and no file is shared by fewer than
// two prompts.
func TestASharedTextIsPutIntoEveryPromptThatNamesIt(t *testing.T) {
	files, err := os.ReadDir("prompts/shared")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]int{}
	for _, name := range flow.PromptNames(flow.Builtin()) {
		raw, err := os.ReadFile("prompts/" + name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		text := ownPrompt(t, name)
		if strings.Contains(text, "{shared:") {
			t.Errorf("%s: a mark of a shared text is left:\n%s", name, text)
		}
		for _, file := range files {
			shared := strings.TrimSuffix(file.Name(), ".md")
			if !strings.Contains(string(raw), "{shared:"+shared+"}") {
				continue
			}
			used[shared]++
			if !strings.Contains(text, sharedPrompt(t, shared)) {
				t.Errorf("%s lacks the shared text %s:\n%s", name, shared, text)
			}
		}
	}
	for _, file := range files {
		shared := strings.TrimSuffix(file.Name(), ".md")
		if strings.Contains(sharedPrompt(t, shared), "{shared:") {
			t.Errorf("the shared text %s names another one", shared)
		}
		if used[shared] < 2 {
			t.Errorf("the shared text %s stands in %d prompts, want at least 2: put it back into its prompt", shared, used[shared])
		}
	}
}

// maxPromptWords holds the prompts short: a prompt says what only partition
// knows. How one works stands in the skills, what is special in a repository in
// its AGENTS.md. Shorten a text before you raise this.
const maxPromptWords = 460

func TestThePromptsAreShortCalls(t *testing.T) {
	for _, name := range flow.PromptNames(flow.Builtin()) {
		text := ownPrompt(t, name)
		if n := len(strings.Fields(text)); n > maxPromptWords {
			t.Errorf("%s has %d words, at most %d", name, n, maxPromptWords)
		}
	}
}
