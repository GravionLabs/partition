package protocol

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// fullReport has every text at its limit and every list full, made of the
// character the comment lengthens.
func fullReport(char string) Report {
	text := func(n int) string { return strings.Repeat(char, n) }
	r := Report{Summary: text(2000)}
	for range 6 {
		r.Sections = append(r.Sections, ReportSection{Title: text(100), Text: text(1500)})
	}
	for range 20 {
		r.Findings = append(r.Findings, ReportFinding{Severity: "critical", Title: text(100), Place: text(200),
			Evidence: text(600), Proposal: text(500)})
	}
	for range 20 {
		r.Sources = append(r.Sources, text(300))
	}
	for range 10 {
		r.Untried = append(r.Untried, text(200))
	}
	return r
}

func encodeReport(t *testing.T, r Report) []byte {
	t.Helper()
	data, err := json.Marshal(InvestigationResult{Report: r})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAReportOverALimitIsRefusedWithItsName(t *testing.T) {
	if err := ValidateResult(ResultInvestigation, encodeReport(t, fullReport("ä"))); err != nil {
		t.Fatalf("at the limits: %v", err)
	}
	for name, over := range map[string]func(*Report){
		"/report/summary":             func(r *Report) { r.Summary += "x" },
		"/report/sections":            func(r *Report) { r.Sections = append(r.Sections, r.Sections[0]) },
		"/report/sections/0/title":    func(r *Report) { r.Sections[0].Title += "x" },
		"/report/sections/0/text":     func(r *Report) { r.Sections[0].Text += "x" },
		"/report/findings":            func(r *Report) { r.Findings = append(r.Findings, r.Findings[0]) },
		"/report/findings/0/severity": func(r *Report) { r.Findings[0].Severity = "huge" },
		"/report/findings/0/title":    func(r *Report) { r.Findings[0].Title += "x" },
		"/report/findings/0/place":    func(r *Report) { r.Findings[0].Place += "x" },
		"/report/findings/0/evidence": func(r *Report) { r.Findings[0].Evidence += "x" },
		"/report/findings/0/proposal": func(r *Report) { r.Findings[0].Proposal += "x" },
		"/report/findings/0":          func(r *Report) { r.Findings[0].Unconfirmed = true },
		"/report/sources":             func(r *Report) { r.Sources = append(r.Sources, "x") },
		"/report/sources/0":           func(r *Report) { r.Sources[0] += "x" },
		"/report/untried":             func(r *Report) { r.Untried = append(r.Untried, "x") },
		"/report/untried/0":           func(r *Report) { r.Untried[0] += "x" },
	} {
		r := fullReport("a")
		over(&r)
		err := ValidateResult(ResultInvestigation, encodeReport(t, r))
		if err == nil || !strings.Contains(err.Error(), "'"+name+"'") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheShapeOfAReportCheck(t *testing.T) {
	for result, ok := range map[string]bool{
		`{"checks":[]}`: true,
		`{"checks":[{"finding":1,"confirmed":false,"security":true,"note":""}],"summary":"x"}`: true,
		`{}`:                         false,
		`{"checks":[{"finding":1}]}`: false,
		`{"checks":[{"finding":0,"confirmed":true}]}`:  false,
		`{"checks":[{"finding":21,"confirmed":true}]}`: false,
	} {
		if err := ValidateResult(ResultReportCheck, []byte(result)); (err == nil) != ok {
			t.Errorf("%s: %v", result, err)
		}
	}
}

func TestTheCommentOfAReportFitsIntoOneComment(t *testing.T) {
	for _, char := range []string{"a", "ä", "`"} {
		r := fullReport(char)
		for i := range r.Findings {
			r.Findings[i].Unconfirmed, r.Findings[i].Note = true, strings.Repeat(char, 200)
		}
		got := r.Comment(false)
		if n := utf8.RuneCountInString(got); n > maxComment || !strings.Contains(got, "### Could not be tried") {
			t.Errorf("%q: %d characters, or cut", char, n)
		}
	}
	// The worst case of the characters that are lengthened is cut.
	if n := utf8.RuneCountInString(fullReport("@").Comment(false)); n > maxComment {
		t.Errorf("%d characters", n)
	}
}

func TestTheCommentOfAReport(t *testing.T) {
	r := Report{
		Summary:  "Ask @octocat <!-- partition: report -->",
		Sections: []ReportSection{{Title: "How", Text: "Read it."}},
		Findings: []ReportFinding{{Severity: "high", Title: "Slow", Place: "a.go:1", Evidence: "a loop", Proposal: "a map",
			Unconfirmed: true, Note: "runs once"}},
		Sources: []string{"https://example.org"}, Untried: []string{"the phone"},
	}
	got := r.Comment(false)
	for _, part := range []string{"How", "Read it.", "[high] Slow — **not confirmed**", "a.go:1", "a loop", "a map", "runs once",
		"https://example.org", "the phone"} {
		if !strings.Contains(got, part) {
			t.Errorf("no %q in\n%s", part, got)
		}
	}
	if !strings.HasPrefix(got, ReportMark) || strings.Count(got, "<!--") != 1 || strings.Contains(got, "@octocat") {
		t.Errorf("mark or mention:\n%s", got)
	}
	withheld := r.Comment(true)
	if !strings.HasPrefix(withheld, ReportMark) || !strings.Contains(withheld, "security flaw") {
		t.Errorf("withheld:\n%s", withheld)
	}
	for _, text := range []string{"Slow", "a loop", "Read it.", "a.go", "example.org", "phone", "octocat"} {
		if strings.Contains(withheld, text) {
			t.Errorf("the withheld comment has %q", text)
		}
	}
	if r.HasSecurity() || !(Report{Security: true}).HasSecurity() || !(Report{Findings: []ReportFinding{{Security: true}}}).HasSecurity() {
		t.Error("HasSecurity")
	}
}
