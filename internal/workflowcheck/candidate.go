// Package workflowcheck reads what a workflow file of a repository has to keep
// for partition. repo check asks it (internal/dispatcher), and the templates of
// new products are held to it (internal/template).
package workflowcheck

import (
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"
)

// requestInRunName matches an expression that puts the input request into the
// name of a run; partition finds the run by its value. A brace ends the
// expression unless it stands in a string, as the placeholder of format does.
// Expressions do not tell the case of names apart.
var requestInRunName = regexp.MustCompile(`(?i)\$\{\{(?:'[^']*'|[^'}])*?inputs(\.request\b|\[\s*'request'\s*\])`)

// CandidateProblems says what of the contract of the candidate workflow that
// its file shows it does not keep: the trigger, the inputs and run-name.
func CandidateProblems(data []byte) []string {
	var workflow struct {
		RunName string    `yaml:"run-name"`
		On      yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		return []string{"the file is not a readable workflow"}
	}
	var problems []string
	type input struct {
		Required bool `yaml:"required"`
		Default  any  `yaml:"default"`
	}
	var inputs map[string]input
	dispatch := false
	switch on := workflow.On; on.Kind {
	case yaml.ScalarNode:
		dispatch = on.Value == "workflow_dispatch"
	case yaml.SequenceNode:
		dispatch = slices.ContainsFunc(on.Content, func(n *yaml.Node) bool { return n.Value == "workflow_dispatch" })
	case yaml.MappingNode:
		var events map[string]yaml.Node
		if on.Decode(&events) == nil {
			if node, ok := events["workflow_dispatch"]; ok {
				dispatch = true
				var value struct {
					Inputs map[string]input `yaml:"inputs"`
				}
				if node.Decode(&value) != nil {
					problems = append(problems, "the inputs of workflow_dispatch cannot be read")
				}
				inputs = value.Inputs
			}
		}
	}
	if !dispatch {
		problems = append(problems, "it has no trigger workflow_dispatch")
	} else {
		for _, name := range []string{"commit", "request"} {
			if _, ok := inputs[name]; !ok {
				problems = append(problems, "workflow_dispatch has no input "+name)
			}
		}
		for name, in := range inputs {
			if name != "commit" && name != "request" && in.Required && in.Default == nil {
				problems = append(problems, "it requires the input "+name+", which partition does not send")
			}
		}
		slices.Sort(problems)
	}
	if !requestInRunName.MatchString(workflow.RunName) {
		problems = append(problems, "its run-name does not contain the input request")
	}
	return problems
}
