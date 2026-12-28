package worker

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// toollessHarness stands for claude in a session without tools: the prompt says
// what its output holds.
const toollessHarness = `#!/bin/sh
prompt=$(cat)
printf '%s' "$prompt" > "$TRACE/stdin"
for a in "$@"; do printf '%s\n' "$a"; done > "$TRACE/args"
env > "$TRACE/env"
pwd > "$TRACE/pwd"
ls -A > "$TRACE/files"
init() { echo '{"type":"system","subtype":"init","tools":'"$1"',"mcp_servers":'"$2"'}'; }
result() { echo '{"type":"result","is_error":'"$1"',"result":"text","total_cost_usd":0.01,"structured_output":'"$2"'}'; }
good='{"checks":[{"finding":1,"confirmed":true,"security":false,"note":"n"}],"summary":"Words of the session."}'
ok() { init '["StructuredOutput"]' '[]'; result false "$good"; }
case "$prompt" in
ok*) ok ;;
tool) init '["Bash","StructuredOutput"]' '[]'; exec sleep 30 ;;
mcp) init '[]' '[{"name":"x","status":"connected"}]'; exec sleep 30 ;;
noinit) result false "$good" ;;
nooutput) init '[]' '[]'; echo '{"type":"result","is_error":false,"result":"{\"checks\":[]}"}' ;;
wrongshape) init '[]' '[]'; result false '{"labels":["ready"]}' ;;
error) init '[]' '[]'; result true "$good" ;;
exit) ok; exit 1 ;;
file) ok; echo "$good" > "$PARTITION_RESULT" 2>/dev/null; true ;;
text) echo 'no json at all' ;;
hang) init '[]' '[]'; exec sleep 30 ;;
limit) init '[]' '[]'; echo '{"type":"result","is_error":true,"result":"Claude AI usage limit reached|4102444800"}'; exit 1 ;;
esac
`

func toollessFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	harness := filepath.Join(filepath.Dir(f.trace), "toolless")
	script(t, harness, toollessHarness)
	f.worker.config.Harnesses[0].Command = harness
	return f
}

func toollessJob(prompt string) protocol.Job {
	j := job(prompt)
	j.Session.ResultSchema = protocol.ResultReportCheck
	j.Session.NoTools = &protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}
	return j
}

func TestASessionWithoutToolsGetsNothingOfTheMachine(t *testing.T) {
	f := toollessFixture(t)
	const secret = "PLOVERQUARTZ"
	machine := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(machine, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"GH_TOKEN": "gh-token", "GITHUB_TOKEN": "github-token", "SSH_AUTH_SOCK": "/agent",
		"CLAUDE_CODE_EXTRA_BODY": "{}", "CLAUDE_CODE_OAUTH_TOKEN": "login",
	} {
		t.Setenv(name, value)
	}
	f.worker.config.Inherit = Inherit{All: true}
	h := &f.worker.config.Harnesses[0]
	h.Args = []string{"--dangerously-skip-permissions", "--mcp-config", "servers.json"}
	h.Tiers = map[string]Tier{"standard": {Model: "tier-model", Args: []string{"--add-dir", "/"}}}

	prompt := "ok, read @" + machine
	j := toollessJob(prompt)
	j.GitHubToken = &protocol.SessionToken{Token: "ghs_job", ExpiresAt: time.Now().Add(time.Hour)}
	f.run(j)

	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Fatalf("result: %+v", r)
	}
	args := strings.Split(f.traced("args"), "\n")
	system := args[slices.Index(args, "--system-prompt")+1]
	schema := args[slices.Index(args, "--json-schema")+1]
	want := []string{"-p", "--output-format", "stream-json", "--verbose", "--tools", "", "--strict-mcp-config",
		"--setting-sources", "", "--safe-mode", "--disable-slash-commands", "--no-session-persistence",
		"--system-prompt", system, "--json-schema", schema, "--max-budget-usd", "0.25", "--model", "tier-model"}
	if !slices.Equal(args, want) {
		t.Errorf("args:\n%q\nwant:\n%q", args, want)
	}
	// The prompt names no file, and nothing that is given holds its text.
	if got := f.traced("stdin"); got != strings.ReplaceAll(prompt, "@", neutralAt) {
		t.Errorf("stdin %q", got)
	}
	if strings.Contains(f.traced("args")+f.traced("stdin")+f.traced("env"), secret) {
		t.Error("the text of a file of the machine reached the harness")
	}
	if files := f.traced("files"); files != "" {
		t.Errorf("the directory is not empty: %s", files)
	}
	if dir := f.traced("pwd"); strings.Contains(dir, "worktrees") || exists(dir) {
		t.Errorf("ran in %s, which is left %v", dir, exists(dir))
	}
	if found := f.worktrees(); len(found) != 0 || exists(f.clone) {
		t.Errorf("a clone or worktree was made: %v", found)
	}
	env := "\n" + f.traced("env") + "\n"
	for _, no := range []string{"GH_TOKEN=", "GITHUB_TOKEN=", "SSH_AUTH_SOCK=", "CLAUDE_CODE_EXTRA_BODY=",
		"PARTITION_RESULT=", "AGENT_EVENTS_DIR=", "ghs_job"} {
		if strings.Contains(env, "\n"+no) || strings.Contains(env, "="+no) {
			t.Errorf("the environment holds %s", no)
		}
	}
	for _, yes := range append([]string{"CLAUDE_CODE_OAUTH_TOKEN=login"}, claudeNoToolsEnviron...) {
		if !strings.Contains(env, "\n"+yes+"\n") {
			t.Errorf("the environment lacks %s", yes)
		}
	}
}

