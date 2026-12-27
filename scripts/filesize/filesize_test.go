// Package filesize_test keeps the Go files and functions of the repository from
// growing into ones that hold everything.
package filesize_test

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// limit is the most lines a Go file has that is no test.
const limit = 800

// longer are the files above the limit with their lines. The list only
// shrinks: no file is added and no number is raised.
var longer = map[string]int{
	"internal/dispatcher/proposal.go": 1079,
	"internal/dispatcher/read.go":     877,
	"internal/dispatcher/server.go":   1070,
	"internal/fake/fake.go":           1349,
	"internal/flow/default.go":        1782,
	"internal/github/tracker.go":      828,
	"internal/protocol/read.go":       1648,
	"internal/report/report.go":       908,
	"internal/store/jobs.go":          915,
	"internal/store/read.go":          1149,
}

// faults compares the lines of the files with the limit and the list.
func faults(files, listed map[string]int) []string {
	var out []string
	for _, file := range slices.Sorted(maps.Keys(files)) {
		lines := files[file]
		was, ok := listed[file]
		switch {
		case !ok && lines > limit:
			out = append(out, fmt.Sprintf("%s has %d lines, more than %d: move a responsibility to a file of its own", file, lines, limit))
		case ok && lines > was:
			out = append(out, fmt.Sprintf("%s grew from %d to %d lines: put what is new in a file of its own, the number is not raised", file, was, lines))
		case ok && lines <= limit:
			out = append(out, fmt.Sprintf("%s has %d lines, at most %d: take it out of the list", file, lines, limit))
		case ok && lines < was:
			out = append(out, fmt.Sprintf("%s shrank from %d to %d lines: lower its number in the list", file, was, lines))
		}
	}
	for _, file := range slices.Sorted(maps.Keys(listed)) {
		if _, ok := files[file]; !ok {
			out = append(out, fmt.Sprintf("%s is gone: take it out of the list", file))
		}
	}
	return out
}

// sources are the Go files of the repository that are no test, by their path
// from its root.
func sources(t *testing.T) map[string][]byte {
	t.Helper()
	const root = "../.."
	// Also a new file that is not added yet, but none git ignores.
	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.go")
	cmd.Dir = root
	names, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	files := map[string][]byte{}
	for name := range strings.SplitSeq(strings.TrimRight(string(names), "\x00"), "\x00") {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue // deleted, not committed yet
		}
		if err != nil {
			t.Fatal(err)
		}
		files[name] = data
	}
	if len(files) == 0 {
		t.Fatal("git names no Go file")
	}
	return files
}

func TestGoFilesHaveAtMostTheLimitOfLines(t *testing.T) {
	t.Parallel()
	files := map[string]int{}
	for name, data := range sources(t) {
		files[name] = bytes.Count(data, []byte("\n"))
	}
	for _, fault := range faults(files, longer) {
		t.Errorf("%s (scripts/filesize/filesize_test.go)", fault)
	}
}

func TestFaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		files, listed map[string]int
		want          string
	}{
		{"at the limit", map[string]int{"a.go": limit}, nil, ""},
		{"a new file over the limit", map[string]int{"a.go": limit + 1}, nil, "move a responsibility"},
		{"listed as it is", map[string]int{"a.go": 900}, map[string]int{"a.go": 900}, ""},
		{"a listed file that grew", map[string]int{"a.go": 901}, map[string]int{"a.go": 900}, "grew from 900 to 901"},
		{"a listed file that shrank", map[string]int{"a.go": 850}, map[string]int{"a.go": 900}, "lower its number"},
		{"a listed file at the limit", map[string]int{"a.go": limit}, map[string]int{"a.go": 900}, "take it out of the list"},
		{"a listed file that is gone", nil, map[string]int{"a.go": 900}, "is gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := faults(tt.files, tt.listed)
			if tt.want == "" && len(got) != 0 || tt.want != "" && (len(got) != 1 || !strings.Contains(got[0], tt.want)) {
				t.Errorf("faults = %q, want %q", got, tt.want)
			}
		})
	}
}
