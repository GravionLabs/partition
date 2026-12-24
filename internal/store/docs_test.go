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
// the tables the migrations create. River's jobs are not of these migrations.
func TestStoreDocListsTheTables(t *testing.T) {
	create := regexp.MustCompile(`CREATE TABLE (?:IF NOT EXISTS )?([a-z_]+)`)
	var want []string
	add := func(data []byte) {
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
}
