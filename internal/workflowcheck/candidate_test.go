package workflowcheck

import (
	"os"
	"strings"
	"testing"
)

const goodCandidate = `name: candidate
run-name: candidate ${{ inputs.request || 'check' }}
on:
  workflow_dispatch:
    inputs:
      commit: {required: true, type: string}
      request: {required: true, type: string}
`

func TestWhatTheCandidateWorkflowTakes(t *testing.T) {
	t.Parallel()
	replace := func(old, new string) string { return strings.Replace(goodCandidate, old, new, 1) }
	for name, c := range map[string]struct {
		file string
		want string
	}{
		"good":                  {goodCandidate, ""},
		"index form":            {replace("inputs.request || 'check'", "github.event.inputs['request']"), ""},
		"format placeholder":    {replace("inputs.request || 'check'", "format('candidate {0}', inputs.request)"), ""},
		"other case":            {replace("inputs.request", "INPUTS.request"), ""},
		"after the expression":  {replace("inputs.request || 'check' }}", "github.sha }} inputs.request"), "run-name"},
		"optional extra input":  {goodCandidate + "      more: {type: string}\n", ""},
		"extra with default":    {goodCandidate + "      more: {required: true, default: x}\n", ""},
		"required extra input":  {goodCandidate + "      more: {required: true}\n", "requires the input more"},
		"no commit":             {replace("      commit: {required: true, type: string}\n", ""), "no input commit"},
		"no request":            {replace("      request: {required: true, type: string}\n", ""), "no input request"},
		"no run-name":           {replace("run-name: candidate ${{ inputs.request || 'check' }}\n", ""), "run-name"},
		"the word only":         {replace("${{ inputs.request || 'check' }}", "on request"), "run-name"},
		"another input":         {replace("inputs.request ||", "inputs.requester ||"), "run-name"},
		"a list of triggers":    {"run-name: ${{ inputs.request }}\non: [push, workflow_dispatch]\n", "no input commit"},
		"one trigger":           {"run-name: ${{ inputs.request }}\non: push\n", "no trigger workflow_dispatch"},
		"dispatch without keys": {"run-name: ${{ inputs.request }}\non:\n  workflow_dispatch:\n", "no input commit"},
		"not yaml":              {"on: [", "not a readable workflow"},
		"empty":                 {"", "no trigger workflow_dispatch"},
	} {
		got := strings.Join(CandidateProblems([]byte(c.file)), "; ")
		if (c.want == "" && got != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// The workflow of partition itself keeps the contract.
	own, err := os.ReadFile("../../.github/workflows/candidate.yml")
	if err != nil {
		t.Fatal(err)
	}
	if got := CandidateProblems(own); len(got) != 0 {
		t.Errorf("candidate.yml: %v", got)
	}
}
