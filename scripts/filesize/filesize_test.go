// Package filesize_test keeps the Go files and functions of the repository and
// the TypeScript files of the web app from growing into ones that hold
// everything.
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

// kind is one sort of file with its limit.
type kind struct {
	// pattern is what git lists, and test the end of the name of a test file.
	pattern, test string
	// limit is the most lines a file has that is no test.
	limit int
	// split says what to move out of a new file above the limit.
	split string
	// longer are the files above the limit with their lines. The list only
	// shrinks: no file is added and no number is raised.
	longer map[string]int
}

var goFiles = kind{
	pattern: "*.go",
	test:    "_test.go",
	limit:   800,
	split:   "move a responsibility to a file of its own",
	longer: map[string]int{
		"internal/dispatcher/proposal.go": 1079,
		"internal/dispatcher/read.go":     877,
		"internal/dispatcher/server.go":   1070,
		"internal/fake/fake.go":           1349,
		"internal/flow/default.go":        1782,
		"internal/github/tracker.go":      828,
		"internal/protocol/read.go":       1562,
		"internal/report/report.go":       908,
		"internal/store/jobs.go":          915,
		"internal/store/read.go":          1090,
	},
}

var webFiles = kind{
	pattern: "web/src/*.ts", // the * of git also covers folders
	test:    ".spec.ts",
	limit:   500,
	split:   "move the template and styles of a part into a component of its own, then rules without Angular into a file with a test",
	longer: map[string]int{
		"web/src/app/dashboard/dashboard-page.ts":     725,
		"web/src/app/dashboard/quality.ts":            511,
		"web/src/app/data/read.ts":                    870,
		"web/src/app/item/item.ts":                    513,
		"web/src/app/item/timeline.ts":                501,
		"web/src/app/room/view.ts":                    626,
		"web/src/app/settings/repository-settings.ts": 693,
		"web/src/app/settings/settings-page.ts":       1086,
		"web/src/testing/dispatcher.ts":               663,
	},
}

// faults compares the lines of the files with the limit and the list of k.
func (k kind) faults(files map[string]int) []string {
	limit, listed := k.limit, k.longer
	var out []string
	for _, file := range slices.Sorted(maps.Keys(files)) {
		lines := files[file]
		was, ok := listed[file]
		switch {
		case !ok && lines > limit:
			out = append(out, fmt.Sprintf("%s has %d lines, more than %d: %s", file, lines, limit, k.split))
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

func TestGoFilesHaveAtMostTheLimitOfLines(t *testing.T) {
	t.Parallel()
	check(t, goFiles)
}

func TestWebFilesHaveAtMostTheLimitOfLines(t *testing.T) {
	t.Parallel()
	check(t, webFiles)
}

// check holds the files of the repository to the limit and the list of k.
func check(t *testing.T, k kind) {
	t.Helper()
	const root = "../.."
	files := k.count(t, root)
	if len(files) == 0 {
		t.Fatalf("git names no file %s", k.pattern)
	}
	for _, fault := range k.faults(files) {
		t.Errorf("%s (scripts/filesize/filesize_test.go)", fault)
	}
}

// count returns the lines of the files of k in the repository at root.
func (k kind) count(t *testing.T, root string) map[string]int {
	t.Helper()
	files := map[string]int{}
	for name, data := range k.sources(t, root) {
		files[name] = bytes.Count(data, []byte("\n"))
	}
	return files
}

// sources returns the files of k that are no test, by their path from the
// repository at root.
func (k kind) sources(t *testing.T, root string) map[string][]byte {
	t.Helper()
	// Also a new file that is not added yet, but none git ignores.
	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", k.pattern)
	cmd.Dir = root
	names, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	files := map[string][]byte{}
	for name := range strings.SplitSeq(strings.TrimRight(string(names), "\x00"), "\x00") {
		if name == "" || strings.HasSuffix(name, k.test) {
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
	return files
}

func TestTheFilesThatAreCounted(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, name := range []string{
		"a.go", "a_test.go", "web/src/main.ts", "web/src/app/deep/a.ts", "web/src/app/a.spec.ts",
		"web/src/app/a.html", "web/e2e.ts", "site/src/a.ts",
	} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("1\n2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	for _, tt := range []struct {
		k    kind
		want map[string]int
	}{
		{goFiles, map[string]int{"a.go": 2}},
		{webFiles, map[string]int{"web/src/main.ts": 2, "web/src/app/deep/a.ts": 2}},
	} {
		if got := tt.k.count(t, root); !maps.Equal(got, tt.want) {
			t.Errorf("files %s = %v, want %v", tt.k.pattern, got, tt.want)
		}
	}
}

func TestFaults(t *testing.T) {
	t.Parallel()
	for _, of := range []struct {
		name  string
		k     kind
		limit int
		split []string
	}{
		{"Go", goFiles, 800, []string{"move a responsibility to a file of its own"}},
		// What to split first is named first.
		{"web", webFiles, 500, []string{"template and styles of a part into a component of its own, then rules without Angular into a file with a test"}},
	} {
		limit := of.limit
		long, longer, shorter := limit+100, limit+101, limit+50
		tests := []struct {
			name          string
			files, listed map[string]int
			want          []string
		}{
			{"at the limit", map[string]int{"a": limit}, nil, nil},
			{"a new file over the limit", map[string]int{"a": limit + 1}, nil,
				append([]string{fmt.Sprintf("a has %d lines, more than %d: ", limit+1, limit)}, of.split...)},
			{"listed as it is", map[string]int{"a": long}, map[string]int{"a": long}, nil},
			{"a listed file that grew", map[string]int{"a": longer}, map[string]int{"a": long},
				[]string{fmt.Sprintf("a grew from %d to %d lines", long, longer), "the number is not raised"}},
			{"a listed file that shrank", map[string]int{"a": shorter}, map[string]int{"a": long}, []string{"lower its number"}},
			{"a listed file at the limit", map[string]int{"a": limit}, map[string]int{"a": long}, []string{"take it out of the list"}},
			{"a listed file that is gone", nil, map[string]int{"a": long}, []string{"a is gone"}},
		}
		for _, tt := range tests {
			t.Run(of.name+", "+tt.name, func(t *testing.T) {
				t.Parallel()
				k := of.k
				k.longer = tt.listed
				got := k.faults(tt.files)
				if len(got) != min(len(tt.want), 1) {
					t.Fatalf("faults = %q, want %q", got, tt.want)
				}
				for _, want := range tt.want {
					if !strings.Contains(got[0], want) {
						t.Errorf("faults = %q, want %q", got, want)
					}
				}
			})
		}
	}
}
