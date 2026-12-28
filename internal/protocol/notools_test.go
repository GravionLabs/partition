package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestAJobWithoutToolsAndAWorkerThatRunsOneGoOverTheWire(t *testing.T) {
	req := &RegisterRequest{Header: Header{ProtocolVersion: Version}, Name: "n", Tags: []string{}, Slots: 1,
		Harnesses: []Harness{{Harness: "claude", Accounts: []string{"a"}, NoTools: true}}}
	data, err := Encode(req)
	if err != nil {
		t.Fatal(err)
	}
	var back RegisterRequest
	if err := Decode(data, &back); err != nil || !back.Harnesses[0].NoTools {
		t.Fatalf("%v %s", err, data)
	}
	session := `{"repo":"o/r","item":"1","role":"r","prompt":"p","ref":"main","base":"main","tier":"t",` +
		`"harness":"claude","result_schema":"report_check","no_tools":%s}`
	for limits, ok := range map[string]bool{
		`{"max_cost_usd":0.25,"time_limit_seconds":300}`: true,
		`{"max_cost_usd":0,"time_limit_seconds":300}`:    false,
		`{"max_cost_usd":0.25}`:                          false,
	} {
		_, err := check("pull.schema.json#/$defs/session", []byte(strings.Replace(session, "%s", limits, 1)))
		if (err == nil) != ok {
			t.Errorf("%s: %v", limits, err)
		}
	}
}

// The document of each result shape stands alone, as a harness gets it.
func TestAResultSchemaDocumentNeedsNoOtherFile(t *testing.T) {
	for _, name := range []string{ResultPullRequest, ResultVerdict, ResultCommits, ResultReport, ResultReportCheck,
		ResultProjectReview, ResultCandidateReport, ResultBreakdown} {
		doc, err := ResultSchemaDocument(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(doc, "common.schema.json") || strings.Contains(doc, `"$schema"`) || strings.Contains(doc, `"$id"`) {
			t.Errorf("%s: %s", name, doc)
		}
		var value any
		if err := json.Unmarshal([]byte(doc), &value); err != nil {
			t.Fatal(err)
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource("mem:///s.json", value); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Compile("mem:///s.json"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ResultSchemaDocument("nothing"); err == nil {
		t.Error("an unknown shape has a document")
	}
}
