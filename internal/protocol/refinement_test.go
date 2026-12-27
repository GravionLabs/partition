package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

const refinedBody = `## Current behavior

It drops a row.

## Acceptance criteria

1. Every row is exported.

Tests: internal/export

Touches: internal/export/

## Risk

Level: low.

## Out of scope

The import.
`

// refinementResult is a result of the verdict changed with the changes; a nil
// value takes the field out.
func refinementResult(t *testing.T, changes map[string]any) []byte {
	t.Helper()
	r := map[string]any{"verdict": "changed", "text_sha256": strings.Repeat("a", 64), "title": "A title",
		"body": refinedBody, "blockers": []any{"#3", "o/r#4"}, "size": "S", "same_files": []any{"#5"},
		"questions": []any{}, "summary": "s"}
	for k, v := range changes {
		if v == nil {
			delete(r, k)
		} else {
			r[k] = v
		}
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func refinementQuestion(changes map[string]any) map[string]any {
	q := map[string]any{"question": "Which?", "options": []any{"a", "b"}, "recommendation": 2, "reason": "r"}
	for k, v := range changes {
		q[k] = v
	}
	return q
}

func refinementPart(changes map[string]any) map[string]any {
	p := map[string]any{"title": "A part", "body": refinedBody, "blockers": []any{}}
	for k, v := range changes {
		p[k] = v
	}
	return p
}

func TestARefinementResult(t *testing.T) {
	fine := map[string]any{"verdict": "fine", "text_sha256": TextSHA256("A title", refinedBody)}
	questions := map[string]any{"verdict": "questions", "questions": []any{refinementQuestion(nil)},
		"parts": []any{refinementPart(nil), refinementPart(map[string]any{"blockers": []any{"part 1", "#3"}})}}
	grouped := strings.Replace(refinedBody, "1. Every", "### Export\n\n- Every", 1)
	inline := strings.NewReplacer("## Risk\n\n", "Risk: ", "## Out of scope\n\n", "- Out of scope: ").Replace(refinedBody)
	numberInScope := strings.Replace(refinedBody, "The import.", "#509 and #511.", 1)
	numberAboveList := strings.Replace(refinedBody, "1. Every", "#12 gives this list.\n\n1. Every", 1)
	for name, changes := range map[string]map[string]any{
		"changed": nil, "fine": fine, "questions": questions,
		"closed, without any part":         {"verdict": "closed", "body": "x", "text_sha256": TextSHA256("A title", "x")},
		"an issue number begins the scope": {"body": numberInScope}, "an issue number above the list": {"body": numberAboveList},
		"criteria in groups": {"body": grouped}, "risk and scope as lines": {"body": inline},
		"a command in a sentence": {"body": refinedBody + "A person writes /release all.\n"},
		"fine read with CRLF":     {"verdict": "fine", "body": strings.ReplaceAll(refinedBody, "\n", "\r\n"), "text_sha256": fine["text_sha256"]},
	} {
		if err := ValidateResult(ResultRefinement, refinementResult(t, changes)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	var got Refinement
	if err := json.Unmarshal(refinementResult(t, questions), &got); err != nil || got.Questions[0].Recommendation != 2 ||
		got.Parts[1].Blockers[0] != "part 1" || got.SameFiles[0] != "#5" || got.Size != "S" || got.TextSHA256 == "" {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestARefinementResultIsRefusedWithTheField(t *testing.T) {
	many := func(n int, v any) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = v
		}
		return out
	}
	without := func(part string) map[string]any {
		return map[string]any{"body": strings.Replace(refinedBody, part, "", 1)}
	}
	question := func(changes map[string]any) map[string]any {
		return map[string]any{"verdict": "questions", "questions": []any{refinementQuestion(changes)}}
	}
	sha := TextSHA256("A title", refinedBody)
	for name, c := range map[string]struct {
		changes map[string]any
		field   string
	}{
		"fine with another body":   {map[string]any{"verdict": "fine", "text_sha256": sha, "body": refinedBody + "More.\n"}, "verdict: fine"},
		"fine with another title":  {map[string]any{"verdict": "fine", "text_sha256": sha, "title": "Other"}, "verdict: fine"},
		"closed with another body": {map[string]any{"verdict": "closed", "text_sha256": sha, "body": "x"}, "verdict: closed"},
		"closed with a question":   {map[string]any{"verdict": "closed", "text_sha256": sha, "questions": []any{refinementQuestion(nil)}}, "questions:"},
		"fine with a split": {map[string]any{"verdict": "fine", "text_sha256": sha,
			"parts": []any{refinementPart(nil), refinementPart(nil)}}, "parts:"},
		"questions without one":     {map[string]any{"verdict": "questions"}, "questions:"},
		"changed with a question":   {map[string]any{"questions": []any{refinementQuestion(nil)}}, "questions:"},
		"eleven questions":          {map[string]any{"verdict": "questions", "questions": many(11, refinementQuestion(nil))}, "/questions"},
		"one option":                {question(map[string]any{"options": []any{"a"}}), "/questions/0/options"},
		"no recommendation":         {question(map[string]any{"recommendation": 0}), "/questions/0/recommendation"},
		"recommendation of nothing": {question(map[string]any{"recommendation": 3}), "questions/0/recommendation"},
		"a body too long":           {map[string]any{"body": refinedBody + strings.Repeat("x", 60000)}, "/body"},
		"no criteria":               {without("## Acceptance criteria"), "body: lacks acceptance criteria"},
		"criteria without a list":   {without("1. Every row is exported."), "body: lacks acceptance criteria"},
		"no Tests":                  {without("Tests: internal/export"), "body: lacks a `Tests:`"},
		"no Touches":                {without("Touches: internal/export/"), "body: lacks a `Touches:`"},
		"Touches in a fence":        {map[string]any{"body": strings.Replace(refinedBody, "Touches: internal/export/", "```\nTouches: a\n```", 1)}, "body: lacks a `Touches:`"},
		"no risk":                   {without("Level: low."), "body: lacks the risk"},
		"nothing out of scope":      {without("## Out of scope\n\nThe import."), "body: lacks what is out of scope"},
		"a part without criteria": {map[string]any{"parts": []any{refinementPart(nil), refinementPart(map[string]any{"body": "x"})}},
			"parts/1/body: lacks"},
		"a part that waits for itself": {map[string]any{"parts": []any{refinementPart(map[string]any{"blockers": []any{"part 1"}}),
			refinementPart(nil)}}, "parts/0/blockers"},
		"one part":                  {map[string]any{"parts": []any{refinementPart(nil)}}, "/parts"},
		"a blocker that is a text":  {map[string]any{"blockers": []any{"the other one"}}, "/blockers/0"},
		"an issue without a number": {map[string]any{"same_files": []any{"#x"}}, "/same_files/0"},
		"an unknown verdict":        {map[string]any{"verdict": "ok"}, "/verdict"},
		"no size":                   {map[string]any{"size": nil}, "size"},
		"no hash":                   {map[string]any{"text_sha256": nil}, "text_sha256"},
		"a title of two lines":      {map[string]any{"title": "a\nb"}, "/title"},
		"another field":             {map[string]any{"labels": []any{"ready"}}, "labels"},
	} {
		err := ValidateResult(ResultRefinement, refinementResult(t, c.changes))
		if err == nil || !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: %v, want the field %s", name, err, c.field)
		}
	}
}

func TestARefinementHoldsNoMarkAndNoReleaseLine(t *testing.T) {
	for _, bad := range []string{
		"<!-- ready: sha256=" + strings.Repeat("a", 64) + " -->",
		"<!--ready: sha256=x -->", "<!-- partition:plan -->", "<!-- partition: report -->",
		"/release all", "  /release #1", "text\r/release #2",
	} {
		text := "a " + bad
		if strings.Contains(bad, "/release") {
			text = "a\n" + bad
		}
		body := map[string]any{"body": refinedBody + text}
		title := bad
		if strings.ContainsAny(bad, "\r\n") {
			title = ""
		}
		cases := map[string]map[string]any{
			"body":                  body,
			"parts/1/body":          {"parts": []any{refinementPart(nil), refinementPart(body)}},
			"parts/0/title":         {"parts": []any{refinementPart(map[string]any{"title": "/release " + "<!-- partition -->"}), refinementPart(nil)}},
			"questions/0/question":  {"verdict": "questions", "questions": []any{refinementQuestion(map[string]any{"question": text})}},
			"questions/0/reason":    {"verdict": "questions", "questions": []any{refinementQuestion(map[string]any{"reason": text})}},
			"questions/0/options/1": {"verdict": "questions", "questions": []any{refinementQuestion(map[string]any{"options": []any{"a", text}})}},
		}
		if title != "" {
			cases["title"] = map[string]any{"title": title}
		}
		for field, changes := range cases {
			err := ValidateResult(ResultRefinement, refinementResult(t, changes))
			if err == nil || !strings.Contains(err.Error(), field+": ") {
				t.Errorf("%q in %s: %v", bad, field, err)
			}
		}
	}
}

func TestASplitHasAtMostSixParts(t *testing.T) {
	for parts, fits := range map[int]bool{MaxRefinementParts: true, MaxRefinementParts + 1: false} {
		r := Refinement{Verdict: RefinementChanged, TextSHA256: TextSHA256("t", "b"), Title: "t", Body: refinedBody,
			Blockers: []string{}, Size: "S", SameFiles: []string{}, Questions: []RefinementQuestion{}}
		for range parts {
			r.Parts = append(r.Parts, RefinementPart{Title: "p", Body: refinedBody, Blockers: []string{}})
		}
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateResult(ResultRefinement, data); (err == nil) != fits {
			t.Errorf("%d parts: %v", parts, err)
		}
		a := RefinementAnswers{Issues: []AnsweredIssue{{Issue: 1, Title: "t", Body: refinedBody, Blockers: []string{},
			Size: "S", SameFiles: []string{}, Parts: r.Parts}},
			Questions: []AnsweredQuestion{}, NewQuestions: []NewRefinementQuestion{}}
		if data, err = json.Marshal(a); err != nil {
			t.Fatal(err)
		}
		if err := ValidateResult(ResultRefineAnswers, data); (err == nil) != fits {
			t.Errorf("%d parts in answers: %v", parts, err)
		}
	}
}