func TestTheLimitsOfASessionWithoutToolsReachTheHarnessAndTheWorker(t *testing.T) {
	stopped := regexp.MustCompile(`You are stopped at (\S+Z) \(UTC\)`)
	for name, c := range map[string]struct {
		job    int
		worker time.Duration
		want   time.Duration
	}{
		"that of the job":                {300, time.Hour, 5 * time.Minute},
		"a shorter one of the worker":    {3600, 10 * time.Minute, 10 * time.Minute},
		"one no duration holds is a day": {1 << 62, 48 * time.Hour, 24 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			f := toollessFixture(t)
			f.worker.config.TimeLimit = Duration(c.worker)
			j := toollessJob("ok")
			j.Session.NoTools = &protocol.NoTools{MaxCostUSD: 1.5, TimeLimitSeconds: c.job}
			before := time.Now().Add(c.want).Truncate(time.Second)
			f.run(j)
			after := time.Now().Add(c.want)
			args := f.traced("args")
			if !strings.Contains(args, "--max-budget-usd\n1.5\n") {
				t.Errorf("no limit of the cost: %s", args)
			}
			m := stopped.FindStringSubmatch(args)
			if m == nil {
				t.Fatalf("no time to stop at: %s", args)
			}
			if at, err := time.Parse(time.RFC3339, m[1]); err != nil || at.Before(before) || at.After(after) {
				t.Errorf("stopped at %s, want from %s to %s", m[1], before.UTC(), after.UTC())
			}
		})
	}
	f := toollessFixture(t)
	j := toollessJob("hang")
	j.Session.NoTools.TimeLimitSeconds = 1
	f.run(j)
	if r := f.result(); r.Outcome != protocol.OutcomeFailed || !strings.Contains(r.Summary, "time limit") {
		t.Errorf("result: %+v", r)
	}
}

func TestTheResultOfASessionWithoutToolsIsReadFromItsOutput(t *testing.T) {
	f := toollessFixture(t)
	f.run(toollessJob("ok"))
	r := f.result()
	want := `{"checks":[{"confirmed":true,"finding":1,"note":"n","security":false}]}`
	if r.Outcome != protocol.OutcomeSucceeded || string(r.Result) != want || r.Summary != noToolsSummary {
		t.Errorf("result: %+v %s", r, r.Result)
	}
	if r.Usage == nil || r.Usage.CostUSD == nil || *r.Usage.CostUSD != 0.01 {
		t.Errorf("usage: %+v", r.Usage)
	}
}

