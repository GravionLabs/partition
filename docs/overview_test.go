package docs_test

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
)

// readmeSection returns the section of README.md under a heading.
func readmeSection(t *testing.T, heading string) string {
	t.Helper()
	_, section, found := strings.Cut(read(t, "../README.md"), "\n## "+heading+"\n")
	if !found {
		t.Fatalf("README.md has no section %q", heading)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	return section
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

// TestStateDiagramIsTheDefaultFlow holds the state diagrams of the README,
// together, to the description of the newest default flow: the same ways
// between the same steps, none more and none less.
func TestStateDiagramIsTheDefaultFlow(t *testing.T) {
	t.Parallel()
	latest, found := flow.Builtin().Latest("default")
	if !found {
		t.Fatal("no default flow")
	}
	description := latest.(flow.Describer).Describe()

	ends := map[string]bool{}
	for _, step := range description.Steps {
		ends[step.Name] = step.Kind == flow.StepKindEnd
	}
	want := map[string]bool{}
	for _, transition := range description.Transitions {
		if transition.From != flow.AnyStep {
			want[transition.From+" --> "+transition.To] = true
			continue
		}
		for _, step := range description.Steps {
			if step.Name != transition.To && step.Kind != flow.StepKindEnd {
				want[step.Name+" --> "+transition.To] = true
			}
		}
	}

	drawn := map[string]bool{}
	edge := regexp.MustCompile(`(?m)^\s*(\[\*\]|\w+) --> (\[\*\]|\w+)`)
	for _, block := range mermaidBlocks(readmeSection(t, "The default flow"), "stateDiagram-v2") {
		for _, match := range edge.FindAllStringSubmatch(block, -1) {
			from, to := match[1], match[2]
			if to == "[*]" {
				if !ends[from] {
					t.Errorf("README.md draws %q as an end", from)
				}
				continue
			}
			if from == "[*]" {
				from = flow.StepNew
			}
			drawn[from+" --> "+to] = true
		}
	}

	for way := range want {
		if !drawn[way] {
			t.Errorf("README.md does not draw %s of %s v%d", way, latest.Name(), latest.Version())
		}
	}
	for way := range drawn {
		if !want[way] {
			t.Errorf("README.md draws %s, which %s v%d does not describe", way, latest.Name(), latest.Version())
		}
	}
}

// TestReadmeNamesNoFlowVersion: a version number there goes stale.
func TestReadmeNamesNoFlowVersion(t *testing.T) {
	t.Parallel()
	text := read(t, "../README.md")
	if found := regexp.MustCompile("`default`,? v\\d+").FindString(text); found != "" {
		t.Errorf("README.md names a version of the default flow: %s", found)
	}
	if !strings.Contains(readmeSection(t, "The default flow"), "](docs/flow.md#the-default-flow)") {
		t.Error("README.md does not link the versions of the default flow")
	}
}

// The seams of the class diagram, each implemented by the GitHub client and by
// the fake.
var (
	_ dispatcher.Tracker           = (*github.Client)(nil)
	_ dispatcher.IssueTracker      = (*github.Client)(nil)
	_ dispatcher.CodeHost          = (*github.Client)(nil)
	_ dispatcher.PlanTracker       = (*github.Client)(nil)
	_ dispatcher.ProposalTracker   = (*github.Client)(nil)
	_ dispatcher.DependencyTracker = (*github.Client)(nil)
	_ dispatcher.ReleaseHost       = (*github.Client)(nil)
	_ dispatcher.SyncHost          = (*github.Client)(nil)

	_ dispatcher.Tracker           = (*fake.Tracker)(nil)
	_ dispatcher.IssueTracker      = (*fake.Tracker)(nil)
	_ dispatcher.CodeHost          = (*fake.CodeHost)(nil)
	_ dispatcher.PlanTracker       = (*fake.Tracker)(nil)
	_ dispatcher.ProposalTracker   = (*fake.Tracker)(nil)
	_ dispatcher.DependencyTracker = (*fake.Tracker)(nil)
	_ dispatcher.ReleaseHost       = (*fake.CodeHost)(nil)
	_ dispatcher.SyncHost          = (*fake.CodeHost)(nil)
)

func TestClassDiagramHasTheSeams(t *testing.T) {
	t.Parallel()
	seams := map[string]reflect.Type{
		"Tracker":           reflect.TypeFor[dispatcher.Tracker](),
		"IssueTracker":      reflect.TypeFor[dispatcher.IssueTracker](),
		"CodeHost":          reflect.TypeFor[dispatcher.CodeHost](),
		"PlanTracker":       reflect.TypeFor[dispatcher.PlanTracker](),
		"ProposalTracker":   reflect.TypeFor[dispatcher.ProposalTracker](),
		"DependencyTracker": reflect.TypeFor[dispatcher.DependencyTracker](),
		"ReleaseHost":       reflect.TypeFor[dispatcher.ReleaseHost](),
		"SyncHost":          reflect.TypeFor[dispatcher.SyncHost](),
		"Log":               reflect.TypeFor[events.Log](),
	}
	blocks := mermaidBlocks(readmeSection(t, "Built to change"), "classDiagram")
	if len(blocks) != 1 {
		t.Fatalf("README.md has %d class diagrams", len(blocks))
	}
	classes := regexp.MustCompile(`(?s)class (\w+) \{\n\s*<<interface>>\n(.*?)\}`)
	method := regexp.MustCompile(`(?m)^\s*(\w+)\(`)
	seen := map[string]bool{}
	for _, class := range classes.FindAllStringSubmatch(blocks[0], -1) {
		name := class[1]
		seam, known := seams[name]
		if !known {
			t.Errorf("README.md draws the interface %s, which is none of the seams", name)
			continue
		}
		seen[name] = true
		var drawn, has []string
		for _, match := range method.FindAllStringSubmatch(class[2], -1) {
			drawn = append(drawn, match[1])
		}
		for m := range seam.Methods() {
			has = append(has, m.Name)
		}
		slices.Sort(drawn)
		slices.Sort(has)
		if !slices.Equal(drawn, has) {
			t.Errorf("README.md draws %s with %v, it has %v", name, drawn, has)
		}
	}
	for name := range seams {
		if !seen[name] {
			t.Errorf("README.md does not draw the interface %s", name)
		}
		for _, implementation := range []string{"Client", "Fake"} {
			if name != "Log" && !strings.Contains(blocks[0], "  "+name+" <|.. "+implementation+"\n") {
				t.Errorf("README.md does not draw that %s implements %s", implementation, name)
			}
		}
	}
}

func TestReadmeShowsEveryPart(t *testing.T) {
	t.Parallel()
	blocks := mermaidBlocks(readmeSection(t, "Architecture"), "flowchart LR")
	if len(blocks) != 1 {
		t.Fatalf("README.md has %d pictures of the parts", len(blocks))
	}
	for _, part := range []string{"partition dispatch", "store:", "partition worker", "web app", "sign-in", "log viewer", "MCP server", "notifier"} {
		if !strings.Contains(blocks[0], part) {
			t.Errorf("the picture of the parts does not show %q", part)
		}
	}
	if !strings.Contains(blocks[0], "class NT,K,S,B,MCP,P optional") {
		t.Error("the picture of the parts does not mark the optional ones")
	}
}
