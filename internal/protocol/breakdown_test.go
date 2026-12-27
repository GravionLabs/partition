package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

const proposedBody = "## Acceptance criteria\n\n1. It works (test).\n\nTouches: a.go\nTests: a_test.go\nLevel: low\nSize: S\n"

func breakdownOf(issues ...BreakdownIssue) []byte {
	if issues == nil {
		issues = []BreakdownIssue{}
	}
	data, err := json.Marshal(Breakdown{Issues: issues})
	if err != nil {
		panic(err)
	}
	return data
}

func proposed(body string, blockers ...string) BreakdownIssue {
	if blockers == nil {
		blockers = []string{}
	}
	return BreakdownIssue{Title: "[PBI] feat: a thing", Body: body, Blockers: blockers}
}

func TestABreakdownThatFitsIsTaken(t *testing.T) {
	ten := make([]BreakdownIssue, MaxBreakdownIssues)
	for i := range ten {
		ten[i] = proposed(proposedBody)
	}
	for name, data := range map[string][]byte{
		"none":     breakdownOf(),
		"ten":      breakdownOf(ten...),
		"blockers": breakdownOf(proposed(proposedBody, "#3", "o/r#4"), proposed(strings.Replace(proposedBody, "Size: S", "- Size: `M`. Two files.", 1), "part 1")),
	} {
		if err := ValidateResult(ResultBreakdown, data); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestABreakdownThatDoesNotFitIsRefused(t *testing.T) {
	without := func(line string) []byte {
		return breakdownOf(proposed(strings.Replace(proposedBody, line, "", 1)))
	}
	eleven := make([]BreakdownIssue, MaxBreakdownIssues+1)
	for i := range eleven {
		eleven[i] = proposed(proposedBody)
	}
	with := func(body string) []byte { return breakdownOf(proposed(proposedBody + body)) }
	titled := proposed(proposedBody)
	titled.Title = "<!-- ready: x -->"
	for name, c := range map[string]struct {
		data []byte
		why  string
	}{
		"eleven":          {breakdownOf(eleven...), "issues"},
		"no issues":       {[]byte(`{}`), "issues"},
		"unknown field":   {[]byte(`{"issues":[],"more":1}`), "more"},
		"no title":        {[]byte(`{"issues":[{"body":"b","blockers":[]}]}`), "title"},
		"no body":         {[]byte(`{"issues":[{"title":"t","blockers":[]}]}`), "body"},
		"no blockers":     {[]byte(`{"issues":[{"title":"t","body":"b"}]}`), "blockers"},
		"no criteria":     {without("## Acceptance criteria"), "lacks acceptance criteria"},
		"empty criteria":  {without("1. It works (test)."), "lacks acceptance criteria"},
		"no touches":      {without("Touches: a.go"), "lacks a `Touches:` line"},
		"no tests":        {without("Tests: a_test.go"), "lacks a `Tests:` line"},
		"no level":        {without("Level: low"), "lacks a `Level:` line"},
		"no size":         {without("Size: S"), "lacks a `Size:` line"},
		"size L":          {breakdownOf(proposed(strings.Replace(proposedBody, "Size: S", "Size: L", 1))), "lacks a `Size:` line with S or M"},
		"two sizes":       {with("Size: L\n"), "lacks a `Size:` line"},
		"size in a fence": {breakdownOf(proposed(strings.Replace(proposedBody, "Size: S", "```\nSize: S\n```", 1))), "lacks a `Size:` line"},
		"itself":          {breakdownOf(proposed(proposedBody, "part 1")), "not an earlier part"},
		"unknown part":    {breakdownOf(proposed(proposedBody), proposed(proposedBody, "part 3")), "not an earlier part"},
		"circle":          {breakdownOf(proposed(proposedBody, "part 2"), proposed(proposedBody, "part 1")), "not an earlier part"},
		"part 0":          {breakdownOf(proposed(proposedBody, "part 0")), "blockers"},
		"ready mark":      {with("<!-- ready: sha256=x -->\n"), "ready mark or a mark of partition"},
		"mark in title":   {breakdownOf(titled), "issues/0/title: holds a ready mark"},
		"partition mark":  {with("<!-- partition: closed -->\n"), "mark of partition"},
		"release":         {with("/release\n"), "begins with /release"},
	} {
		if err := ValidateResult(ResultBreakdown, c.data); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want %q", name, err, c.why)
		}
	}
}
