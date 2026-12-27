package github

// The example and the lines of docs/issues.md, read by the code that reads
// issues.

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

var spans = regexp.MustCompile("`([^`]+)`")

func issuesSection(t *testing.T, heading string) string {
	t.Helper()
	page, err := os.ReadFile("../../docs/issues.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(page), "\n## "+heading+"\n")
	if !found {
		t.Fatalf("docs/issues.md has no section %q", heading)
	}
	// The body of the example has headings of its own.
	fenced := false
	var out strings.Builder
	for line := range strings.Lines(section) {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "## ") {
			break
		}
		out.WriteString(line)
	}
	return out.String()
}

// rows returns the cells of the table rows of a text by their first cell.
func rows(text string) map[string][]string {
	out := map[string][]string{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		out[strings.Trim(cells[0], "`")] = cells[1:]
	}
	return out
}

func spansOf(text string) []string {
	var out []string
	for _, m := range spans.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestTheLinesOfTheIssuePageAreReadAsItSays(t *testing.T) {
	table := rows(issuesSection(t, "Lines"))
	// example is the code span of the column Example.
	example := func(name string) string {
		cells := table[name]
		if len(cells) != 3 || len(spansOf(cells[1])) != 1 {
			t.Fatalf("no example of %q: %q", name, cells)
		}
		return spansOf(cells[1])[0]
	}
	if got := parseTouches(example("Touches:")); !slices.Equal(got, []string{"internal/export/", "docs/export.md"}) {
		t.Errorf("Touches: %q", got)
	}
	if got := parseRequires(example("Requires:")); len(got) != 1 || got[0].repo != "acme/tables" || got[0].milestone != "M2" {
		t.Errorf("Requires: %+v", got)
	}
	for _, form := range spansOf(table["Requires:"][0]) {
		filled := strings.NewReplacer("<owner>", "acme", "<repo>", "tables", "<nnn>", "013", "<n>", "7").Replace(form)
		if len(parseRequires(filled)) != 1 {
			t.Errorf("the form %q is not read", form)
		}
	}
	if got := parseCausedBy(example("Caused by:")); !slices.Equal(got, []int{41}) {
		t.Errorf("Caused by: %v", got)
	}
	// The forms of Level: and Size: that the page names are read.
	for name, line := range map[string]*regexp.Regexp{"Level:": levelLine, "Size:": sizeLine} {
		forms := spansOf(table[name][0])
		values := append(forms[1:], strings.TrimPrefix(forms[0], name+" "))
		if len(values) != 3 {
			t.Errorf("%s the page names %q", name, values)
		}
		for _, v := range values {
			if !line.MatchString(name + " " + v) {
				t.Errorf("%s %q is not read", name, v)
			}
		}
		if !line.MatchString(example(name)) {
			t.Errorf("%s %q is not read", name, example(name))
		}
	}
	tiers := spansOf(table["Tier:"][0])
	for _, v := range append(tiers[1:], strings.TrimPrefix(tiers[0], "Tier: ")) {
		if got := parseTier("Tier: " + v); got != v {
			t.Errorf("Tier: %q is read as %q", v, got)
		}
	}
	if got := parseTier(example("Tier:")); len(tiers) != 3 || got != "fast" {
		t.Errorf("Tier: %q, the page names %q", got, tiers)
	}
	title := example("Title")
	if !(issue{Title: title}).isKind("pbi") {
		t.Errorf("Title: %q is no PBI", title)
	}
	if m := closes.FindStringSubmatch(example("Closing keyword")); m == nil || m[1] != "7" {
		t.Errorf("Closing keyword: %q", m)
	}
	words := spansOf(table["Closing keyword"][0])
	words = words[:len(words)-1] // the last one is #<n>
	if len(words) != 9 {
		t.Errorf("closing keywords: %q", words)
	}
	for _, word := range words {
		for _, text := range []string{word + " #7", word + ": #7"} {
			if !closes.MatchString(text) {
				t.Errorf("%q delivers nothing", text)
			}
		}
	}
	if m := branchOf.FindStringSubmatch(example("Branch name")); m == nil || m[1] != "7" {
		t.Errorf("Branch name: %q", m)
	}
}

func TestTheExampleOfTheIssuePageIsReadAsItSays(t *testing.T) {
	section := issuesSection(t, "An example")
	line := func(prefix string) []string {
		_, rest, found := strings.Cut(section, "\n"+prefix+": ")
		if !found {
			t.Fatalf("the example has no line %q", prefix)
		}
		rest, _, _ = strings.Cut(rest, "\n")
		return spansOf(rest)
	}
	title, labels := line("Title")[0], line("Labels")
	_, body, found := strings.Cut(section, "```markdown\n")
	body, _, closed := strings.Cut(body, "```\n")
	if !found || !closed {
		t.Fatal("the example has no body")
	}
	if got := MissingParts(body); len(got) != 0 {
		t.Errorf("the example lacks %q", got)
	}
	read := rows(section)
	value := func(name string) []string {
		if len(read[name]) != 1 {
			t.Fatalf("no row %q", name)
		}
		return spansOf(read[name][0])
	}

	observe := func(milestone string) []events.Item {
		f := newFake(t)
		f.ready(body)
		issue := issueJSON(7, "open", body, labels...)
		issue["title"] = title
		f.set("/issues/7", issue)
		f.set("/issues?state=open&labels=ready&per_page=100", []m{issue})
		f.pulls()
		data, err := json.Marshal([]m{{"title": "M2 Tables", "state": milestone}})
		if err != nil {
			t.Fatal(err)
		}
		f.bodies["/repos/acme/tables/milestones?state=all&per_page=100"] = string(data)
		s, log := newSource(t, f)
		reconcile(t, s)
		var out []events.Item
		for _, ev := range log.events {
			if ev.Type != events.ItemAccepted {
				continue
			}
			var item events.Item
			if err := json.Unmarshal(ev.Payload, &item); err != nil {
				t.Fatal(err)
			}
			out = append(out, item)
		}
		return out
	}
	if got := parseTier(body); !slices.Equal(value("Tier of the sessions that write code"), []string{got}) {
		t.Errorf("Tier: %q", got)
	}
	if got := observe("open"); len(got) != 0 {
		t.Errorf("accepted while %v is open: %+v", value("Waits for"), got)
	}
	items := observe("closed")
	if len(items) != 1 {
		t.Fatalf("accepted %d times", len(items))
	}
	item := items[0]
	if want := value("Tags of the sessions"); !slices.Equal(item.RequiredTags, want) {
		t.Errorf("tags %q, the page says %q", item.RequiredTags, want)
	}
	if want := value("Files it plans to change"); !slices.Equal(item.Paths, want) {
		t.Errorf("paths %q, the page says %q", item.Paths, want)
	}
	if want := value("Route"); !slices.Contains(item.Labels, want[0]) {
		t.Errorf("labels %q lack that of the route %q", item.Labels, want)
	}
	if got, want := parseRequires(body), value("Waits for"); len(got) != 1 || got[0].milestone != want[0] || got[0].repo != want[1] {
		t.Errorf("requires %+v, the page says %q", got, want)
	}
	causes := parseCausedBy(body)
	if want := value("Cause of the fault"); len(causes) != 1 || want[0] != "#41" || causes[0] != 41 || !slices.Contains(labels, bugLabel) {
		t.Errorf("causes %v of %q, the page says %q", causes, labels, want)
	}
}
