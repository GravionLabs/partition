package docs_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	quoted      = regexp.MustCompile("`([^`]+)`")
	placeholder = regexp.MustCompile(`<[a-z]+>`)
)

// TestTheReasonsOfTheGuideAreThoseOfTheCode holds the table of common reasons
// in handover.md to the texts the dispatcher writes.
func TestTheReasonsOfTheGuideAreThoseOfTheCode(t *testing.T) {
	t.Parallel()
	var code strings.Builder
	for _, pattern := range []string{"../internal/flow/*.go", "../internal/github/codehost.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			code.Write(data)
		}
	}
	_, table, found := strings.Cut(read(t, "handover.md"), "| The reason says | What to do |\n| :-- | :-- |\n")
	if !found {
		t.Fatal("handover.md has no table of reasons")
	}
	rows := 0
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 3 {
			break
		}
		rows++
		reasons := quoted.FindAllStringSubmatch(cells[1], -1)
		if len(reasons) == 0 {
			t.Errorf("no reason quoted in %q", line)
		}
		for _, r := range reasons {
			// A placeholder stands for a verb of the format string.
			parts := placeholder.Split(r[1], -1)
			for i := range parts {
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			if !regexp.MustCompile(strings.Join(parts, `%[a-z]`)).MatchString(code.String()) {
				t.Errorf("no code writes the reason %q", r[1])
			}
		}
	}
	if rows < 10 {
		t.Errorf("%d reasons, want the common ones", rows)
	}
}
