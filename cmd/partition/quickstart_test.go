package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// shellJoints separate the commands of one line.
var shellJoints = regexp.MustCompile(`&&|\|\||[;|()]`)

// pageCommands returns the commands of partition a Markdown page has, each with
// its arguments: in its shell blocks and in its code spans.
func pageCommands(text string) []string {
	var lines []string
	for _, block := range shellBlock.FindAllStringSubmatch(text, -1) {
		joined := strings.ReplaceAll(block[1], "\\\n", " ")
		lines = append(lines, strings.Split(joined, "\n")...)
	}
	for _, span := range codeSpan.FindAllStringSubmatch(shellBlock.ReplaceAllString(text, ""), -1) {
		lines = append(lines, span[1])
	}
	var commands []string
	for _, line := range lines {
		for _, part := range shellJoints.Split(line, -1) {
			fields := strings.Fields(part)
			if len(fields) > 1 && (fields[0] == "partition" || fields[0] == "./partition") {
				commands = append(commands, strings.Join(fields[1:], " "))
			}
		}
	}
	return commands
}

// quickStartProblem returns what a command of the quick start names that the
// binary does not have, or "". It is the check of the skill, and a command that
// has others below it, as worker has worker kept, takes no other word.
func quickStartProblem(command string, commands map[string][]string, defined []string) string {
	fields := strings.Fields(command)
	for n := len(fields) - 1; n > 0; n-- {
		name := strings.Join(fields[:n], " ")
		if _, ok := commands[name]; !ok {
			continue
		}
		for other := range commands {
			if strings.HasPrefix(other, name+" ") && word.MatchString(fields[n]) {
				if _, ok := commands[name+" "+fields[n]]; !ok && !strings.HasPrefix(other, name+" "+fields[n]+" ") {
					return "the binary has no such command"
				}
			}
		}
		break
	}
	return skillProblem("partition "+command, commands, defined)
}

func TestEveryCommandOfTheQuickStartIsOneOfTheBinary(t *testing.T) {
	t.Parallel()
	known, defined := usageFlags(), flagsOfSources(t)
	commands := pageCommands(readText(t, "../../docs/quick-start.md"))
	for _, command := range commands {
		if why := quickStartProblem(command, known, defined); why != "" {
			t.Errorf("docs/quick-start.md: partition %s: %s", command, why)
		}
	}
	// The steps of the page are read at all.
	for _, want := range []string{"db migrate", "cert init", "token create", "config check", "dispatch", "worker", "issue ready", "status", "cert ca", "user link"} {
		if !slices.ContainsFunc(commands, func(c string) bool { return c == want || strings.HasPrefix(c, want+" ") }) {
			t.Errorf("docs/quick-start.md: the command partition %s was not found", want)
		}
	}
}

func TestPageCommands(t *testing.T) {
	t.Parallel()
	page := "Run `partition status` and edit `partition.yaml`.\n\n  ```sh\n  (umask 077; partition token create alice server > server.token)\n" +
		"  go build -o partition ./cmd/partition\n  partition dispatch --listen x \\\n    --config y\n  ```\n"
	want := []string{"token create alice server > server.token", "dispatch --listen x --config y", "status"}
	got := pageCommands(page)
	for i := range got {
		got[i] = strings.Join(strings.Fields(got[i]), " ")
	}
	if !slices.Equal(got, want) {
		t.Errorf("commands %q, want %q", got, want)
	}
}

func TestQuickStartProblem(t *testing.T) {
	t.Parallel()
	known, defined := usageFlags(), flagsOfSources(t)
	for _, fine := range []string{"version", "db migrate", "settings repo on acme/shop --by alice", "worker --config w", "worker kept list --config w"} {
		if why := quickStartProblem(fine, known, defined); why != "" {
			t.Errorf("%q is refused: %s", fine, why)
		}
	}
	for _, bad := range []string{"frobnicate", "db frobnicate", "user", "worker frobnicate", "status --frobnicate"} {
		if quickStartProblem(bad, known, defined) == "" {
			t.Errorf("%q passes", bad)
		}
	}
}
