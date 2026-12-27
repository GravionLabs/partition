package flow_test

import (
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

var updateDiagrams = flag.Bool("update", false, "write the diagrams of docs/flow.md")

// updateCommand writes the diagrams; docs/flow.md and the reference of documents for agents name it.
const updateCommand = "go test ./internal/flow -run TestFlowDocDiagrams -update"

// diagrams are the flows docs/flow.md draws, each in the section with its
// heading. The diagram of flow also serves every flow that draws the same, as
// the task flows do.
var diagrams = []struct{ mark, flow, heading string }{
	{"default", "default", "## The default flow"},
	{"draft", "draft", "## The draft flow"},
	{"report", "report", "## The report flow"},
	{"tasks", flow.KindAcceptance, "## Tasks"},
	{"project-review", flow.KindProjectReview, "### Reviewing a project"},
	{"breakdown", flow.KindBreakdown, "### Breaking a Feature down"},
	{"sync", flow.KindSync, "### A conflicting release pull request"},
	{"release", flow.NameRelease, "## Releases"},
}

// undiagrammed are the flows without a diagram, each with the reason.
var undiagrammed = map[string]string{}

const legendMark = "legend"

func latestDiagram(t *testing.T, r *flow.Registry, name string) string {
	t.Helper()
	f, ok := r.Latest(name)
	if !ok {
		t.Fatalf("no flow %q", name)
	}
	describer, ok := f.(flow.Describer)
	if !ok {
		t.Fatalf("%s does not implement flow.Describer", name)
	}
	return flow.Diagram(describer.Describe())
}

func marks(mark string) (begin, end string) {
	return "<!-- flow-diagram: " + mark + " -->\n", "<!-- /flow-diagram: " + mark + " -->\n"
}

// fill returns doc with want between the marks of mark, and says whether that
// differs from doc.
func fill(doc, mark, want string) (string, bool, error) {
	begin, end := marks(mark)
	if strings.Count(doc, begin) != 1 || strings.Count(doc, end) != 1 {
		return doc, false, fmt.Errorf("docs/flow.md needs the lines %q and %q once each", strings.TrimSpace(begin), strings.TrimSpace(end))
	}
	head, rest, _ := strings.Cut(doc, begin)
	old, tail, found := strings.Cut(rest, end)
	if !found {
		return doc, false, fmt.Errorf("docs/flow.md has %q before %q", strings.TrimSpace(end), strings.TrimSpace(begin))
	}
	return head + begin + want + end + tail, old != want, nil
}

// fillAll fills every pair of marks and returns what it found wrong.
func fillAll(doc string, want map[string]string) (string, []error) {
	var errs []error
	for _, mark := range slices.Sorted(maps.Keys(want)) {
		next, differs, err := fill(doc, mark, want[mark])
		switch {
		case err != nil:
			errs = append(errs, err)
		case differs:
			errs = append(errs, fmt.Errorf("the block %q of docs/flow.md differs from the code; write it with: %s", mark, updateCommand))
		}
		doc = next
	}
	return doc, errs
}

// sectionOf returns the last heading before the marks of mark.
func sectionOf(doc, mark string) string {
	begin, _ := marks(mark)
	before, _, _ := strings.Cut(doc, begin)
	heading, fenced := "", false
	for _, line := range strings.Split(before, "\n") {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		} else if !fenced && strings.HasPrefix(line, "#") {
			heading = line
		}
	}
	return heading
}

// TestFlowDocDiagrams holds the diagrams of docs/flow.md to the descriptions of
// the flows; with -update it writes them.
func TestFlowDocDiagrams(t *testing.T) {
	const path = "../../docs/flow.md"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{legendMark: flow.DiagramLegend()}
	for _, d := range diagrams {
		want[d.mark] = latestDiagram(t, flow.Builtin(), d.flow)
	}
	doc, errs := fillAll(string(data), want)
	for _, d := range diagrams {
		if got := sectionOf(doc, d.mark); got != d.heading {
			t.Errorf("the diagram %q stands under %q, not %q", d.mark, got, d.heading)
		}
	}
	if *updateDiagrams {
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		// What was stale is written now; missing marks remain to be added.
		for mark, block := range want {
			if _, _, err := fill(doc, mark, block); err != nil {
				t.Error(err)
			}
		}
		return
	}
	for _, err := range errs {
		t.Error(err)
	}
	for _, name := range []string{"docs/flow.md", "docs/agents-md-refs/documents.md"} {
		text, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(text), updateCommand) {
			t.Errorf("%s does not name %q", name, updateCommand)
		}
	}
}

