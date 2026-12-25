package github

// The parts of the text of an issue that a session which delivers code will
// miss, and the one reader of its acceptance criteria. Both are rules of form.

import (
	"regexp"
	"slices"
	"strings"
)

// The sentences of MissingParts.
const (
	MissingCriteria = "No list stands below a heading `Acceptance criteria`."
	MissingTouches  = "No `Touches:` line names a path."
	MissingLevel    = "No line says `Level: low`, `medium` or `high`."
	MissingSize     = "No line says `Size: S`, `M` or `L`."
)

var (
	criteriaHeading = regexp.MustCompile(`(?i)^#{1,6}\s+acceptance criteria\s*:?\s*$`)
	anyHeading      = regexp.MustCompile(`^#{1,6}\s`)
	criterionEntry  = regexp.MustCompile(`^(?:[-*+]|[0-9]+[.)])\s+(?:\[[ xX]\]\s+)?(.*)$`)

	// Level: and Size: are read like Touches:, the value also in backticks. A
	// remark may follow it, another value, as in S/M, may not.
	levelLine = regexp.MustCompile("(?m)^[ \t]*(?:[-*][ \t]+)?Level:[ \t`]*(?:low|medium|high)(?:$|[\\s.,;:(`])")
	sizeLine  = regexp.MustCompile("(?m)^[ \t]*(?:[-*][ \t]+)?Size:[ \t`]*(?:S|M|L)(?:$|[\\s.,;:(`])")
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
	if !levelLine.MatchString(text) {
		missing = append(missing, MissingLevel)
	}
	if !sizeLine.MatchString(text) {
		missing = append(missing, MissingSize)
	}
	return missing
}
