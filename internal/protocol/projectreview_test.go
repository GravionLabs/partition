package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func projectFinding(changes map[string]any) map[string]any {
	f := map[string]any{"part": "gap", "severity": "high", "security": false, "title": "t", "evidence": "e",
		"proposal": "p", "size": "M", "path": "a.go:1", "commit": strings.Repeat("a", 40)}
	for k, v := range changes {
		if v == nil {
			delete(f, k)
		} else {
			f[k] = v
		}
	}
	return f
}

func projectResult(t *testing.T, changes map[string]any) []byte {
	t.Helper()
	report := map[string]any{"summary": "s", "findings": []any{projectFinding(nil)},
		"projects": []any{map[string]any{"name": "n", "url": "https://example.org"}}, "sources": []any{}, "untried": []any{}}
	for k, v := range changes {
		report[k] = v
	}
	data, err := json.Marshal(map[string]any{"report": report})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAProjectReviewResult(t *testing.T) {
	comparison := projectFinding(map[string]any{"part": "comparison", "path": nil, "commit": nil, "url": "https://example.org/a"})
	full := projectResult(t, map[string]any{"findings": []any{projectFinding(nil), comparison}})
	if err := ValidateResult(ResultProjectReview, full); err != nil {
		t.Fatal(err)
	}
	var got ProjectReviewResult
	if err := json.Unmarshal(full, &got); err != nil || got.Report.Findings[1].URL != "https://example.org/a" ||
		got.Report.Findings[0].Commit == "" || got.Report.Projects[0].URL == "" || got.Report.HasSecurity() {
		t.Errorf("%+v, %v", got, err)
	}
	for _, part := range []string{PartState, PartGap, PartImprovement, PartStructure} {
		if err := ValidateResult(ResultProjectReview, projectResult(t, map[string]any{"findings": []any{
			projectFinding(map[string]any{"part": part})}})); err != nil {
			t.Errorf("%s: %v", part, err)
		}
	}
}

func TestAProjectReviewResultIsRefused(t *testing.T) {
	long := func(n int) string { return strings.Repeat("x", n+1) }
	many := func(n int, v any) []any {
		out := make([]any, n+1)
		for i := range out {
			out[i] = v
		}
		return out
	}
	one := func(changes map[string]any) map[string]any {
		return map[string]any{"findings": []any{projectFinding(changes)}}
	}
	comparison := map[string]any{"part": "comparison", "path": nil, "commit": nil}
	for name, c := range map[string]struct {
		changes map[string]any
		field   string
	}{
		"summary":                   {map[string]any{"summary": long(2000)}, "/report/summary"},
		"findings":                  {map[string]any{"findings": many(20, projectFinding(nil))}, "/report/findings"},
		"title":                     {one(map[string]any{"title": long(100)}), "/report/findings/0/title"},
		"evidence":                  {one(map[string]any{"evidence": long(600)}), "/report/findings/0/evidence"},
		"proposal":                  {one(map[string]any{"proposal": long(500)}), "/report/findings/0/proposal"},
		"path":                      {one(map[string]any{"path": long(200)}), "/report/findings/0/path"},
		"size":                      {one(map[string]any{"size": "XL"}), "/report/findings/0/size"},
		"projects":                  {map[string]any{"projects": many(10, map[string]any{"name": "n", "url": "https://a.b"})}, "/report/projects"},
		"project without URL":       {map[string]any{"projects": []any{map[string]any{"name": "n"}}}, "url"},
		"sources":                   {map[string]any{"sources": many(20, "s")}, "/report/sources"},
		"untried":                   {map[string]any{"untried": many(10, "u")}, "/report/untried"},
		"comparison without URL":    {one(comparison), "url"},
		"code without path":         {one(map[string]any{"path": nil}), "path"},
		"code without commit":       {one(map[string]any{"commit": nil}), "commit"},
		"structure without path":    {one(map[string]any{"part": "structure", "path": nil}), "path"},
		"structure without commit":  {one(map[string]any{"part": "structure", "commit": nil}), "commit"},
		"structure with a URL only": {one(map[string]any{"part": "structure", "path": nil, "commit": nil, "url": "https://a.b"}), "path"},
		"six of structure":          {map[string]any{"findings": many(5, projectFinding(map[string]any{"part": "structure"}))}, "/report/findings"},
		"state with a URL only":     {one(map[string]any{"part": "state", "path": nil, "commit": nil, "url": "https://a.b"}), "path"},
		"a commit that is none":     {one(map[string]any{"commit": "main"}), "/report/findings/0/commit"},
		"a URL that is no page":     {one(map[string]any{"url": "file:///etc/passwd"}), "/report/findings/0/url"},
		"a mark of the flow":        {one(map[string]any{"unconfirmed": false}), "unconfirmed"},
		"a mark of the flow lost":   {map[string]any{"security_lost": false}, "security_lost"},
	} {
		err := ValidateResult(ResultProjectReview, projectResult(t, c.changes))
		if err == nil || !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: %v, want the field %s", name, err, c.field)
		}
	}
}

// The limit of 5 is that of the structure findings alone.
func TestAProjectReviewResultHasUpToFiveStructureFindings(t *testing.T) {
	findings := make([]any, 0, 20)
	for i := range 20 {
		part := PartGap
		if i < 5 {
			part = PartStructure
		}
		findings = append(findings, projectFinding(map[string]any{"part": part}))
	}
	if err := ValidateResult(ResultProjectReview, projectResult(t, map[string]any{"findings": findings})); err != nil {
		t.Fatal(err)
	}
}
