package docs_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// architecture is the page of the design, where its diagrams are.
const architecture = "architecture.md"

// architectureSection returns the section of docs/architecture.md under a heading.
func architectureSection(t *testing.T, heading string) string {
	t.Helper()
	_, section, found := strings.Cut(read(t, architecture), "\n## "+heading+"\n")
	if !found {
		t.Fatalf("docs/architecture.md has no section %q", heading)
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

// TestStateDiagramIsTheDefaultFlow holds the state diagrams of docs/architecture.md,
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
	for _, block := range mermaidBlocks(architectureSection(t, "The default flow"), "stateDiagram-v2") {
		for _, match := range edge.FindAllStringSubmatch(block, -1) {
			from, to := match[1], match[2]
			if to == "[*]" {
				if !ends[from] {
					t.Errorf("docs/architecture.md draws %q as an end", from)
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
			t.Errorf("docs/architecture.md does not draw %s of %s v%d", way, latest.Name(), latest.Version())
		}
	}
	for way := range drawn {
		if !want[way] {
			t.Errorf("docs/architecture.md draws %s, which %s v%d does not describe", way, latest.Name(), latest.Version())
		}
	}
}

// TestNoFlowVersionIsNamed: a version number there goes stale.
func TestNoFlowVersionIsNamed(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"../README.md", architecture} {
		if found := regexp.MustCompile("`default`,? v\\d+").FindString(read(t, path)); found != "" {
			t.Errorf("%s names a version of the default flow: %s", path, found)
		}
	}
	if !strings.Contains(architectureSection(t, "The default flow"), "](flow.md#the-default-flow)") {
		t.Error("docs/architecture.md does not link the versions of the default flow")
	}
}

// parseFolder returns the files of a folder of Go sources, without its tests.
// The class diagram is compared with the sources: importing the dispatcher
// would make every change of a document build the web app it embeds.
func parseFolder(t *testing.T, folder string) []*ast.File {
	t.Helper()
	paths, err := filepath.Glob(folder + "/*.go")
	if err != nil || len(paths) == 0 {
		t.Fatalf("%s has no Go files: %v", folder, err)
	}
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	return files
}

// interfaceMethods returns the methods of the interfaces of a folder by name.
func interfaceMethods(t *testing.T, folder string) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	for _, file := range parseFolder(t, folder) {
		ast.Inspect(file, func(node ast.Node) bool {
			spec, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}
			if typ, ok := spec.Type.(*ast.InterfaceType); ok {
				for _, method := range typ.Methods.List {
					for _, name := range method.Names {
						found[spec.Name.Name] = append(found[spec.Name.Name], name.Name)
					}
				}
			}
			return true
		})
	}
	return found
}

func TestClassDiagramHasTheSeams(t *testing.T) {
	t.Parallel()
	seams := map[string][]string{"Log": interfaceMethods(t, "../internal/events")["Log"]}
	declared := interfaceMethods(t, "../internal/dispatcher")
	for _, name := range []string{"Tracker", "IssueTracker", "CodeHost", "PlanTracker", "ProposalTracker", "DependencyTracker", "CodeScanningTracker", "ReleaseHost", "SyncHost"} {
		seams[name] = declared[name]
	}
	for name, methods := range seams {
		if len(methods) == 0 {
			t.Fatalf("the sources have no interface %s", name)
		}
	}
	blocks := mermaidBlocks(architectureSection(t, "Built to change"), "classDiagram")
	if len(blocks) != 1 {
		t.Fatalf("docs/architecture.md has %d class diagrams", len(blocks))
	}
	classes := regexp.MustCompile(`(?s)class (\w+) \{\n\s*<<interface>>\n(.*?)\}`)
	method := regexp.MustCompile(`(?m)^\s*(\w+)\(`)
	seen := map[string]bool{}
	for _, class := range classes.FindAllStringSubmatch(blocks[0], -1) {
		name := class[1]
		seam, known := seams[name]
		if !known {
			t.Errorf("docs/architecture.md draws the interface %s, which is none of the seams", name)
			continue
		}
		seen[name] = true
		var drawn []string
		has := slices.Clone(seam)
		for _, match := range method.FindAllStringSubmatch(class[2], -1) {
			drawn = append(drawn, match[1])
		}
		slices.Sort(drawn)
		slices.Sort(has)
		if !slices.Equal(drawn, has) {
			t.Errorf("docs/architecture.md draws %s with %v, it has %v", name, drawn, has)
		}
	}
	for name := range seams {
		if !seen[name] {
			t.Errorf("docs/architecture.md does not draw the interface %s", name)
		}
		for _, implementation := range []string{"Client", "Fake"} {
			if name != "Log" && !strings.Contains(blocks[0], "  "+name+" <|.. "+implementation+"\n") {
				t.Errorf("docs/architecture.md does not draw that %s implements %s", implementation, name)
			}
		}
	}
}

func TestArchitectureShowsEveryPart(t *testing.T) {
	t.Parallel()
	blocks := mermaidBlocks(architectureSection(t, "Architecture"), "flowchart LR")
	if len(blocks) != 1 {
		t.Fatalf("docs/architecture.md has %d pictures of the parts", len(blocks))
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
