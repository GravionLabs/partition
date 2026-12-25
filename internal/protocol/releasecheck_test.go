package protocol

import (
	"strings"
	"testing"
)

func TestTheResultOfAReleaseCheckIsHeldToItsSchema(t *testing.T) {
	t.Parallel()
	point := `{"point":"The page names the version","holds":true,"saw":"v1.4.0"}`
	for name, c := range map[string]struct {
		result string
		ok     bool
	}{
		"a point that holds and one that does not": {`{"points":[` + point + `,{"point":"p","holds":false,"saw":"HTTP 404"}]}`, true},
		"no point":              {`{"points":[]}`, false},
		"no points":             {`{}`, false},
		"neither yes nor no":    {`{"points":[{"point":"p","holds":"maybe","saw":"s"}]}`, false},
		"without yes or no":     {`{"points":[{"point":"p","saw":"s"}]}`, false},
		"without what was seen": {`{"points":[{"point":"p","holds":true}]}`, false},
		"nothing seen":          {`{"points":[{"point":"p","holds":true,"saw":""}]}`, false},
		"without the point":     {`{"points":[{"holds":true,"saw":"s"}]}`, false},
		"a field it lacks":      {`{"points":[` + point + `],"fault":"x"}`, false},
		"a point too long":      {`{"points":[{"point":"` + strings.Repeat("a", 501) + `","holds":true,"saw":"s"}]}`, false},
	} {
		if err := ValidateResult(ResultReleasePoints, []byte(c.result)); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
