package worker

import (
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Codex CLI is a coding agent of the worker (harness.go), for reviews. Its
// command line, its codex exec --json events, its usage and the messages of its
// account limit are in the files codex*.go and nowhere else.

const (
	// codexModelFlag is how Codex takes the model, codexModelShort the same.
	codexModelFlag  = "--model"
	codexModelShort = "-m"
	// codexDirFlag names one more directory the sandbox may write to.
	codexDirFlag = "--add-dir"
	// codexShellStep is the name of a step that runs a shell command.
	codexShellStep = "shell"
)

// codexCLI is Codex CLI, run with codex exec.
type codexCLI struct{}

// check refuses every argument but those that name a model or one more writable
// directory. Codex has many ways to widen its sandbox (--sandbox, --yolo, -c,
// --profile), so a list of what is refused would miss one.
func (codexCLI) check(h Harness) error {
	if err := checkCodexArgs(h.Args); err != nil {
		return fmt.Errorf("harness %q, args: %w", h.Harness, err)
	}
	for _, name := range slices.Sorted(maps.Keys(h.Tiers)) {
		if err := checkCodexArgs(h.Tiers[name].Args); err != nil {
			return fmt.Errorf("harness %q, tier %q, args: %w", h.Harness, name, err)
		}
	}
	return nil
}

func checkCodexArgs(args []string) error {
	for i := 0; i < len(args); i++ {
		flag, value, joined := strings.Cut(args[i], "=")
		if flag != codexModelFlag && flag != codexModelShort && flag != codexDirFlag {
			return fmt.Errorf("%q is not allowed: only %s and %s are, the sandbox of a session is the worker's",
				flag, codexModelFlag, codexDirFlag)
		}
		if !joined {
			i++
			if i < len(args) {
				value = args[i]
			}
		}
		// A value that looks like a flag would be read as one.
		if value == "" || strings.HasPrefix(value, "-") {
			return fmt.Errorf("%s needs a value", flag)
		}
	}
	return nil
}

// efforts are the levels of model_reasoning_effort.
func (codexCLI) efforts() []string { return []string{"low", "medium", "high", "xhigh", "max"} }

func (codexCLI) fixes(h Harness, tier string) (model, effort bool) {
	for _, args := range [][]string{h.Args, h.Tiers[tier].Args} {
		model = model || namesFlag(args, codexModelFlag) || namesFlag(args, codexModelShort)
	}
	return model, false
}

func (codexCLI) start(s sessionStart) agentSession {
	return &codexSession{sessionStart: s, used: usageCount{effort: s.tier.Effort}}
}

// command runs codex exec in a sandbox that writes to the worktree and the
// temporary directory only, with the network gh needs. Nothing asks for an
// approval, and neither the config and rules of the machine nor those of the
// branch under review can widen this.
func (s *codexSession) command() *exec.Cmd {
	args := []string{"exec", "--json",
		"--sandbox", "workspace-write",
		"-c", `approval_policy="never"`,
		"-c", "sandbox_workspace_write.network_access=true",
		// The worker has held back the secrets; a filter of Codex for names
		// with KEY would break the GIT_CONFIG_KEY_n of the session.
		"-c", "shell_environment_policy.ignore_default_excludes=true",
		"--ignore-user-config", "--ignore-rules",
		codexDirFlag, s.temp}
	if s.model != "" {
		args = append(args, codexModelFlag, s.model)
	}
	if s.tier.Effort != "" {
		args = append(args, "-c", `model_reasoning_effort="`+s.tier.Effort+`"`)
	}
	args = append(args, s.harness.Args...)
	args = append(args, s.tier.Args...)
	// "-" reads the prompt from stdin.
	cmd := exec.Command(s.harness.Command, append(args, "-")...)
	cmd.Dir = s.dir
	// codex exec has no flag for a system prompt, so the instructions of the
	// worker follow the task.
	cmd.Stdin = strings.NewReader(s.prompt + "\n\n" + s.instructions)
	return cmd
}

// limit reports the limit the events named, else what the standard error of a
// failed session says.
func (s *codexSession) limit(failed bool, errorOutput string) (time.Time, bool) {
	if failed && s.resetsAt.IsZero() {
		if reset, ok := parseCodexLimit(errorOutput, time.Now()); ok {
			s.resetsAt = reset
		}
	}
	return s.resetsAt, !s.resetsAt.IsZero()
}
