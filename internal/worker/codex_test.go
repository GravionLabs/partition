package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/logs/logstest"
	"github.com/GravionLabs/partition/internal/protocol"
)

const codexVerdict = `{"verdict":"approve","commit":"0123456789012345678901234567890123456789","findings":[],` +
	`"evidence":[{"criterion":"1","met":true,"test":"TestA"}],"summary":"Fine."}`

// codexFixture is a worker with Claude Code and Codex, whose codex prints the
// stream and writes the verdict. It returns a review job for it.
func codexFixture(t *testing.T, stream, after string) (*fixture, protocol.Job) {
	t.Helper()
	f := newFixture(t)
	path, err := filepath.Abs(filepath.Join("testdata", stream))
	if err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(t.TempDir(), "codex")
	script(t, command, `#!/bin/sh
printf '%s\n' "$@" > "$TRACE/args"
cat > "$TRACE/stdin"
cat '`+path+`'
`+after+"\n")
	f.worker.config.Harnesses = append(f.worker.config.Harnesses, Harness{
		Harness: flow.CodexHarness, Accounts: []string{"personal"}, Command: command,
		Tiers: map[string]Tier{"strong": {Model: "codex-model", Effort: "high"}},
	})
	j := job("Review the pull request.")
	j.Session.Role, j.Session.ResultSchema = flow.RoleReview, protocol.ResultVerdict
	j.Session.Harness, j.Session.Tier = flow.CodexHarness, "strong"
	j.Session.Ref = git(t, f.origin, "rev-parse", "feat/pr")
	return f, j
}

const writeVerdict = `printf '%s' '` + codexVerdict + `' > "$PARTITION_RESULT"`

func TestAReviewOfCodexReturnsAVerdictAndItsTokensWithoutACost(t *testing.T) {
	viewer := logstest.New(t)
	f, j := codexFixture(t, "codex-review.jsonl", writeVerdict)
	flush := viewerLog(t, f, viewer)
	f.run(j)
	flush()

	r := f.result()
	var got struct {
		Verdict  string
		Evidence json.RawMessage
	}
	if err := json.Unmarshal(r.Result, &got); err != nil || r.Outcome != protocol.OutcomeSucceeded || got.Verdict != "approve" ||
		string(got.Evidence) != `[{"criterion":"1","met":true,"test":"TestA"}]` {
		t.Fatalf("result %+v with %s, %v", r, r.Result, err)
	}
	// The cached tokens are not among the input, and no cost is named.
	usage := usageOf(t, r)
	if r.Usage.CostUSD != nil || r.Usage.Models[0].CostUSD != nil || strings.Contains(usage, "cost") {
		t.Errorf("a cost: %s", usage)
	}
	if want := `"models":[{"model":"codex-model","input_tokens":300,"output_tokens":122,"cache_read_tokens":24448,"cache_write_tokens":15}],"effort":"high","commands":2,`; !strings.Contains(usage, want) {
		t.Errorf("usage %s, want %s", usage, want)
	}
	viewer.Want("session tool result", map[string]string{"call": "item_1", "output": notSent})
	viewer.Want("session tool result", map[string]string{"call": "item_2", "output": "ok  example  0.2s\n"})
	viewer.Want("session end", map[string]string{"text": "The criterion is met."})
	stdin := f.traced("stdin")
	if !strings.HasPrefix(stdin, "Review the pull request.\n\n") || !strings.Contains(stdin, "PARTITION_RESULT") {
		t.Errorf("stdin = %q", stdin)
	}
}

// A review of Codex writes to the worktree and the temporary directory only and
// is asked for nothing, as the arguments say.
func TestTheArgumentsOfAReviewOfCodexKeepItInItsSandbox(t *testing.T) {
	f, j := codexFixture(t, "codex-review.jsonl", writeVerdict)
	f.run(j)
	args := strings.Split(f.traced("args"), "\n")
	temp := args[slices.Index(args, "--add-dir")+1]
	want := []string{
		"exec", "--json", "--sandbox", "workspace-write", "-c", `approval_policy="never"`,
		"-c", "sandbox_workspace_write.network_access=true", "-c", "shell_environment_policy.ignore_default_excludes=true",
		"--ignore-user-config", "--ignore-rules",
		"--add-dir", temp, "--model", "codex-model", "-c", `model_reasoning_effort="high"`, "-",
	}
	if !slices.Equal(args, want) || !strings.HasPrefix(filepath.Base(temp), "partition-session-") {
		t.Errorf("args = %q", args)
	}
}

