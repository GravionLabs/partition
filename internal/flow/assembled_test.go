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
	inOrder(t, "implement", prompts["implement"], "call the skill `implementation`", "\n## Before you push\n", open)
	inOrder(t, "fix", prompts["fix"], "\n## Findings\n", "\n## Push\n")
}

// A session that only solves a conflict is not told to bring the base in at
// most once; a fix prompt of the policy stays the prompt of every fix.
func TestTheSessionOfAConflictHasATextOfItsOwn(t *testing.T) {
	const once = "at most once"
	prompts := assembled(t)
	if got := prompts["fix-conflict"]; strings.Contains(got, once) || !strings.Contains(got, "Merge main into agent/7-delivery") {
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

// ownPrompt reads a file of the default prompts, also one that is of no role.
func ownPrompt(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("prompts/" + name + ".md")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheSessionsCallTheSkills(t *testing.T) {
	for _, name := range []string{"implement", "fix", "conflict", "repair", "sync"} {
		holds(t, name, ownPrompt(t, name), "Before your first edit, call the skill `implementation` by its name",
			"When it is not installed, work on without it and say so in your summary.",
			"Its runner contract does not apply: this session pushes")
	}
	for _, name := range []string{"fix", "conflict"} {
		holds(t, name, ownPrompt(t, name), "with the role `fix`")
	}
	holds(t, "review", ownPrompt(t, "review"), "Before you judge the change, call the skill `code-review` by its name",
		"When it is not installed, review without it and say so in your summary.",
		"Its reviewer contract does not apply")
	// A path would name the installation of one machine.
	for name, prompt := range assembled(t) {
		if strings.Contains(prompt, "SKILL.md") || strings.Contains(prompt, "skills/") {
			t.Errorf("%s names a skill by a path:\n%s", name, prompt)
		}
	}
}

func TestAReviewMayTakeAChangeBackAndNothingElse(t *testing.T) {
	holds(t, "review", ownPrompt(t, "review"), "Change nothing and push nothing, with one exception",
		"take a change back in this worktree to see a new test fail", "restore the worktree afterwards")
	for _, name := range []string{"fix", "conflict"} {
		holds(t, name, ownPrompt(t, name), "Never rebase and never force-push.")
	}
	if slices.Contains(flow.PromptRoles(flow.Builtin()), "conflict") {
		t.Error("the text for a conflict is a role")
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
