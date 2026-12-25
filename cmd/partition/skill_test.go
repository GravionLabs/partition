package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// A command of the skill is a line of a sh block or a code span.
	shellBlock  = regexp.MustCompile("(?ms)^ *```sh\n(.*?)^ *```$")
	codeSpan    = regexp.MustCompile("`([^`\n]+)`")
	longFlag    = regexp.MustCompile(`--([a-z][a-z-]*)`)
	definedFlag = regexp.MustCompile(`\.(?:Bool|String|Int|Duration|Func)(?:Var)?\((?:&\w+, )?"([a-z][a-z-]*)"`)
)

// usageFlags returns the flags the usage text names for each command.
func usageFlags() map[string][]string {
	_, list, _ := strings.Cut(usage, "Commands:\n")
	list, _, _ = strings.Cut(list, "\n\n")
	commands := map[string][]string{}
	name := ""
	for line := range strings.Lines(list) {
		if m := usageLine.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
			name = commandName(m[1])
			commands[name] = append(commands[name], "")
		}
		for _, m := range longFlag.FindAllStringSubmatch(line, -1) {
			commands[name] = append(commands[name], m[1])
		}
	}
	// "[keys]" of add stands for those of set.
	commands["settings repo add"] = append(commands["settings repo add"], commands["settings repo set"]...)
	return commands
}

// skillProblem returns what a command line or code span of the skill names
// that the binary does not have, or "".
func skillProblem(line string, commands map[string][]string, defined []string) string {
	line = strings.TrimSpace(line)
	var flags []string
	for _, m := range longFlag.FindAllStringSubmatch(line, -1) {
		flags = append(flags, m[1])
	}
	rest, isCommand := strings.CutPrefix(line, "partition ")
	if !isCommand {
		// A flag named on its own belongs to some command.
		if strings.HasPrefix(line, "--") {
			for _, f := range flags {
				if !slices.Contains(defined, f) {
					return "no command has the flag --" + f
				}
			}
		}
		return ""
	}
	words := strings.Fields(commandName(rest))
	// The longest command of the usage that the words start with; arguments that
	// look like words follow it.
	name, known, ok := "", []string(nil), false
	for n := len(words); n > 0 && !ok; n-- {
		name = strings.Join(words[:n], " ")
		known, ok = commands[name]
	}
	if !ok {
		return "the binary has no such command"
	}
	for _, f := range flags {
		if !slices.Contains(known, f) || !slices.Contains(defined, f) {
			return "`partition " + name + "` has no flag --" + f
		}
	}
	return ""
}

// flagsOfSources returns the flags the commands define.
func flagsOfSources(t *testing.T) []string {
	t.Helper()
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") {
			continue
		}
		content, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range definedFlag.FindAllStringSubmatch(string(content), -1) {
			names = append(names, m[1])
		}
	}
	return names
}

func TestEveryCommandAndFlagOfTheSkillExists(t *testing.T) {
	t.Parallel()
	commands, defined := usageFlags(), flagsOfSources(t)
	found := 0
	err := filepath.WalkDir("../../skills", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var lines []string
		for _, block := range shellBlock.FindAllStringSubmatch(string(content), -1) {
			lines = append(lines, strings.Split(block[1], "\n")...)
		}
		for _, span := range codeSpan.FindAllStringSubmatch(shellBlock.ReplaceAllString(string(content), ""), -1) {
			lines = append(lines, span[1])
		}
		for _, line := range lines {
			if strings.HasPrefix(strings.TrimSpace(line), "partition ") {
				found++
			}
			if problem := skillProblem(line, commands, defined); problem != "" {
				t.Errorf("%s: %q: %s", path, strings.TrimSpace(line), problem)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no command found in the skill")
	}
}

func TestSkillProblem(t *testing.T) {
	t.Parallel()
	commands, defined := usageFlags(), flagsOfSources(t)
	for _, fine := range []string{
		"partition status --dispatcher <url> --repo <owner/repo> --json",
		"partition settings repo add <owner/repo> --base <branch> --release",
		"partition slots <user> <worker> <n> --until <time>",
		"partition help",
		"--pid-file",
		"agent:handover",
	} {
		if problem := skillProblem(fine, commands, defined); problem != "" {
			t.Errorf("%q: %s", fine, problem)
		}
	}
	for _, bad := range []string{
		"partition frobnicate",
		"partition item drop <owner/repo#n>",
		"partition status --verbose",
		"partition pause --until <time>",
		"--no-such-flag",
	} {
		if skillProblem(bad, commands, defined) == "" {
			t.Errorf("%q passes", bad)
		}
	}
}

// A row of a table of the reference: the command and when to use it.
var whenRow = regexp.MustCompile("(?m)^\\| `partition ([^`]+)` \\| *([^|\n]*?) *\\|$")

func TestTheSkillSaysWhenToUseEveryCommandOfReleasesTasksAndTheNotifier(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("../../skills/partition/references/releases.md")
	if err != nil {
		t.Fatal(err)
	}
	when := map[string]string{}
	for _, row := range whenRow.FindAllStringSubmatch(string(content), -1) {
		when[commandName(row[1])] = row[2]
	}
	found := map[string]bool{}
	for name := range usageFlags() {
		group, _, _ := strings.Cut(name, " ")
		if group != "release" && group != "task" && group != "notify" {
			continue
		}
		found[group] = true
		if when[name] == "" {
			t.Errorf("the reference does not say when to use `partition %s`", name)
		}
	}
	if len(found) != 3 {
		t.Errorf("the usage has commands of %v only", found)
	}
}
