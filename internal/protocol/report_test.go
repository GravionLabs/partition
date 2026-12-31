package protocol

import (
	"strings"
	"testing"
)

func TestTheShapeOfAReport(t *testing.T) {
	entry := `{"kind":"fault","subject":"verify","events":[3,4],"figure":"handovers","direction":"down","size":"2 fewer","text":"It failed."}`
	with := func(old, new string) string { return strings.Replace(entry, old, new, 1) }
	report := func(entries ...string) string { return `{"entries":[` + strings.Join(entries, ",") + `]}` }
	for name, c := range map[string]struct {
		result string
		ok     bool
	}{
		"empty":                {report(), true},
		"three entries":        {report(entry, entry, entry), true},
		"with the summary":     {`{"entries":[],"summary":"Nothing."}`, true},
		"text at its limit":    {report(with("It failed.", strings.Repeat("ä", 1000))), true},
		"fourth entry":         {report(entry, entry, entry, entry), false},
		"no entries":           {`{}`, false},
		"unknown field":        {`{"entries":[],"labels":["ready"]}`, false},
		"unknown entry field":  {report(with(`"kind"`, `"label":"ready","kind"`)), false},
		"other kind":           {report(with("fault", "release")), false},
		"other direction":      {report(with(`"down"`, `"sideways"`)), false},
		"no events":            {report(with("[3,4]", "[]")), false},
		"the same event twice": {report(with("[3,4]", "[3,3]")), false},
		"event zero":           {report(with("[3,4]", "[0]")), false},
		"text over its limit":  {report(with("It failed.", strings.Repeat("a", 1001))), false},
		"subject over":         {report(with("verify", strings.Repeat("a", 201))), false},
		"figure over":          {report(with("handovers", strings.Repeat("a", 101))), false},
		"size over":            {report(with("2 fewer", strings.Repeat("a", 101))), false},
		"missing figure":       {report(with(`"figure":"handovers",`, ``)), false},
	} {
		if err := ValidateResult(ResultReport, []byte(c.result)); (err == nil) != c.ok {
			t.Errorf("%s: %v, want valid %v", name, err, c.ok)
		}
	}
}

func TestTheShapeOfACandidateReport(t *testing.T) {
	commit := strings.Repeat("a", 40)
	whole := `{"commit":"` + commit + `","items":[{"item":7,"criteria":[{"criterion":1,"result":"works","done":"used it"}]}],` +
		`"faults":[{"title":"t","steps":"s","expected":"e","observed":"o","item":7,"criterion":1,"issue":9}],"summary":"s"}`
	for name, c := range map[string]struct {
		result string
		ok     bool
	}{
		"whole":                  {whole, true},
		"nothing tried":          {`{"commit":"` + commit + `","items":[],"faults":[]}`, true},
		"no faults list":         {`{"commit":"` + commit + `","items":[]}`, false},
		"no commit":              {`{"items":[],"faults":[]}`, false},
		"unknown field":          {strings.Replace(whole, `"summary"`, `"verdict"`, 1), false},
		"unknown field of fault": {strings.Replace(whole, `"issue":9`, `"severity":9`, 1), false},
		"unknown result":         {strings.Replace(whole, `"works"`, `"passed"`, 1), false},
		"nothing done":           {strings.Replace(whole, `"used it"`, `""`, 1), false},
		"criterion zero":         {strings.Replace(whole, `"criterion":1,"result"`, `"criterion":0,"result"`, 1), false},
	} {
		if err := ValidateResult(ResultCandidateReport, []byte(c.result)); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A line for AGENTS.md is no measure of a new result: it is refused as any
// measure the shape does not name.
func TestTheMeasuresOfAProposal(t *testing.T) {
	for measure, ok := range map[string]bool{
		MeasureGate: true, MeasureLesson: true, MeasureIssueText: true, MeasureAgents: false, "label": false,
	} {
		result := `{"proposals":[{"cause":"no test","findings":["3.1"],"measure":"` + measure + `","wording":"A test.","helped":"Fewer."}]}`
		if err := ValidateResult(ResultProposals, []byte(result)); (err == nil) != ok {
			t.Errorf("%s: %v, want valid %v", measure, err, ok)
		}
	}
}
