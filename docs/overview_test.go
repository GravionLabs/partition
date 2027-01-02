package docs_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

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

// diagram is what the tests read of a Cartouche file of docs/diagrams/.
type diagram struct {
	Kind         string
	States       []struct{ ID, Type, Name string }
	Transitions  []struct{ From, To string }
	Elements     []struct{ ID, Name, Stereotype string }
	Participants []struct{ ID, Name string }
	Messages     []message
	Classes      []struct {
		ID, Name, Stereotype string
		Attributes           []struct{ Name string }
		Methods              []struct{ Name string }
	}
	Relations []struct{ Kind, From, To string }
}

// message is a message of a sequence diagram, or a fragment that holds some.
type message struct {
	From, To, Text string
	Messages       []message
	Else           []struct{ Messages []message }
}

// readDiagram reads the Cartouche file of a diagram, and holds the page to show
// its two pictures and to link it, under the heading.
func readDiagram(t *testing.T, heading, name, kind string) diagram {
	t.Helper()
	section := architectureSection(t, heading)
	for _, link := range []string{
		"](" + publishedPictures + "diagram-" + name + "-light.png)",
		"](" + publishedPictures + "diagram-" + name + "-dark.png)",
		"](diagrams/" + name + ".uml.yaml)",
	} {
		if !strings.Contains(section, link) {
			t.Errorf("docs/architecture.md, %q, lacks %s", heading, link)
		}
	}
	var out diagram
	if err := yaml.Unmarshal([]byte(read(t, "diagrams/"+name+".uml.yaml")), &out); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if out.Kind != kind {
		t.Fatalf("%s is a %q, not a %s", name, out.Kind, kind)
	}
	return out
}

// TestArchitectureHasNoMermaid: its diagrams are Cartouche files.
func TestArchitectureHasNoMermaid(t *testing.T) {
	t.Parallel()
	if strings.Contains(read(t, architecture), "```mermaid") {
		t.Error("docs/architecture.md has a Mermaid block")
	}
}

// TestTheMessagesAreNumberedBesideTheSequences: Cartouche draws no numbers, so
// the text lists the messages of each sequence in their order.
func TestTheMessagesAreNumberedBesideTheSequences(t *testing.T) {
	t.Parallel()
	for heading, name := range map[string]string{"Events and reactions": "events", "A job and its lease": "job-and-lease"} {
		drawn := readDiagram(t, heading, name, "sequence-diagram")
		who := map[string]string{}
		for _, participant := range drawn.Participants {
			who[participant.ID] = participant.Name
		}
		var want []string
		var walk func([]message)
		walk = func(messages []message) {
			for _, m := range messages {
				if m.From != "" {
					want = append(want, fmt.Sprintf("%d. %s → %s: %s", len(want)+1, who[m.From], who[m.To], m.Text))
				}
				walk(m.Messages)
				for _, branch := range m.Else {
					walk(branch.Messages)
				}
			}
		}
		walk(drawn.Messages)
		listed := regexp.MustCompile(`(?m)^\d+\. .+ → .+$`).FindAllString(architectureSection(t, heading), -1)
		if len(want) == 0 || !slices.Equal(listed, want) {
			t.Errorf("%q lists\n%s\nthe diagram has\n%s", heading, strings.Join(listed, "\n"), strings.Join(want, "\n"))
		}
	}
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
	for _, name := range []string{"item-way", "item-repair", "item-wait", "person-merged", "handover", "handback", "closed"} {
		states := readDiagram(t, "The default flow", name, "state-diagram")
		names, types := map[string]string{}, map[string]string{}
		for _, state := range states.States {
			names[state.ID], types[state.ID] = state.Name, state.Type
		}
		for _, way := range states.Transitions {
			from, to := names[way.From], names[way.To]
			if types[way.To] == "final" {
				if !ends[from] {
					t.Errorf("%s draws %q as an end", name, from)
				}
				continue
			}
			if types[way.From] == "initial" {
				from = flow.StepNew
			}
			drawn[from+" --> "+to] = true
		}
	}

	for way := range want {
		if !drawn[way] {
			t.Errorf("the diagrams of docs/architecture.md do not draw %s of %s v%d", way, latest.Name(), latest.Version())
		}
	}
	for way := range drawn {
		if !want[way] {
			t.Errorf("the diagrams of docs/architecture.md draw %s, which %s v%d does not describe", way, latest.Name(), latest.Version())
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
	for _, name := range []string{"Tracker", "IssueTracker", "CodeHost", "PlanTracker", "ProposalTracker", "DependencyTracker", "ReleaseHost", "SyncHost"} {
		seams[name] = declared[name]
	}
	for name, methods := range seams {
		if len(methods) == 0 {
			t.Fatalf("the sources have no interface %s", name)
		}
	}
	seen, implements := map[string]bool{}, map[string]bool{}
	for _, name := range []string{"seams", "seams-code", "seams-log"} {
		drawn := readDiagram(t, "Built to change", name, "class-diagram")
		ids := map[string]string{}
		for _, class := range drawn.Classes {
			ids[class.ID] = class.Name
			if class.Stereotype != "interface" {
				continue
			}
			seam, known := seams[class.Name]
			if !known {
				t.Errorf("seams draws the interface %s, which is none of the seams", class.Name)
				continue
			}
			seen[class.Name] = true
			var methods []string
			for _, method := range class.Methods {
				methods = append(methods, method.Name)
			}
			for _, attribute := range class.Attributes {
				methods = append(methods, attribute.Name)
			}
			has := slices.Clone(seam)
			slices.Sort(methods)
			slices.Sort(has)
			if !slices.Equal(methods, has) {
				t.Errorf("seams draws %s with %v, it has %v", class.Name, methods, has)
			}
		}
		for _, relation := range drawn.Relations {
			if relation.Kind == "realization" {
				implements[ids[relation.From]+" "+ids[relation.To]] = true
			}
		}
	}
	for name := range seams {
		if !seen[name] {
			t.Errorf("seams does not draw the interface %s", name)
		}
		for _, implementation := range []string{"Client", "Fake"} {
			if name != "Log" && !implements[implementation+" "+name] {
				t.Errorf("seams does not draw that %s implements %s", implementation, name)
			}
		}
	}
}

func TestArchitectureShowsEveryPart(t *testing.T) {
	t.Parallel()
	var names, optional []string
	for _, name := range []string{"parts", "parts-optional"} {
		for _, element := range readDiagram(t, "Architecture", name, "component-diagram").Elements {
			names = append(names, element.Name)
			if element.Stereotype == "optional" {
				optional = append(optional, element.ID)
			}
		}
	}
	all := strings.Join(names, "\n")
	for _, part := range []string{"partition dispatch", "store:", "partition worker", "web app", "sign-in", "log viewer", "MCP server", "notifier"} {
		if !strings.Contains(all, part) {
			t.Errorf("the picture of the parts does not show %q", part)
		}
	}
	slices.Sort(optional)
	if want := []string{"B", "K", "MCP", "NT", "P", "S"}; !slices.Equal(optional, want) {
		t.Errorf("the picture of the parts marks %v as optional, not %v", optional, want)
	}
}
