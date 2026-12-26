// What the body of the pull request of an onboard task says of its gate: the
// session runs it and reports under a heading of its own
// (internal/flow/prompts/onboard.md, docs/flow.md).

package dispatcher

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// What the body says of the run of the gate.
const (
	gatePassed = "passed"
	gateFailed = "failed"
)

// The bounds of the output of a failed gate in the body, which the prompt
// names too.
const (
	maxGateOutputLines = 50
	maxGateOutputChars = 4000
)

var (
	heading     = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*?)[ \t#]*$`)
	fenceLine   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
	gateVerdict = regexp.MustCompile(`(?i):[ \t*_]*\b(passed|failed)\b`)
)

// withoutCode removes the code spans of a line, so that no verdict is read
// inside a command. A span that holds only the verdict keeps its word.
func withoutCode(line string) string {
	return codeSpan.ReplaceAllStringFunc(line, func(span string) string {
		word := strings.TrimSpace(strings.Trim(span, "`"))
		if strings.EqualFold(word, gatePassed) || strings.EqualFold(word, gateFailed) {
			return word
		}
		return ""
	})
}

// gateReport reads the section "Result of the gate" of a body: gatePassed or
// gateFailed, or "" when it does not say which, and what is wrong with the
// section. The first line of text in it gives the result; of a gate that
// failed, the code blocks in it hold the end of its output.
func gateReport(body string) (result string, problems []string) {
	var (
		section, first bool
		found          bool
		open           string // the fence of the code block the line is in
		output         []string
	)
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, "\r")
		marker := fenceLine.FindStringSubmatch(line)
		switch {
		case open != "":
			if marker != nil && strings.HasPrefix(marker[1], open) && strings.TrimSpace(marker[2]) == "" {
				open = ""
			} else if section {
				output = append(output, line)
			}
			continue
		case marker != nil:
			open = marker[1]
			continue
		}
		if m := heading.FindStringSubmatch(line); m != nil {
			section = !found && strings.EqualFold(m[1], "Result of the gate")
			found = found || section
			continue
		}
		if section && !first && strings.TrimSpace(line) != "" {
			first = true
			if m := gateVerdict.FindStringSubmatch(withoutCode(line)); m != nil {
				result = strings.ToLower(m[1])
			}
		}
	}
	switch {
	case !found:
		return "", []string{`its body has no heading "Result of the gate"`}
	case result == "":
		return "", []string{"its body does not say whether the gate passed or failed"}
	case result != gateFailed:
		return result, nil
	}
	text := strings.Join(output, "\n")
	if strings.TrimSpace(text) == "" {
		problems = append(problems, "its body shows no output of the gate that failed")
	}
	if len(output) > maxGateOutputLines || utf8.RuneCountInString(text) > maxGateOutputChars {
		problems = append(problems, fmt.Sprintf("the output of the gate in its body is not shortened to %d lines and %d characters",
			maxGateOutputLines, maxGateOutputChars))
	}
	return result, problems
}
