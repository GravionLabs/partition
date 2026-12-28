// Package complexity_test holds the size of partition to the numbers of
// numbers.txt and the raises beside it. It asks for a reason, not for a limit:
// a pull request that goes above a number adds a file raises/<issue>.txt with a
// line "<name> +<n> <why>". A file of its own keeps two pull requests apart. A
// number in numbers.txt is lowered in place, without a reason.
package complexity_test

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const root = "../.."

// yamlKey is the tag of a field that is a key of a configuration file.
var yamlKey = regexp.MustCompile("`[^`\n]*yaml:\"[^-\"][^`\n]*`")

// measure adds what one file of the repository counts to the numbers.
func measure(numbers map[string]int, name string, data []byte) {
	lines := bytes.Count(data, []byte("\n"))
	words := len(bytes.Fields(data))
	dir, ext := path.Dir(name), path.Ext(name)
	switch {
	case ext == ".go" && !strings.HasSuffix(name, "_test.go") && !strings.Contains(name, "testdata/"):
		numbers["lines-go"] += lines
		if dir == "internal/config" || dir == "internal/worker" {
			numbers["settings"] += len(yamlKey.FindAll(data, -1))
		}
	case strings.HasPrefix(name, "web/src/") && slices.Contains([]string{".ts", ".html", ".css", ".scss"}, ext) &&
		!strings.HasSuffix(name, ".spec.ts") && !strings.HasPrefix(name, "web/src/testing/"):
		numbers["lines-web"] += lines
	// The research log grows with each finding and says nothing of the size.
	case strings.HasPrefix(name, "docs/") && ext == ".md" && !strings.HasPrefix(name, "docs/research-log/"):
		numbers["words-docs"] += words
	case dir == "internal/flow/prompts" && ext == ".md":
		numbers["prompt-words/"+strings.TrimSuffix(path.Base(name), ext)] += words
	}
}

// count returns the numbers of the repository at root.
func count(t *testing.T, root string) map[string]int {
	t.Helper()
	// Also a new file that is not added yet, but none git ignores.
	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = root
	names, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	numbers := map[string]int{}
	for name := range strings.SplitSeq(strings.TrimRight(string(names), "\x00"), "\x00") {
		data, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue // deleted, not committed yet
		}
		if err != nil {
			t.Fatal(err)
		}
		measure(numbers, name, data)
	}
	return numbers
}

// parseNumbers reads the lines "<name> <number>" of numbers.txt.
func parseNumbers(text string) (map[string]int, error) {
	out := map[string]int{}
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) != 2 {
			return nil, fmt.Errorf("%q is not \"<name> <number>\"", strings.TrimSpace(line))
		}
		n, err := strconv.Atoi(fields[1])
		if _, twice := out[fields[0]]; err != nil || twice {
			return nil, fmt.Errorf("%q has no number or is there twice", strings.TrimSpace(line))
		}
		out[fields[0]] = n
	}
	return out, nil
}

// addRaises adds the lines "<name> +<n> <why>" of a file of raises to limits.
func addRaises(limits map[string]int, text string) error {
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) < 3 || !strings.HasPrefix(fields[1], "+") {
			return fmt.Errorf("%q is not \"<name> +<n> <why>\": a raise says why", strings.TrimSpace(line))
		}
		n, err := strconv.Atoi(fields[1])
		if err != nil || n <= 0 {
			return fmt.Errorf("%q raises by no number", strings.TrimSpace(line))
		}
		limits[fields[0]] += n
	}
	return nil
}

// faults names the numbers of the repository that are above their limit, and
// the limits of nothing.
func faults(numbers, limits map[string]int) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(numbers)) {
		if n, limit := numbers[name], limits[name]; n > limit {
			out = append(out, fmt.Sprintf("%s is %d, %d above %d: take it back, or add to a file raises/<issue>.txt "+
				"the line \"%s +%d <why>\"", name, n, n-limit, limit, name, n-limit))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(limits)) {
		if _, ok := numbers[name]; !ok {
			out = append(out, fmt.Sprintf("%s is counted nowhere: take its lines out", name))
		}
	}
	return out
}

func TestTheSizeIsThatOfTheNumbersOrSaysWhy(t *testing.T) {
	t.Parallel()
	read := func(name string) string {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	limits, err := parseNumbers(read("numbers.txt"))
	if err != nil {
		t.Fatalf("numbers.txt: %v", err)
	}
	raises, err := filepath.Glob("raises/*.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range raises {
		if err := addRaises(limits, read(name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, fault := range faults(count(t, root), limits) {
		t.Errorf("%s (scripts/complexity)", fault)
	}
}

func TestWhatIsCounted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	two := "one two\nthree\n"
	for name, content := range map[string]string{
		"cmd/a.go": two, "cmd/a_test.go": two, "internal/a/testdata/b.go": two,
		"internal/config/c.go": "A int `yaml:\"a\"`\nB int `yaml:\"-\"`\nC int `json:\"c\" yaml:\"c,omitempty\"`\n",
		"web/src/app/a.ts":     two, "web/src/app/a.html": two, "web/src/app/a.spec.ts": two, "web/src/testing/b.ts": two,
		"docs/a.md": two, "docs/adr/1.md": two, "docs/research-log/x.md": two, "docs/a.svg": two, "README.md": two,
		"internal/flow/prompts/review.md": two,
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	want := map[string]int{"lines-go": 5, "settings": 2, "lines-web": 4, "words-docs": 6, "prompt-words/review": 3}
	if got := count(t, dir); !maps.Equal(got, want) {
		t.Errorf("numbers %v, want %v", got, want)
	}
}

func TestFaults(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		numbers       map[string]int
		limit, raises string
		want          string
	}{
		{"at the number", map[string]int{"a": 10}, "a 10", "", ""},
		{"lowered without a reason", map[string]int{"a": 5}, "a 10", "", ""},
		{"above", map[string]int{"a": 12}, "a 10", "", `a is 12, 2 above 10`},
		{"raised with a reason", map[string]int{"a": 12}, "a 10", "a +2 the new figure", ""},
		{"two raises add up", map[string]int{"a": 15}, "a 10", "a +2 one\na +3 two\n", ""},
		{"a new number", map[string]int{"a": 1}, "", "", "a is 1, 1 above 0"},
		{"a number of nothing", map[string]int{}, "a 1", "", "a is counted nowhere"},
	} {
		limits, err := parseNumbers(tt.limit)
		if err == nil {
			err = addRaises(limits, tt.raises)
		}
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		got := strings.Join(faults(tt.numbers, limits), "\n")
		if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: faults %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestARaiseSaysWhyAndByHowMuch(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"a +2", "a 2 why", "a +0 why", "a +x why"} {
		if err := addRaises(map[string]int{}, line); err == nil {
			t.Errorf("the raise %q was taken", line)
		}
	}
	for _, text := range []string{"a", "a x", "a 1\na 2"} {
		if _, err := parseNumbers(text); err == nil {
			t.Errorf("the numbers %q were taken", text)
		}
	}
}
