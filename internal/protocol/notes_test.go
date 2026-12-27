package protocol

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/schema"
)

const reviewedCommit = "0123456789abcdef0123456789abcdef01234567"

// No shape of the notes or of the tried points costs a review its verdict.
func TestNotesOfAnyShapeKeepTheVerdict(t *testing.T) {
	note := Note{Text: "Rename it.", Path: "a.go"}
	for field, want := range map[string]Notes{
		``:                  nil,
		`,"notes":null`:     nil,
		`,"notes":"all"`:    nil,
		`,"notes":{"a":1}`:  nil,
		`,"notes":[]`:       nil,
		`,"items":"none"`:   nil,
		`,"main_path":true`: nil,
		`,"notes":[{"text":"Rename it.","path":"a.go","line":3},{"text":"Fine."}]`:            {note, {Text: "Fine."}},
		`,"notes":[null,3,"x",[],{},{"path":"a.go"},{"text":""},{"text":7},{"text":"Fine."}]`: {{Text: "Fine."}},
	} {
		result := []byte(`{"verdict":"approve","commit":"` + reviewedCommit + `","findings":[]` + field + `}`)
		if err := ValidateResult(ResultVerdict, result); err != nil {
			t.Errorf("%s: %v", field, err)
		}
		var v VerdictResult
		if err := json.Unmarshal(result, &v); err != nil || v.Verdict != "approve" || !slices.Equal(v.Notes, want) {
			t.Errorf("%s: %+v, %v", field, v, err)
		}
	}
}

func TestTheShapesOfTheNotesAndOfTheMainPath(t *testing.T) {
	for _, c := range []struct {
		def, body string
		valid     bool
	}{
		{"notes", `[{"text":"n","path":"a.go"},{"text":"n"}]`, true},
		{"notes", `[{"path":"a.go"}]`, false},
		{"notes", `[{"text":""}]`, false},
		{"notes", `"n"`, false},
		{"main_path", `{"result":"untried","done":"No browser."}`, true},
		{"main_path", `{"result":"works"}`, false},
		{"main_path", `{"result":"could not be tried","done":"x"}`, false},
	} {
		if _, err := check("result-verdict.schema.json#/$defs/"+c.def, []byte(c.body)); (err == nil) != c.valid {
			t.Errorf("%s %s: valid %t, error %v", c.def, c.body, c.valid, err)
		}
	}
}

// An acceptance reports its points in the shape a candidate report has. The
// schema repeats it, since the document of a result shape needs no other file.
func TestTheItemsOfAVerdictAreThoseOfACandidateReport(t *testing.T) {
	read := func(name string) (doc struct {
		Properties struct {
			Items any `json:"items"`
		} `json:"properties"`
		Defs struct {
			Number any `json:"number"`
			Items  any `json:"items"`
		} `json:"$defs"`
	}) {
		data, err := schema.FS.ReadFile("protocol/result-" + name + ".schema.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	verdict, candidate := read(ResultVerdict), read(ResultCandidateReport)
	if verdict.Defs.Items == nil || !reflect.DeepEqual(verdict.Defs.Items, candidate.Properties.Items) ||
		!reflect.DeepEqual(verdict.Defs.Number, candidate.Defs.Number) {
		t.Errorf("a verdict has %v, a candidate report %v", verdict.Defs.Items, candidate.Properties.Items)
	}
}
