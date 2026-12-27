package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func issue(linter, file, text string, line int) finding {
	f := finding{FromLinter: linter, Text: text}
	f.Pos.Filename, f.Pos.Line = file, line
	return f
}

// stub puts a go in place that runs a linter with these findings and this exit
// status, and returns a repository with this baseline. report is the content of
// the report; with "" none is written.
func stub(t *testing.T, baseline, report, status string) string {
	t.Helper()
	dir, bin := t.TempDir(), t.TempDir()
	given := filepath.Join(bin, "report.json")
	script := "#!/bin/sh\n" +
		"[ \"$1 $2 $3 $4\" = 'tool -modfile=tools/go.mod golangci-lint run' ] || exit 64\n" +
		"for a; do case $a in --output.json.path=*) [ ! -e \"$REPORT\" ] || cp \"$REPORT\" \"${a#*=}\" ;; esac; done\n" +
		"exit " + status + "\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if report != "" {
		if err := os.WriteFile(given, []byte(report), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("REPORT", given)
	if err := os.Mkdir(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, baselineFile), []byte(baseline), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func report(t *testing.T, findings ...finding) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"Issues": findings})
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

const known = "# a comment\n\nerrcheck\ta.go\tnot checked\ngovet\tb.go\tshadow: declaration of \"err\" shadows declaration\n"

var (
	unchecked = issue("errcheck", "a.go", "not checked", 3)
	shadowed  = issue("govet", "b.go", `shadow: declaration of "err" shadows declaration at line 12`, 20)
)

func TestOnlyTheFindingsOfTheBaselinePass(t *testing.T) {
	for _, c := range []struct {
		name     string
		findings []finding
		status   string
		says     []string
		not      string
	}{
		{name: "the known findings, at other lines", findings: []finding{unchecked, shadowed}, status: "1"},
		{name: "a new finding", findings: []finding{unchecked, shadowed, issue("unused", "c.go", "f is unused", 7)}, status: "1",
			says: []string{"c.go:7:0: f is unused (unused)", "1 findings are not in"}, not: "are gone"},
		{name: "a known finding once more", findings: []finding{unchecked, shadowed, issue("errcheck", "a.go", "not checked", 9)}, status: "1",
			says: []string{"a.go:9:0: not checked", "1 findings are not in"}},
		{name: "a finding that is gone", findings: []finding{unchecked}, status: "1",
			says: []string{"names findings that are gone", "govet\tb.go\tshadow"}, not: "are not in"},
		{name: "every finding is gone", status: "0",
			says: []string{"names findings that are gone", "errcheck\ta.go\tnot checked"}},
	} {
		dir := stub(t, known, report(t, c.findings...), c.status)
		var stdout, stderr bytes.Buffer
		code := run(dir, false, &stdout, &stderr)
		if want := min(len(c.says), 1); code != want {
			t.Errorf("%s: status %d, want %d: %s", c.name, code, want, stderr.String())
		}
		for _, want := range c.says {
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("%s: not said: %q in %q", c.name, want, stderr.String())
			}
		}
		if c.not != "" && strings.Contains(stderr.String(), c.not) {
			t.Errorf("%s: said: %q", c.name, stderr.String())
		}
		if got, err := os.ReadFile(filepath.Join(dir, baselineFile)); err != nil || string(got) != known {
			t.Errorf("%s: the baseline changed: %q, %v", c.name, got, err)
		}
	}
}

func TestARunThatFailedDoesNotPass(t *testing.T) {
	for name, c := range map[string]struct{ report, status string }{
		"a failure of the linter":          {report(t), "3"},
		"a timeout with a partial report":  {report(t, unchecked, shadowed), "4"},
		"no report":                        {"", "0"},
		"a report that is none":            {"{", "1"},
		"findings the report does not say": {report(t), "1"},
	} {
		// An empty baseline: nothing but the failure itself lets the run fail.
		dir := stub(t, "", c.report, c.status)
		var stdout, stderr bytes.Buffer
		if code := run(dir, true, &stdout, &stderr); code != 1 || stdout.Len() != 0 {
			t.Errorf("%s: status %d: %s %s", name, code, stdout.String(), stderr.String())
		}
	}
	dir := stub(t, "", report(t), "0")
	if err := os.Remove(filepath.Join(dir, baselineFile)); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run(dir, false, &stdout, &stderr); code != 1 {
		t.Errorf("without a baseline: status %d: %s", code, stdout.String())
	}
}

func TestPruneOnlyRemoves(t *testing.T) {
	added := issue("unused", "c.go", "f is unused", 7)
	dir := stub(t, known, report(t, unchecked, added), "1")
	var stdout, stderr bytes.Buffer
	if code := run(dir, true, &stdout, &stderr); code != 1 {
		t.Errorf("a new finding beside a gone one: status %d", code)
	}
	data, err := os.ReadFile(filepath.Join(dir, baselineFile))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := lines(string(data)), []string{"errcheck\ta.go\tnot checked"}; !slices.Equal(got, want) || !strings.HasPrefix(string(data), header) {
		t.Errorf("the baseline: %q", data)
	}
	// Of two equal lines one goes with one of the two findings.
	dir = stub(t, "errcheck\ta.go\tnot checked\nerrcheck\ta.go\tnot checked\n", report(t, unchecked), "1")
	if code := run(dir, true, &stdout, &stderr); code != 0 {
		t.Errorf("status %d: %s", code, stderr.String())
	}
	data, err = os.ReadFile(filepath.Join(dir, baselineFile))
	if got := lines(string(data)); err != nil || len(got) != 1 {
		t.Errorf("the baseline: %q, %v", data, err)
	}
}

// golangci-lint leaves findings out of a report unless it is told not to, and
// one that is left out passes the gate.
func TestNoFindingIsLeftOutOfARun(t *testing.T) {
	data, err := os.ReadFile("../../.golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"max-issues-per-linter: 0", "max-same-issues: 0", "uniq-by-line: false"} {
		if !strings.Contains(string(data), "\n  "+want+"\n") {
			t.Errorf(".golangci.yml does not set %q", want)
		}
	}
}
