package store

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/GravionLabs/partition/internal/store/storetest"
)

// migrationsNamed is a file system with a migration of each name; each one
// creates a table of its own.
func migrationsNamed(names ...string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for _, name := range names {
		table := "t_" + strings.TrimSuffix(name, ".sql")
		fsys["migrations/"+name] = &fstest.MapFile{Data: []byte("CREATE TABLE " + table + " ();")}
	}
	return fsys
}

// TestEmbeddedMigrationsAreNumberedInOrder needs no database, so CI turns red
// when two merges give their migrations the same number.
func TestEmbeddedMigrationsAreNumberedInOrder(t *testing.T) {
	files, err := migrationFiles(migrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no embedded migrations")
	}
}

func TestMigrationFilesAreSortedByNumber(t *testing.T) {
	names := []string{"10_j.sql", "1_a.sql", "2_b.sql", "3_c.sql", "4_d.sql", "5_e.sql", "6_f.sql", "7_g.sql", "8_h.sql", "9_i.sql"}
	files, err := migrationFiles(migrationsNamed(names...))
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		if f.version != i+1 {
			t.Errorf("file %d is %s with version %d", i, f.name, f.version)
		}
	}
}

func TestMigrationFilesRefuseWrongNumbers(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		want  []string
	}{
		"same number":         {[]string{"0001_a.sql", "0002_b.sql", "0002_c.sql"}, []string{"0002_b.sql", "0002_c.sql", "same number 2"}},
		"same number, padded": {[]string{"1_a.sql", "0001_b.sql"}, []string{"0001_b.sql", "1_a.sql", "same number 1"}},
		"gap":                 {[]string{"0001_a.sql", "0003_c.sql"}, []string{"0003_c.sql", "the number 2"}},
		"no first number":     {[]string{"0002_b.sql"}, []string{"0002_b.sql", "the number 1"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := migrationFiles(migrationsNamed(tc.files...))
			if err == nil {
				t.Fatal("no error")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}

func TestMigrateRefusesWrongNumbersBeforeItWrites(t *testing.T) {
	url := storetest.NewDatabase(t)
	ctx := context.Background()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	applied, err := migrate(ctx, pool, migrationsNamed("0001_a.sql", "0001_b.sql"))
	if err == nil || !strings.Contains(err.Error(), "0001_a.sql and 0001_b.sql") || len(applied) != 0 {
		t.Fatalf("applied %v, %v; want an error that names both files", applied, err)
	}
	var tables int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Errorf("%d tables were created, want none", tables)
	}
}

func TestMigrateLeavesAMigratedDatabaseAsItIs(t *testing.T) {
	e := newEnv(t) // migrated before
	type record struct {
		version int
		at      time.Time
	}
	records := func() []record {
		rows, err := e.pool.Query(e.ctx, `SELECT version, applied_at FROM partition_migrations ORDER BY version`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []record
		for rows.Next() {
			var r record
			if err := rows.Scan(&r.version, &r.at); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := records()
	applied, err := Migrate(e.ctx, e.pool)
	if err != nil || len(applied) != 0 {
		t.Fatalf("applied %v, %v; want nothing", applied, err)
	}
	if after := records(); !reflect.DeepEqual(before, after) {
		t.Errorf("recorded migrations %v, want %v", after, before)
	}
}

func TestPendingMigrations(t *testing.T) {
	url := storetest.NewDatabase(t)
	ctx := context.Background()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	fsys := migrationsNamed("0001_a.sql", "0002_b.sql")
	p, err := pending(ctx, pool, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Unknown) != 0 || !slices.Contains(p.Missing, "river 1") || !slices.Contains(p.Missing, "store 2") {
		t.Errorf("an empty database: %+v", p)
	}
	if _, err := migrate(ctx, pool, fsys); err != nil {
		t.Fatal(err)
	}
	if p, err := pending(ctx, pool, fsys); err != nil || len(p.Missing)+len(p.Unknown) != 0 {
		t.Errorf("a migrated database: %+v, %v", p, err)
	}
	for _, tc := range []struct {
		files []string
		want  Pending
	}{
		{[]string{"0001_a.sql", "0002_b.sql", "0003_c.sql"}, Pending{Missing: []string{"store 3"}}},
		{[]string{"0001_a.sql"}, Pending{Unknown: []string{"store 2"}}},
	} {
		if p, err := pending(ctx, pool, migrationsNamed(tc.files...)); err != nil || !reflect.DeepEqual(p, tc.want) {
			t.Errorf("%v: %+v, %v; want %+v", tc.files, p, err, tc.want)
		}
	}
}
