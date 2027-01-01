package docs_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

const refinementGuide = "refinement.md"

func TestTheRefinementGuideHasItsDiagramsAndLabels(t *testing.T) {
	t.Parallel()
	text := read(t, refinementGuide)
	for _, kind := range []string{"sequenceDiagram", "flowchart TD"} {
		blocks := mermaidBlocks(text, kind)
		if len(blocks) != 1 {
			t.Fatalf("%d diagrams of the kind %s, want one", len(blocks), kind)
		}
		// Where a person decides is said in words, not by a color.
		if !strings.Contains(strings.ToLower(blocks[0]), "you decide") {
			t.Errorf("the %s does not say where a person decides", kind)
		}
		for _, color := range []string{"style ", "classDef", "rect "} {
			if strings.Contains(blocks[0], color) {
				t.Errorf("the %s marks with %q", kind, color)
			}
		}
	}
	for _, want := range []string{"sets the label " + config.DefaultAcceptedLabel, "the label " + config.DefaultAcceptedLabel + " or issue by issue",
		"Or set the label `" + config.DefaultAcceptedLabel + "`"} {
		if !strings.Contains(text, want) {
			t.Errorf("the guide lacks %q for the accepted label on a collecting issue", want)
		}
	}
	for _, label := range []string{"| `partition:refine`, the refine label |", "| `needs-refinement` |", "| `ready`, the default accept label |",
		"`" + config.RefinementLabel + "`", "`" + config.ProposalLabel + "`"} {
		if !strings.Contains(text, label) {
			t.Errorf("the guide lacks %q", label)
		}
	}
}

func TestTheRefinementGuideIsLinked(t *testing.T) {
	t.Parallel()
	for path, link := range map[string]string{
		"../README.md": "](docs/refinement.md)",
		"flow.md":      "](refinement.md)",
		"running.md":   "](refinement.md)",
	} {
		if !strings.Contains(read(t, path), link) {
			t.Errorf("%s does not name the guide to the refinement", path)
		}
	}
}

// mermaidBlocks returns the Mermaid diagrams of a text that start with kind.
func mermaidBlocks(text, kind string) []string {
	var blocks []string
	for _, part := range strings.Split(text, "```mermaid\n")[1:] {
		block, _, _ := strings.Cut(part, "```")
		if strings.HasPrefix(block, kind+"\n") {
			blocks = append(blocks, block)
		}
	}
	return blocks
}
