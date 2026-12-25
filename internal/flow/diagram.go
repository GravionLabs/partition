package flow

import (
	"slices"
	"strings"
)

// This file draws a Description as Markdown: the normal way as a Mermaid state
// diagram, the disturbances as a table. docs/flow.md holds what it gives.

// kindWords are the words a label holds for a kind of step, so that the kinds
// can be told apart without color. A step of another kind has none.
var kindWords = map[StepKind]string{
	StepKindSession: "session",
	StepKindPerson:  "person",
	StepKindEnd:     "end",
}

// DiagramLegend explains the diagrams and tables of Diagram.
func DiagramLegend() string {
	return "In the diagrams and tables of the flows a word in brackets tells the kind of a step: `(" +
		kindWords[StepKindSession] + ")` has a session, `(" +
		kindWords[StepKindPerson] + ")` waits for a person, `(" +
		kindWords[StepKindEnd] + ")` ends the item or task. A step without such a word is the start, " +
		"a wait for something no person has to do, or a merge. A diagram shows the normal way of the latest version; " +
		"the table below it shows the disturbances. `every step` stands for every step but the one the row leads to and those that end.\n"
}

// Diagram returns a Mermaid block with the normal way of a description and,
// where it has disturbances, a table of them.
func Diagram(d Description) string {
	labels := map[string]string{}
	for _, s := range d.Steps {
		labels[s.Name] = s.Name
		if word := kindWords[s.Kind]; word != "" {
			labels[s.Name] += " (" + word + ")"
		}
	}
	// Mermaid ends a label of a transition at a colon or a semicolon.
	plain := strings.NewReplacer(";", ",", ":", ",")

	drawn := map[string]bool{}
	for _, t := range d.Transitions {
		if !t.Disturbance {
			drawn[t.From], drawn[t.To] = true, true
		}
	}
	var b strings.Builder
	b.WriteString("```mermaid\nstateDiagram-v2\n")
	for _, s := range d.Steps {
		if drawn[s.Name] {
			b.WriteString("  state \"" + labels[s.Name] + "\" as " + s.Name + "\n")
		}
	}
	for _, s := range d.Steps {
		if drawn[s.Name] && s.Kind == StepKindStart {
			b.WriteString("  [*] --> " + s.Name + "\n")
		}
	}
	for _, t := range d.Transitions {
		if !t.Disturbance {
			b.WriteString("  " + t.From + " --> " + t.To + ": " + plain.Replace(t.Cause) + "\n")
		}
	}
	for _, s := range d.Steps {
		if drawn[s.Name] && s.Kind == StepKindEnd {
			b.WriteString("  " + s.Name + " --> [*]\n")
		}
	}
	b.WriteString("```\n")

	if !slices.ContainsFunc(d.Transitions, func(t Transition) bool { return t.Disturbance }) {
		return b.String()
	}
	cell := func(step string) string {
		if step == AnyStep {
			return "every step"
		}
		return "`" + step + "`" + strings.TrimPrefix(labels[step], step)
	}
	b.WriteString("\n| Disturbance from | To | Cause |\n| :-- | :-- | :-- |\n")
	for _, t := range d.Transitions {
		if t.Disturbance {
			b.WriteString("| " + cell(t.From) + " | " + cell(t.To) + " | " + strings.ReplaceAll(t.Cause, "|", `\|`) + " |\n")
		}
	}
	return b.String()
}