func TestWorkerYAMLRefusesArgumentsThatWidenTheSandboxOfCodex(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"allowed":      {"--model", "m", "--add-dir=/cache", "-m", "n"},
		"sandbox":      {"--sandbox", "danger-full-access"},
		"short":        {"-s=danger-full-access"},
		"bypass":       {"--dangerously-bypass-approvals-and-sandbox"},
		"yolo":         {"--yolo"},
		"config":       {"-c", "sandbox_mode=danger-full-access"},
		"profile":      {"--profile", "wide"},
		"no value":     {"--add-dir"},
		"flag smuggle": {"--model", "--yolo"},
	} {
		for _, inTier := range []bool{false, true} {
			h := Harness{Harness: flow.CodexHarness, Args: args}
			if inTier {
				h.Args, h.Tiers = nil, map[string]Tier{"strong": {Args: args}}
			}
			if err := (codexCLI{}).check(h); (err == nil) != (name == "allowed") {
				t.Errorf("%s, tier %v: %v", name, inTier, err)
			}
		}
	}
}

func TestAWorkerRegistersBothHarnesses(t *testing.T) {
	t.Parallel()
	document := smallestDocument(t)
	document["harnesses"] = append(document["harnesses"].([]any),
		map[string]any{"harness": "codex", "accounts": []string{"chatgpt"}})
	c, err := loadDocument(t, document)
	if err != nil || c.Harnesses[1].Command != "codex" {
		t.Fatalf("%v: %+v", err, c.Harnesses)
	}
	w := &Worker{config: c, agents: codingAgents}
	got := []string{}
	for _, h := range c.Harnesses {
		a := w.announced(h)
		got = append(got, a.Harness)
		// Codex runs no session without tools.
		if a.NoTools != (a.Harness == harnessClaude) {
			t.Errorf("%+v", a)
		}
	}
	if !slices.Equal(got, []string{"claude", "codex"}) {
		t.Errorf("harnesses = %v", got)
	}
}

func TestTheLimitOfCodexMarksItsAccountOnly(t *testing.T) {
	f, j := codexFixture(t, "codex-limit.jsonl", "exit 1")
	f.run(j)
	if r := f.result(); r.Outcome != protocol.OutcomeCancelled {
		t.Errorf("result = %+v", r)
	}
	accounts := f.worker.limits.accounts(f.worker.config.Harnesses, time.Now())
	if accounts[0].AtLimit || !accounts[1].AtLimit || accounts[1].ResetsAt.Year() != 2099 {
		t.Errorf("accounts = %+v", accounts)
	}
}

func TestParseCodexLimit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)
	for text, want := range map[string]time.Time{
		"You’ve hit your usage limit. Try again at 3:45 PM.":                                        time.Date(2026, 12, 27, 15, 46, 0, 0, time.UTC),
		"You've hit your usage limit. Upgrade to Plus, or try again at Jan 5th, 2027 9:00 AM.":      time.Date(2027, 1, 5, 9, 1, 0, 0, time.UTC),
		"You’ve hit your usage limit for x. Switch to another model now, or try again at 12:00 PM.": now.Add(time.Minute),
		"You’ve hit your usage limit. Try again later.":                                             now.Add(unknownReset),
		"Quota exceeded. Check your plan and billing details.":                                      now.Add(unknownReset),
		"Your workspace is out of credits. Add credits to continue.":                                now.Add(unknownReset),
		"You hit your spend cap set in your workspace. Ask an admin to raise it.":                   now.Add(unknownReset),
		"You hit your spend cap set by the owner of your workspace. Ask them to raise it.":          now.Add(unknownReset),
		"stream disconnected before completion":                                                     {},
	} {
		got, ok := parseCodexLimit(text, now)
		if ok != !want.IsZero() || !got.Equal(want) {
			t.Errorf("%q: %v, %v; want %v", text, got, ok, want)
		}
	}
}

// Codex says why it failed also on its standard error.
func TestTheLimitOfCodexIsReadFromItsErrorOutput(t *testing.T) {
	t.Parallel()
	s := codexCLI{}.start(sessionStart{})
	if _, ok := s.limit(false, "Quota exceeded."); ok {
		t.Error("a session that succeeded is at its limit")
	}
	if _, ok := s.limit(true, "Quota exceeded."); !ok {
		t.Error("no limit")
	}
}

func TestAStoppedCodexSessionReportsItsCommandsAndNoTokens(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "codex-review.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	s := codexCLI{}.start(sessionStart{})
	// Up to the start of the second command.
	for _, line := range strings.Split(string(data), "\n")[:6] {
		s.events([]byte(line))
	}
	s.events([]byte("not json"))
	u := s.usage(time.Now().Add(-time.Second), time.Now())
	got := usageOf(t, protocol.ResultRequest{Usage: u})
	if len(u.Models) != 0 || u.CostUSD != nil || u.CommandMS == nil || !strings.Contains(got, `"commands":2`) {
		t.Errorf("usage = %s", got)
	}
}
