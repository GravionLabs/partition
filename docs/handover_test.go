package docs_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

var (
	quoted      = regexp.MustCompile("`([^`]+)`")
	placeholder = regexp.MustCompile(`<[a-z]+>`)
)

// guideSections returns the sections of the reasons in handover.md by their
// code. A code with two sections is an error.
func guideSections(t *testing.T) map[string]string {
	t.Helper()
	_, list, found := strings.Cut(read(t, "handover.md"), "\n## Reasons by code\n")
	if !found {
		t.Fatal("handover.md has no section of reasons by code")
	}
	list, _, _ = strings.Cut(list, "\n## ")
	sections := map[string]string{}
	for _, part := range strings.Split(list, "\n### ")[1:] {
		name, body, _ := strings.Cut(part, "\n")
		code := strings.Trim(name, "`")
		if _, twice := sections[code]; twice {
			t.Errorf("two sections for the code %q", code)
		}
		sections[code] = body
	}
	return sections
}

// TestTheGuideHasASectionPerCode holds the sections of handover.md and the
// codes of the flows to each other.
func TestTheGuideHasASectionPerCode(t *testing.T) {
	t.Parallel()
	sections := guideSections(t)
	for _, code := range flow.HandoverCodes {
		if _, ok := sections[code]; !ok {
			t.Errorf("handover.md has no section for the code %q", code)
		}
	}
	for code := range sections {
		if !slices.Contains(flow.HandoverCodes, code) {
			t.Errorf("handover.md has a section for %q, which is no code", code)
		}
	}
}

// TestTheReasonsOfTheGuideAreThoseOfTheCode holds what each section of
// handover.md says the reason says to the texts the dispatcher writes, and asks
// each for what to do.
func TestTheReasonsOfTheGuideAreThoseOfTheCode(t *testing.T) {
	t.Parallel()
	var code strings.Builder
	for _, pattern := range []string{"../internal/flow/*.go", "../internal/github/codehost.go", "../internal/dispatcher/protected.go"} {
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
	for name, body := range guideSections(t) {
		if !strings.Contains(body, "\n- What to do: ") {
			t.Errorf("%s: it does not say what to do", name)
		}
		_, says, found := strings.Cut(body, "- The reason says: ")
		says, _, _ = strings.Cut(says, "\n")
		reasons := quoted.FindAllStringSubmatch(says, -1)
		if !found || len(reasons) == 0 {
			t.Errorf("%s: no reason quoted", name)
		}
		for _, r := range reasons {
			// A placeholder stands for a verb of the format string.
			parts := placeholder.Split(r[1], -1)
			for i := range parts {
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			if !regexp.MustCompile(strings.Join(parts, `%[a-z]`)).MatchString(code.String()) {
				t.Errorf("%s: no code writes the reason %q", name, r[1])
			}
		}
	}
}
