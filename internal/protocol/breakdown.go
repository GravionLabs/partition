package protocol

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// MaxBreakdownIssues is the most issues a breakdown proposes, the limit of
// open proposals, as result-breakdown.schema.json says.
const MaxBreakdownIssues = 10

// Breakdown is the result shape breakdown: the issues a session proposes for a
// Feature. Its schema refuses unknown fields; checkBreakdown holds the rules a
// JSON Schema cannot express.
type Breakdown struct {
	Issues []BreakdownIssue `json:"issues"`
}

// BreakdownIssue is one proposed issue.
type BreakdownIssue struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Blockers are issues, or earlier issues of the result as "part <n>",
	// counted from 1.
	Blockers []string `json:"blockers"`
}

var (
	levelLine = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Level:[ \t]*\S`)
	sizeLine  = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Size:(.*)$`)
	smallSize = regexp.MustCompile(`^[ \t]*[SM][ \t]*(?:$|[.,;(])`)
)

// missingFromIssue names what the body of a proposed issue lacks.
func missingFromIssue(body string) string {
	text := visibleText(body)
	sizes := sizeLine.FindAllStringSubmatch(text, -1)
	// The line is voluntary; one that is there says that the issue is small.
	small := true
	for _, s := range sizes {
		small = small && smallSize.MatchString(strings.ReplaceAll(s[1], "`", ""))
	}
	switch {
	case !hasCriteria(strings.Split(text, "\n")):
		return "acceptance criteria, a heading with a list"
	case !touchesPath.MatchString(text):
		return "a `Touches:` line"
	case !testsLine.MatchString(text):
		return "a `Tests:` line"
	case !levelLine.MatchString(text):
		return "a `Level:` line"
	case !small:
		return "a size that fits: its `Size:` line says other than S or M"
	}
	return ""
}

// checkBreakdown holds the rules of a breakdown that its schema cannot
// express. Every error names the field.
func checkBreakdown(data []byte) error {
	var r Breakdown
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	for i, issue := range r.Issues {
		at := "issues/" + strconv.Itoa(i) + "/"
		if err := checkPartBlockers(at, i, issue.Blockers); err != nil {
			return err
		}
		for _, t := range [][2]string{{"title", issue.Title}, {"body", issue.Body}} {
			if err := checkText(at+t[0], t[1]); err != nil {
				return err
			}
		}
		if missing := missingFromIssue(issue.Body); missing != "" {
			return fmt.Errorf("%sbody: lacks %s", at, missing)
		}
	}
	return nil
}

// BreakdownFault says why a result is no breakdown, empty when it is one. It
// says the same for the same result, as a flow needs it: the errors of a
// schema come in any order, so only that the shape does not fit is said.
func BreakdownFault(result []byte) string {
	if _, err := check("result-"+ResultBreakdown+".schema.json", result); err != nil {
		return "it does not fit result-" + ResultBreakdown + ".schema.json"
	}
	if err := checkBreakdown(result); err != nil {
		return err.Error()
	}
	return ""
}
