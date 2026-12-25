package store

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestStoreDocListsTheTables compares the list of tables in docs/store.md with
// and the diagram beside it with the tables the migrations create, and the
// diagram's foreign keys with theirs. River's jobs are not of these migrations.
func TestStoreDocListsTheTables(t *testing.T) {
	create := regexp.MustCompile(`CREATE TABLE (?:IF NOT EXISTS )?([a-z_]+)`)
	// A table, or a reference of the one before it.
	keys := regexp.MustCompile(`CREATE TABLE (?:IF NOT EXISTS )?([a-z_]+)|REFERENCES ([a-z_]+)`)
	var want, wantKeys []string
	add := func(data []byte) {
		table := ""
		for _, m := range keys.FindAllStringSubmatch(string(data), -1) {
			if m[1] != "" {
				table = m[1]
			} else {
				wantKeys = append(wantKeys, m[2]+" "+table)
			}
		}
		for _, m := range create.FindAllStringSubmatch(string(data), -1) {
			want = append(want, m[1])
		}
	}
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := fs.ReadFile(migrations, "migrations/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		add(data)
	}
	// The table of the migrations themselves is created by the code.
	code, err := os.ReadFile("migrate.go")
	if err != nil {
		t.Fatal(err)
	}
	add(code)
	want = append(want, "river_job")

	doc, err := os.ReadFile("../../docs/store.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Tables\n")
	if !ok {
		t.Fatal("docs/store.md has no section Tables")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	var got []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\|").FindAllStringSubmatch(section, -1) {
		got = append(got, m[1])
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("docs/store.md lists %v, the migrations create %v", got, want)
	}

	_, diagram, ok := strings.Cut(section, "```mermaid\nerDiagram\n")
	if !ok {
		t.Fatal("docs/store.md has no diagram of the tables")
	}
	diagram, _, _ = strings.Cut(diagram, "```")
	var drawn, drawnKeys []string
	relation := regexp.MustCompile(`^([a-z_]+)(?: +[|o}{]{2}(--|\.\.)[|o}{]{2} +([a-z_]+) +: .+)?$`)
	for line := range strings.Lines(diagram) {
		m := relation.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			t.Errorf("docs/store.md: a line of the diagram is not read: %q", line)
			continue
		}
		drawn = append(drawn, m[1])
		if m[3] != "" {
			drawn = append(drawn, m[3])
		}
		if m[2] == "--" {
			drawnKeys = append(drawnKeys, m[1]+" "+m[3])
		}
	}
	slices.Sort(drawn)
	if drawn = slices.Compact(drawn); !slices.Equal(drawn, want) {
		t.Errorf("the diagram of docs/store.md draws %v, the migrations create %v", drawn, want)
	}
	slices.Sort(wantKeys)
	slices.Sort(drawnKeys)
	if !slices.Equal(drawnKeys, wantKeys) {
		t.Errorf("the diagram of docs/store.md draws the foreign keys %v, the migrations have %v", drawnKeys, wantKeys)
	}
}
