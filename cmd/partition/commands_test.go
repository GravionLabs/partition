package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// A command starts a line of the usage text at an indent of two; deeper
	// lines go on with the one before.
	usageLine = regexp.MustCompile(`(?m)^  ([a-z].*)$`)
	// A command of docs/commands.md is the first cell of a row of a table.
	commandRow = regexp.MustCompile("(?m)^\\| `partition ([^`]+)` \\|(.*)\\|(.*)\\|$")
	word       = regexp.MustCompile(`^[a-z][a-z-]*$`)
)

// commandName returns the words that name a command, without its arguments and
// the description beside it.
func commandName(line string) string {
	line, _, _ = strings.Cut(line, "  ")
	var words []string
	for _, w := range strings.Fields(line) {
		if !word.MatchString(w) {
			break
		}
		words = append(words, w)
	}
	return strings.Join(words, " ")
}

func TestEveryCommandOfTheUsageHasALineInTheDocs(t *testing.T) {
	t.Parallel()
	var inUsage []string
	for _, m := range usageLine.FindAllStringSubmatch(usage, -1) {
		inUsage = append(inUsage, commandName(m[1]))
	}
	page, err := os.ReadFile("../../docs/commands.md")
	if err != nil {
		t.Fatal(err)
	}
	var inDocs []string
	for _, m := range commandRow.FindAllStringSubmatch(string(page), -1) {
		name := commandName(m[1])
		inDocs = append(inDocs, name)
		if strings.TrimSpace(m[2]) == "" || !strings.Contains(m[3], "](") {
			t.Errorf("the line of %q needs a purpose and a link to the details", name)
		}
	}
	slices.Sort(inUsage)
	inUsage = slices.Compact(inUsage) // one command may have two forms
	slices.Sort(inDocs)
	if len(inUsage) == 0 {
		t.Fatal("no command found in the usage text")
	}
	for _, name := range inUsage {
		if !slices.Contains(inDocs, name) {
			t.Errorf("docs/commands.md has no line for %q", name)
		}
	}
	for _, name := range inDocs {
		if !slices.Contains(inUsage, name) {
			t.Errorf("docs/commands.md lists %q, which the usage text does not", name)
		}
	}
	if len(inDocs) != len(slices.Compact(slices.Clone(inDocs))) {
		t.Errorf("docs/commands.md lists a command twice: %v", inDocs)
	}
}

func TestCommandName(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"version                        print the version":   "version",
		"user grant <name> <owner/repo> let the workers":     "user grant",
		"issue ready --check [--config <file>] <owner/repo>": "issue ready",
		"status --dispatcher <url> --token-file <file>":      "status",
		"token create-read <user> [--all]":                   "token create-read",
	} {
		if got := commandName(line); got != want {
			t.Errorf("commandName(%q) = %q, want %q", line, got, want)
		}
	}
}
