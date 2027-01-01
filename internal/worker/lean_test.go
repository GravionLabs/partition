package worker

import (
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheCommandOfASessionHasTheLeanFlagsOnlyWhenAsked(t *testing.T) {
	args := func(lean bool) []string {
		return claudeCode{}.start(sessionStart{
			harness: Harness{Command: "claude", Args: []string{"--permission-mode", "auto"}},
			tier:    Tier{Effort: "high"}, model: "opus", temp: "/t", instructions: "i", lean: lean,
		}).command().Args[1:]
	}
	usual := []string{"-p", "--output-format", "stream-json", "--verbose", "--add-dir", "/t",
		"--append-system-prompt", "i", "--model", "opus", "--effort", "high", "--permission-mode", "auto"}
	if got := args(false); !slices.Equal(got, usual) {
		t.Errorf("without the setting: %q", got)
	}
	want := append(slices.Clone(usual), "--disallowedTools", "Workflow", "ListAgents", "ReportFindings",
		"--settings", `{"syncClaudeAiSkills":false,"disableClaudeAiConnectors":true,"disableBundledSkills":true}`)
	if got := args(true); !slices.Equal(got, want) {
		t.Errorf("with the setting: %q", got)
	}
}

func TestLeanSessionsHoldFromTheNextSessionOn(t *testing.T) {
	f := newFixture(t)
	for revision, lean := range []bool{false, true, false} {
		f.apply(int64(revision+1), protocol.WorkerValues{LeanSessions: &lean})
		f.run(job("ok"))

		args := strings.Split(f.traced("args"), "\n")
		if got := slices.Contains(args, "--disallowedTools"); got != lean || slices.Contains(args, "--settings") != lean {
			t.Errorf("lean %v: %q", lean, args)
		}
		var usage *protocol.Usage
		f.dispatcher.snapshot(func() { usage = f.dispatcher.results[revision].Usage })
		if usage == nil || usage.LeanSessions != lean {
			t.Errorf("lean %v: usage %+v", lean, usage)
		}
	}
}

func TestAWorkerWithSettingsInItsArgumentsRefusesLeanSessions(t *testing.T) {
	for name, harness := range map[string]string{
		"args of the harness": "args: [--settings, x.json]",
		"args of a tier":      "tiers: {strong: {args: [--settings=x.json]}}",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.with("harnesses: [{harness: claude, accounts: [a], " + harness + "}]\n")
			in := f.apply(1, protocol.WorkerValues{LeanSessions: ptr(true), Grace: ptr("1m")})

			want := protocol.RefusedSetting{Key: "lean_sessions", Reason: "args of worker.yaml hold --settings"}
			if in.lean || !slices.Equal(in.refused, []protocol.RefusedSetting{want}) || !in.sent[keyGrace] {
				t.Errorf("%+v", in)
			}
			if in := f.apply(2, protocol.WorkerValues{LeanSessions: ptr(false)}); in.refused != nil {
				t.Errorf("off is refused: %+v", in.refused)
			}
		})
	}
}
