package github

// The parts of the text of an issue that a session which delivers code will
// miss, the paths of its tests that Touches: leaves out, and the one reader of
// its acceptance criteria. All are rules of form.

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// The sentences of MissingParts.
const (
	MissingCriteria = "No list stands below a heading `Acceptance criteria`."
	MissingTouches  = "No `Touches:` line names a path."
	MissingTests    = "No `Tests:` line says what tests the change."
	MissingLevel    = "No line says `Level: low`, `medium` or `high`."
)

var (
	criteriaHeading = regexp.MustCompile(`(?i)^#{1,6}\s+acceptance criteria\s*:?\s*$`)
	anyHeading      = regexp.MustCompile(`^#{1,6}\s`)
	criterionEntry  = regexp.MustCompile(`^(?:[-*+]|[0-9]+[.)])\s+(?:\[[ xX]\]\s+)?(.*)$`)

	// Level: is read like Touches:, the value also in backticks. A remark may
	// follow it, another value, as in low/medium, may not.
	levelLine = regexp.MustCompile("(?m)^[ \t]*(?:[-*][ \t]+)?Level:[ \t`]*(?:low|medium|high)(?:$|[\\s.,;:(`])")
)

// AcceptanceCriteria returns the entries of the list below the heading
// "Acceptance criteria" of a text, each with its indented lines, as they are
// written. It reads the whole text, code fences and HTML comments included.
func AcceptanceCriteria(body string) []string {
	var out []string
	inside, open := false, false
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		switch {
		case criteriaHeading.MatchString(line):
			inside, open = true, false
		case !inside:
		case anyHeading.MatchString(line):
			inside = false
		case criterionEntry.MatchString(line):
			out = append(out, criterionEntry.FindStringSubmatch(line)[1])
			open = true
		case open && strings.TrimSpace(line) != "" && (line[0] == ' ' || line[0] == '\t'):
			out[len(out)-1] += " " + line
		case strings.TrimSpace(line) != "":
			open = false
		}
	}
	return out
}

// MissingParts returns a sentence for each part the text of an issue lacks,
// none when it has all. A part that stands only in a code fence or an HTML
// comment is missing. It changes nothing about what is accepted.
func MissingParts(body string) []string {
	text := examples.ReplaceAllString(strings.ReplaceAll(body, "\r\n", "\n"), "")
	listed := func(body string) bool {
		return slices.ContainsFunc(AcceptanceCriteria(body), func(c string) bool { return strings.TrimSpace(c) != "" })
	}
	var missing []string
	// The list must be one that the test of a candidate, which reads the whole
	// text, finds too.
	if !listed(text) || !listed(body) {
		missing = append(missing, MissingCriteria)
	}
	if len(parseTouches(body)) == 0 {
		missing = append(missing, MissingTouches)
	}
	if !slices.ContainsFunc(testsLine.FindAllStringSubmatch(text, -1), func(m []string) bool { return strings.TrimSpace(m[1]) != "" }) {
		missing = append(missing, MissingTests)
	}
	if !levelLine.MatchString(text) {
		missing = append(missing, MissingLevel)
	}
	return missing
}

// The Tests: line is read like Touches:. Of its paths only the spans in
// backticks count.
var (
	testsLine = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Tests:(.*)$`)
	codeSpan  = regexp.MustCompile("`([^`]+)`")
	// testName is the name of a Go test with its subtest, such as TestX/empty.
	testName = regexp.MustCompile(`^(?:Test|Fuzz|Benchmark)[A-Z_]`)
)

// topFolders are names that a span of a Tests: line without a slash is read as
// a folder of, also when no path of Touches: starts with it.
var topFolders = []string{"cmd", "deploy", "docs", "internal", "schema", "scripts", "site", "test", "testdata", "tests", "web"}

// UncoveredTests returns the paths in backticks of the Tests: lines that no
// path of the Touches: lines names or holds, each once. A path is a span that is
// relative and has no space, with a slash, or without one the name of a folder:
// one of topFolders or the first folder of a path of Touches:. What else stands
// there, such as a command or the name of a test, is none. It changes nothing
// about what is accepted.
func UncoveredTests(body string) []string {
	text := examples.ReplaceAllString(strings.ReplaceAll(body, "\r\n", "\n"), "")
	touches := parseTouches(body)
	folders := slices.Clone(topFolders)
	for _, t := range touches {
		if first, _, ok := strings.Cut(path.Clean(t), "/"); ok {
			folders = append(folders, first)
		}
	}
	var out []string
	for _, line := range testsLine.FindAllStringSubmatch(text, -1) {
		for _, span := range codeSpan.FindAllStringSubmatch(line[1], -1) {
			name := span[1]
			if !strings.Contains(name, "/") && !slices.Contains(folders, name) || strings.ContainsAny(name, " \t<>") || strings.Contains(name, "://") ||
				strings.HasPrefix(name, "/") || testName.MatchString(name) {
				continue
			}
			// internal/x/... is the package pattern of Go for a folder.
			clean := path.Clean(strings.TrimSuffix(name, "/..."))
			if clean == "." || slices.Contains(out, clean) || slices.ContainsFunc(touches, func(t string) bool { return holds(t, clean) }) {
				continue
			}
			out = append(out, clean)
		}
	}
	return out
}

// holds reports whether a path of a Touches: line is the clean path or a folder
// above it, as the dispatcher reads it for protected paths: a name of the whole
// repository, such as ".", holds nothing.
func holds(touched, clean string) bool {
	t := path.Clean(touched)
	return t != "." && t != "/" && (clean == t || strings.HasPrefix(clean, t+"/"))
}