func TestStaleDiagramFailsAndNamesTheCommand(t *testing.T) {
	want := map[string]string{"draft": latestDiagram(t, flow.Builtin(), "draft")}
	begin, end := marks("draft")
	current := "a\n" + begin + want["draft"] + end + "b\n"
	if _, errs := fillAll(current, want); len(errs) != 0 {
		t.Fatalf("a current block: %v", errs)
	}
	stale := strings.Replace(current, "the item is accepted", "something else", 1)
	written, errs := fillAll(stale, want)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), updateCommand) {
		t.Errorf("a stale block: %v", errs)
	}
	if written != current {
		t.Errorf("written:\n%s", written)
	}
	for name, doc := range map[string]string{"no marks": "a\n", "swapped": end + begin, "twice": current + current} {
		if _, errs := fillAll(doc, want); len(errs) != 1 {
			t.Errorf("%s: %v", name, errs)
		}
	}
}

// withoutDiagram returns the flows of a registry that have no diagram and no
// reason for that.
func withoutDiagram(t *testing.T, r *flow.Registry, reasons map[string]string) []string {
	t.Helper()
	drawn := map[string]bool{}
	names := map[string]bool{}
	for _, d := range diagrams {
		drawn[latestDiagram(t, flow.Builtin(), d.flow)] = true
		names[d.flow] = true
	}
	var missing []string
	for _, f := range r.All() {
		name := f.Name()
		if names[name] || reasons[name] != "" || slices.Contains(missing, name) {
			continue
		}
		latest, _ := r.Latest(name)
		if _, ok := latest.(flow.Describer); ok && drawn[latestDiagram(t, r, name)] {
			continue
		}
		missing = append(missing, name)
	}
	return missing
}

type renamed struct{ flow.Draft }

func (renamed) Name() string { return "added" }

func (renamed) Describe() flow.Description {
	d := flow.Draft{}.Describe()
	d.Transitions[0].Cause = "another cause"
	return d
}

func TestEveryFlowHasADiagram(t *testing.T) {
	if missing := withoutDiagram(t, flow.Builtin(), undiagrammed); len(missing) != 0 {
		t.Errorf("no diagram for %v: add them to diagrams, or to undiagrammed with a reason", missing)
	}
	r, err := flow.NewRegistry(flow.Draft{}, renamed{})
	if err != nil {
		t.Fatal(err)
	}
	if got := withoutDiagram(t, r, nil); !slices.Equal(got, []string{"added"}) {
		t.Errorf("an added flow: %v", got)
	}
	if got := withoutDiagram(t, r, map[string]string{"added": "a reason"}); len(got) != 0 {
		t.Errorf("an added flow with a reason: %v", got)
	}
	if got := withoutDiagram(t, r, map[string]string{"added": ""}); !slices.Equal(got, []string{"added"}) {
		t.Errorf("an added flow with an empty reason: %v", got)
	}
}

func TestDiagram(t *testing.T) {
	got := flow.Diagram(flow.Description{
		Steps: []flow.Step{
			{Name: "new", Kind: flow.StepKindStart},
			{Name: "work", Kind: flow.StepKindSession, Role: "r"},
			{Name: "ask", Kind: flow.StepKindPerson},
			{Name: "done", Kind: flow.StepKindEnd},
			{Name: "lost", Kind: flow.StepKindEnd},
		},
		Transitions: []flow.Transition{
			{From: "new", To: "work", Cause: "asked; twice: yes"},
			{From: "work", To: "done", Cause: "ready"},
			{From: "work", To: "lost", Cause: "a|b", Disturbance: true},
			{From: flow.AnyStep, To: "ask", Cause: "stuck", Disturbance: true},
		},
	})
	want := "```mermaid\nstateDiagram-v2\n" +
		"  state \"new\" as new\n  state \"work (session)\" as work\n  state \"done (end)\" as done\n" +
		"  [*] --> new\n  new --> work: asked, twice, yes\n  work --> done: ready\n  done --> [*]\n```\n\n" +
		"| Disturbance from | To | Cause |\n| :-- | :-- | :-- |\n" +
		"| `work` (session) | `lost` (end) | a\\|b |\n| every step | `ask` (person) | stuck |\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if calm := flow.Diagram(flow.Description{}); strings.Contains(calm, "|") {
		t.Errorf("a table without a disturbance:\n%s", calm)
	}
}
