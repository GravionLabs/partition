package dispatcher

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// leaves lists the fields of f as docs/read.md writes them: a dot names a field
// of an object.
func leaves(f fields, prefix string) []string {
	var out []string
	for name, below := range f {
		if below == nil {
			out = append(out, prefix+name)
			continue
		}
		out = append(out, leaves(below, prefix+name+".")...)
	}
	slices.Sort(out)
	return out
}

var quoted = regexp.MustCompile("`([^`]+)`")

func names(text string) []string {
	var out []string
	for _, m := range quoted.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// TestReadDocListsTheFieldsOfTheStream holds the tables of the fields of a
// stream event in docs/read.md to what the dispatcher sends.
func TestReadDocListsTheFieldsOfTheStream(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(data), "\n## Data of an event\n")
	if !ok {
		t.Fatal("docs/read.md has no section Data of an event")
	}
	section, _, _ = strings.Cut(section, "\n## ")

	var tables []map[string][]string
	var session []string
	in := false
	for _, line := range strings.Split(section, "\n") {
		if rest, ok := strings.CutPrefix(line, "A session event,"); ok {
			_, list, _ := strings.Cut(rest, " has ")
			session = names(list)
		}
		if strings.HasPrefix(line, "| Type |") {
			tables, in = append(tables, map[string][]string{}), true
			continue
		}
		if !strings.HasPrefix(line, "|") {
			in = false
			continue
		}
		cells := strings.Split(line, "|")
		if !in || len(cells) < 4 || !strings.Contains(cells[1], "`") {
			continue
		}
		// A remark after a semicolon names no further field.
		list, _, _ := strings.Cut(cells[2], ";")
		for _, typ := range names(cells[1]) {
			if _, twice := tables[len(tables)-1][typ]; twice {
				t.Errorf("%s is in two rows", typ)
			}
			got := names(list)
			slices.Sort(got)
			tables[len(tables)-1][typ] = got
		}
	}
	if len(tables) != 2 {
		t.Fatalf("%d tables in the section, want one for the dispatcher and one for github", len(tables))
	}

	want := map[string][]string{}
	for typ, f := range dispatcherFields {
		want[typ] = leaves(f, "")
	}
	for _, typ := range slices.Sorted(maps.Keys(want)) {
		if !slices.Equal(tables[0][typ], want[typ]) {
			t.Errorf("%s: docs/read.md has %v, the dispatcher sends %v", typ, tables[0][typ], want[typ])
		}
	}
	for typ := range tables[0] {
		if _, ok := want[typ]; !ok {
			t.Errorf("docs/read.md names %s, which has no fields", typ)
		}
	}

	for typ, got := range tables[1] {
		if w := leaves(fieldsOf(events.SourceGitHub, typ), ""); !slices.Equal(got, w) {
			t.Errorf("%s of github: docs/read.md has %v, the dispatcher sends %v", typ, got, w)
		}
	}
	for _, typ := range []string{
		"item.accepted", "item.withdrawn", "pull_request.opened", "pull_request.head_changed",
		"pull_request.merged", "pull_request.closed", "checks.completed",
	} {
		if _, ok := tables[1][typ]; !ok {
			t.Errorf("docs/read.md names no fields of %s of github", typ)
		}
	}

	// The list ends with the job and lease of every session event, which the
	// dispatcher adds to the payload.
	w := append(leaves(fieldsOf("worker:"+store.SourceDispatcher, ""), ""), "job", "lease")
	slices.Sort(w)
	slices.Sort(session)
	if !slices.Equal(session, w) {
		t.Errorf("session events: docs/read.md has %v, the dispatcher sends %v", session, w)
	}
}
