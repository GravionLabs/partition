package protocol

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/schema"
)

func TestTheSchemaNamesTheKinds(t *testing.T) {
	data, err := schema.FS.ReadFile("protocol/result-verdict.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs struct {
			Kind struct {
				Enum []FindingKind `json:"enum"`
			} `json:"kind"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(doc.Defs.Kind.Enum, FindingKinds) {
		t.Errorf("the schema lists %q, want %q", doc.Defs.Kind.Enum, FindingKinds)
	}
}

// A result with another kind is taken; such a finding, and one without a kind,
// counts as unknown and not as other.
func TestAnotherKindIsNoKindAndNoError(t *testing.T) {
	for _, field := range []string{``, `,"kind":"style"`, `,"kind":"unknown"`, `,"kind":""`, `,"kind":7`, `,"kind":null`,
		`,"kind":["design"]`, `,"kind":{"a":1}`, `,"kind":true`} {
		result := `{"verdict":"changes","commit":"0123456789abcdef0123456789abcdef01234567","findings":[{"text":"x"` + field + `}]}`
		if err := ValidateResult(ResultVerdict, []byte(result)); err != nil {
			t.Errorf("%s: %v", field, err)
		}
		var v VerdictResult
		if err := json.Unmarshal([]byte(result), &v); err != nil {
			t.Fatalf("%s: %v", field, err)
		}
		if f := v.Findings[0]; f.Text != "x" || f.Kind != "" || f.Kind.Counted() != KindUnknown || f.Kind.Counted() == KindOther {
			t.Errorf("%s: %+v", field, f)
		}
	}
	for _, k := range FindingKinds {
		var f Finding
		if err := json.Unmarshal([]byte(`{"text":"x","kind":"`+string(k)+`"}`), &f); err != nil || f.Kind != k || f.Kind.Counted() != k {
			t.Errorf("%s: %+v %v", k, f, err)
		}
	}
}
