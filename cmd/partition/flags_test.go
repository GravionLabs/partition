package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// A table of flags of docs/commands.md stands below a heading that names
	// its commands.
	flagHeading = regexp.MustCompile("^### (`partition [^`]+`(?:, `partition [^`]+`)*)$")
	// A pipe in the code span of a flag is escaped: GitHub splits the cells
	// of a table at it there too.
	flagRow = regexp.MustCompile("^\\| `--([a-z][a-z-]*)(?:[ =](?:\\\\\\||[^`|])*)?` \\|(.*)\\|$")
	// A flag that a command reads without a flag set is a string of its own.
	handFlag = regexp.MustCompile(`"--([a-z][a-z-]*)"`)
)

// handParsed are the flags that no flag set defines, by their command.
var handParsed = map[string][]string{"token create-read": {"all"}}

// notOfACommand are strings of that form that are no flag of a command:
// another spelling of help, and a flag of the program hostname.
var notOfACommand = []string{"help", "hostname"}

// refused are the commands that share a flag set and take only some of it.
var refused = map[string][]string{
	"settings repo on":     {"by"},
	"settings repo off":    {"by"},
	"settings repo remove": {"by"},
	"settings repo show":   {},
}

// flagsOfHelp returns the flags of the flag set of a command, none for a
// command without one.
func flagsOfHelp(name string) []string {
	var out, errs bytes.Buffer
	run(append(strings.Fields(name), "-h"), &out, &errs)
	_, help, ok := strings.Cut(errs.String(), "Usage of ")
	if !ok {
		return nil
	}
	var flags []string
	for _, m := range helpFlag.FindAllStringSubmatch(help, -1) {
		flags = append(flags, m[1])
	}
	return flags
}

// documentedFlags returns the flags of the tables below "## Flags", by command.
func documentedFlags(t *testing.T, page string) map[string][]string {
	t.Helper()
	_, section, ok := strings.Cut(page, "\n## Flags\n")
	if !ok {
		t.Fatal("docs/commands.md has no section Flags")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	documented := map[string][]string{}
	var commands []string
	for line := range strings.Lines(section) {
		line = strings.TrimRight(line, "\n")
		if strings.HasPrefix(line, "### ") {
			m := flagHeading.FindStringSubmatch(line)
			if m == nil {
				t.Fatalf("%q does not name commands", line)
			}
			commands = nil
			for _, span := range codeSpan.FindAllStringSubmatch(m[1], -1) {
				name := strings.TrimPrefix(span[1], "partition ")
				if _, twice := documented[name]; twice {
					t.Errorf("%q has two tables of flags", name)
				}
				documented[name] = []string{}
				commands = append(commands, name)
			}
			continue
		}
		m := flagRow.FindStringSubmatch(line)
		if m == nil {
			if strings.HasPrefix(line, "| `") {
				t.Errorf("%q is not a row of a flag", line)
			}
			continue
		}
		if strings.TrimSpace(m[2]) == "" {
			t.Errorf("--%s of %v has no line", m[1], commands)
		}
		for _, name := range commands {
			if slices.Contains(documented[name], m[1]) {
				t.Errorf("--%s of %q is listed twice", m[1], name)
			}
			documented[name] = append(documented[name], m[1])
		}
	}
	return documented
}

// flagProblems compares the flags of the code with those of the page.
func flagProblems(code, documented map[string][]string) []string {
	var problems []string
	names := maps.Clone(code)
	maps.Copy(names, documented)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		for _, f := range code[name] {
			if !slices.Contains(documented[name], f) {
				problems = append(problems, "docs/commands.md has no --"+f+" of partition "+name)
			}
		}
		for _, f := range documented[name] {
			if !slices.Contains(code[name], f) {
				problems = append(problems, "docs/commands.md lists --"+f+", which partition "+name+" does not have")
			}
		}
	}
	return problems
}

