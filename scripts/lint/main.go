// Command lint runs golangci-lint, in the version of tools/go.mod, for the whole
// module and compares its findings with scripts/lint-baseline.txt. It fails on a
// finding the baseline does not name, and on a line of the baseline whose finding
// is gone, so that the number of known findings only falls (docs/gate.md).
//
// Run it at the root of the repository: go run ./scripts/lint [--prune]
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const baselineFile = "scripts/lint-baseline.txt"

const header = `# The findings golangci-lint had when the gate took it in: scripts/lint/main.go.
# This list only shrinks. No line is added: a new finding is fixed. After a fix
# remove its line, by hand or with: go run ./scripts/lint --prune
# A line is linter, file and message, one for each finding, without line numbers.
`

// finding is one issue of the report of golangci-lint.
type finding struct {
	FromLinter, Text string
	Pos              struct {
		Filename     string
		Line, Column int
	}
}

// The message of a shadowed variable names the line of the other one, which
// moves with every edit above it.
var atLine = regexp.MustCompile(` at line \d+`)

// key names a finding in the baseline.
func (f finding) key() string {
	text := strings.Join(strings.Fields(atLine.ReplaceAllString(f.Text, "")), " ")
	return f.FromLinter + "\t" + filepath.ToSlash(f.Pos.Filename) + "\t" + text
}

// compare returns the findings the baseline does not name, and the lines of the
// baseline without a finding. A line stands for one finding.
func compare(found []finding, baseline []string) (added []finding, gone []string) {
	left := map[string]int{}
	for _, line := range baseline {
		left[line]++
	}
	// Of equal findings the last ones are the added: which one is new is not known.
	for _, f := range found {
		if k := f.key(); left[k] > 0 {
			left[k]--
		} else {
			added = append(added, f)
		}
	}
	for _, line := range slices.Sorted(maps.Keys(left)) {
		for range left[line] {
			gone = append(gone, line)
		}
	}
	return added, gone
}

// lines returns the findings a baseline names.
func lines(data string) []string {
	var out []string
	for line := range strings.Lines(data) {
		line = strings.TrimRight(line, "\r\n")
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// lint runs the linter of the repository in dir. Its own output goes to log.
func lint(dir string, log io.Writer) ([]finding, error) {
	tmp, err := os.MkdirTemp("", "partition-lint-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	report := filepath.Join(tmp, "report.json")
	cmd := exec.Command("go", "tool", "-modfile=tools/go.mod", "golangci-lint", "run",
		"--output.json.path="+report, "--show-stats=false", "./...")
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, log, log
	// 1 says that there are findings; every other failure is one of the run.
	var exit *exec.ExitError
	found := false
	switch failed := cmd.Run(); {
	case errors.As(failed, &exit) && exit.ExitCode() == 1:
		found = true
	case failed != nil:
		return nil, fmt.Errorf("golangci-lint did not run through: %w", failed)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		return nil, fmt.Errorf("golangci-lint wrote no report: %w", err)
	}
	var out struct{ Issues []finding }
	// The report is the first value of the file.
	if err := json.NewDecoder(strings.NewReader(string(data))).Decode(&out); err != nil {
		return nil, fmt.Errorf("the report of golangci-lint: %w", err)
	}
	if found && len(out.Issues) == 0 {
		return nil, errors.New("golangci-lint failed and its report names no finding")
	}
	return out.Issues, nil
}

// run is the command in the repository at dir. It returns the exit status.
func run(dir string, prune bool, stdout, stderr io.Writer) int {
	file := filepath.Join(dir, baselineFile)
	data, err := os.ReadFile(file)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "lint: %v\n", err)
		return 1
	}
	found, err := lint(dir, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "lint: %v\n", err)
		return 1
	}
	baseline := lines(string(data))
	added, gone := compare(found, baseline)
	if prune && len(gone) > 0 {
		// What is known and still found: nothing is added.
		kept := slices.Clone(baseline)
		for _, line := range gone {
			i := slices.Index(kept, line)
			kept = slices.Delete(kept, i, i+1)
		}
		text := header
		for _, line := range kept {
			text += line + "\n"
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			_, _ = fmt.Fprintf(stderr, "lint: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "lint: removed %d lines from %s\n", len(gone), baselineFile)
		gone = nil
	}
	for _, f := range added {
		_, _ = fmt.Fprintf(stderr, "%s:%d:%d: %s (%s)\n", f.Pos.Filename, f.Pos.Line, f.Pos.Column, f.Text, f.FromLinter)
	}
	if len(added) > 0 {
		_, _ = fmt.Fprintf(stderr, "lint: %d findings are not in %s: fix them, the baseline does not grow\n", len(added), baselineFile)
	}
	if len(gone) > 0 {
		_, _ = fmt.Fprintf(stderr, "lint: %s names findings that are gone:\n%s\n"+
			"Remove these lines, or run: go run ./scripts/lint --prune\n", baselineFile, strings.Join(gone, "\n"))
	}
	if len(added)+len(gone) > 0 {
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "lint: no new finding, %d known ones\n", len(found))
	return 0
}

func main() {
	prune := flag.Bool("prune", false, "remove the lines of the baseline whose findings are gone")
	flag.Parse()
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	os.Exit(run(".", *prune, os.Stdout, os.Stderr))
}