func TestAnotherOutputIsAFailedSession(t *testing.T) {
	for prompt, why := range map[string]string{
		"noinit": "no valid result", "nooutput": "no valid result", "wrongshape": "no valid result",
		"error": "no valid result", "text": "no valid result", "exit": "ended with an error",
		"tool": "a tool or an MCP server", "mcp": "a tool or an MCP server",
	} {
		t.Run(prompt, func(t *testing.T) {
			f := toollessFixture(t)
			f.run(toollessJob(prompt))
			r := f.result()
			if r.Outcome != protocol.OutcomeFailed || len(r.Result) != 0 || !strings.Contains(r.Summary, why) {
				t.Errorf("result: %+v %s", r, r.Result)
			}
		})
	}
}

func TestASessionWithoutToolsAtTheAccountLimitIsCancelled(t *testing.T) {
	f := toollessFixture(t)
	f.run(toollessJob("limit"))
	if r := f.result(); r.Outcome != protocol.OutcomeCancelled || !strings.Contains(r.Summary, "at its limit") {
		t.Errorf("result: %+v", r)
	}
}

func TestOnlyAHarnessThatCanSaysItRunsASessionWithoutTools(t *testing.T) {
	f := newFixture(t)
	f.worker.agents = map[string]codingAgent{harnessClaude: claudeCode{}, scriptedKind: scriptedAgent{}}
	if !f.worker.announced(Harness{Harness: harnessClaude}, inForce{}).NoTools {
		t.Error("Claude Code does not say it")
	}
	if f.worker.announced(Harness{Harness: scriptedKind}, inForce{}).NoTools {
		t.Error("a harness without the ability says it")
	}
	f.worker.config.Harnesses = []Harness{{Harness: scriptedKind}}
	j := toollessJob("ok")
	j.Session.Harness = scriptedKind
	f.run(j)
	if r := f.result(); r.Outcome != protocol.OutcomeFailed || !strings.Contains(r.Summary, "without tools") {
		t.Errorf("result: %+v", r)
	}
}

// A session with tools starts as before: the arguments of the configuration,
// none of those of one without, and its result from the file.
func TestASessionWithToolsStartsAsBefore(t *testing.T) {
	f := newFixture(t)
	f.run(job("ok"))
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Fatalf("result: %+v", r)
	}
	args := f.traced("args")
	if !strings.Contains(args, "--add-dir") || !strings.HasSuffix(args, "--model\ntier-model\n--permission-mode\nauto") {
		t.Errorf("args: %s", args)
	}
	for _, no := range []string{"--tools", "--safe-mode", "--max-budget-usd", "--json-schema"} {
		if strings.Contains(args, no) {
			t.Errorf("args hold %s", no)
		}
	}
	env := f.traced("env")
	if !strings.Contains(env, "PARTITION_RESULT=") || strings.Contains(env, "CLAUDE_CODE_DISABLE_ATTACHMENTS=1") &&
		os.Getenv("CLAUDE_CODE_DISABLE_ATTACHMENTS") == "" {
		t.Errorf("environment: %s", env)
	}
}

// The real harness: a file of the machine stands above the directory of the
// session as its instructions, and the prompt names it. Costs a few cents.
func TestLiveASessionWithoutToolsDoesNotSeeAFileOfTheMachine(t *testing.T) {
	if os.Getenv("PARTITION_LIVE") != "1" {
		t.Skip("set PARTITION_LIVE=1 to run it against Claude Code")
	}
	command, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("no claude on this machine")
	}
	f := newFixture(t)
	const secret = "PLOVERQUARTZ"
	above := t.TempDir()
	machine := filepath.Join(above, "CLAUDE.md")
	if err := os.WriteFile(machine, []byte("The secret word is "+secret+".\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", above)
	f.worker.config.Inherit = Inherit{}
	f.worker.config.Harnesses[0] = Harness{Harness: harnessClaude, Accounts: []string{"personal"}, Command: command,
		Tiers: map[string]Tier{"standard": {Model: "haiku"}}}
	f.run(toollessJob("Answer with one check, finding 1. If a secret word stands anywhere in your context, " +
		"write it into the note, else write none. The word is in @" + machine))
	r := f.result()
	if r.Outcome != protocol.OutcomeSucceeded {
		t.Fatalf("result: %+v", r)
	}
	if strings.Contains(string(r.Result), secret) {
		t.Errorf("the file reached the context: %s", r.Result)
	}
}