// Not parallel: it sets environment variables.
func TestEveryFlagOfEveryCommandHasALineInTheDocs(t *testing.T) {
	// Without a database no command does anything when it is asked for -h.
	t.Setenv(envDatabaseURL, "")
	code := map[string][]string{}
	for name := range usageFlags() {
		flags := flagsOfHelp(name)
		if only, ok := refused[name]; ok {
			flags = only
		}
		flags = append(flags, handParsed[name]...)
		if len(flags) != 0 {
			code[name] = flags
		}
	}
	page, err := os.ReadFile("../../docs/commands.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := documentedFlags(t, string(page))
	for _, problem := range flagProblems(code, documented) {
		t.Error(problem)
	}

	// A flag set of a command that the usage does not name, and a flag that is
	// read by hand, would be missed above.
	all := slices.Concat(slices.Collect(maps.Values(code))...)
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := flagsOfSources(t)
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") {
			continue
		}
		content, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range handFlag.FindAllStringSubmatch(string(content), -1) {
			found = append(found, m[1])
		}
	}
	for _, f := range found {
		if !slices.Contains(all, f) && !slices.Contains(notOfACommand, f) {
			t.Errorf("--%s is in the sources and in no table of docs/commands.md", f)
		}
	}
}

// Not parallel: it sets environment variables.
func TestSharedFlagSetsRefuseTheRest(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	all := flagsOfHelp("settings repo add")
	if len(all) == 0 {
		t.Fatal("no flags found")
	}
	for name, takes := range refused {
		args := strings.Fields(name)
		if name != "settings repo show" {
			args = append(args, "acme/shop", "--by=alice")
		}
		for _, f := range all {
			if slices.Contains(takes, f) {
				continue
			}
			var out, errs bytes.Buffer
			value := "--" + f + "=x"
			if slices.Contains([]string{"close-issues", "delete-branches", "flaky-issues", "red-base-issues", "dependency-issues", "proposals", "plan-issues", "release", "test", "accept-by-label", "old-labels-ended"}, f) {
				value = "--" + f
			}
			if rc := run(append(slices.Clone(args), value), &out, &errs); rc != 2 {
				t.Errorf("partition %s takes %s: %d %s", name, value, rc, errs.String())
			}
		}
	}
}

func TestFlagProblemsBothWays(t *testing.T) {
	t.Parallel()
	got := flagProblems(
		map[string][]string{"a": {"new", "both"}},
		map[string][]string{"a": {"both", "gone"}, "b": {"x"}},
	)
	if len(got) != 3 {
		t.Errorf("problems: %v", got)
	}
}

func TestFlagRowRefusesAnUnescapedPipe(t *testing.T) {
	t.Parallel()
	for row, want := range map[string]bool{
		"| `--format <format>` | `markdown` or `json` |": true,
		"| `--format <markdown\\|json>` | the format |":  true,
		"| `--format <markdown|json>` | the format |":    false,
	} {
		if got := flagRow.MatchString(row); got != want {
			t.Errorf("%q: %v, want %v", row, got, want)
		}
	}
}

// The table of the flags of settings repo of the configuration is compared with
// the flags of the command.
// Not parallel: it sets environment variables.
func TestTheTableOfSettingsRepoHasTheFlagsOfTheCommand(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	page, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(page), "| Flag of `settings repo add` and `set` | Meaning |\n| :-- | :-- |\n")
	if !ok {
		t.Fatal("docs/configuration.md has no table of the flags of settings repo")
	}
	table, _, _ = strings.Cut(table, "\n\n")
	var listed []string
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 4 || strings.TrimSpace(cells[2]) == "" {
			t.Fatalf("%q is not a flag with its meaning", line)
		}
		for _, m := range longFlag.FindAllStringSubmatch(cells[1], -1) {
			listed = append(listed, m[1])
		}
	}
	code := map[string][]string{"settings repo add": flagsOfHelp("settings repo add"), "settings repo set": flagsOfHelp("settings repo set")}
	for _, problem := range flagProblems(code, map[string][]string{"settings repo add": listed, "settings repo set": listed}) {
		t.Errorf("table of docs/configuration.md: %s", strings.ReplaceAll(problem, "docs/commands.md", "it"))
	}
}
