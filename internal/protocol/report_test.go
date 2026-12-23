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
