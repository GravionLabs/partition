// Package complexity_test holds what a person or a session has to take in of
// partition, its settings and the words of its prompts, to the numbers of
// numbers.txt and the raises beside it. It asks for a reason, not for a limit:
// a pull request that goes above a number adds a file raises/<issue>.txt with a
// line "<name> +<n> <why>". A file of its own keeps two pull requests apart. A
// number in numbers.txt is lowered in place, without a reason. Lines of code and
// words of the documents are not counted: a sum over the repository turns two
// pull requests red together that have nothing to do with each other.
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

// retired are names that were counted once. A raise for one is ignored, so that
// an open pull request that still brings one does not turn the base red.
var retired = []string{"lines-go", "lines-web", "words-docs"}

// measure adds what one file of the repository counts to the numbers.
func measure(numbers map[string]int, name string, data []byte) {
	dir, ext := path.Dir(name), path.Ext(name)
	switch {
	case (dir == "internal/config" || dir == "internal/worker") && ext == ".go" && !strings.HasSuffix(name, "_test.go"):
		numbers["settings"] += len(yamlKey.FindAll(data, -1))
	case dir == "internal/flow/prompts" && ext == ".md":
		numbers["prompt-words/"+strings.TrimSuffix(path.Base(name), ext)] += len(bytes.Fields(data))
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
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") || slices.Contains(retired, fields[0]) {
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

func TestTheNumbersAreKeptOrSayWhy(t *testing.T) {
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
	key := "A int `yaml:\"a\"`\n"
	for name, content := range map[string]string{
		"internal/config/c.go":      key + "B int `yaml:\"-\"`\nC int `json:\"c\" yaml:\"c,omitempty\"`\n",
		"internal/worker/w.go":      key,
		"internal/config/c_test.go": key, "internal/config/testdata/d.go": key, "internal/a/a.go": key,
		"internal/flow/prompts/review.md": two,
		// Lines of code and words of the documents are not counted.
		"web/src/app/a.ts": two, "docs/a.md": two,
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
	want := map[string]int{"settings": 3, "prompt-words/review": 3}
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
		{"a raise of nothing", map[string]int{}, "", "a +1 why", "a is counted nowhere"},
		{"raises of what is no longer counted", map[string]int{}, "",
			"lines-go +5 why\nlines-web +1 why\nwords-docs +3 why\nlines-go +2", ""},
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
