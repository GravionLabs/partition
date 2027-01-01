package store

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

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
	p, err := pending(ctx, pool, fsys, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Unknown) != 0 || !slices.Contains(p.Missing, "river 1") || !slices.Contains(p.Missing, "store 2") {
		t.Errorf("an empty database: %+v", p)
	}
	if _, err := migrate(ctx, pool, fsys); err != nil {
		t.Fatal(err)
	}
	if p, err := pending(ctx, pool, fsys, "1.0.0"); err != nil || len(p.Missing)+len(p.Unknown) != 0 {
		t.Errorf("a migrated database: %+v, %v", p, err)
	}
	for _, tc := range []struct {
		files []string
		want  Pending
	}{
		{[]string{"0001_a.sql", "0002_b.sql", "0003_c.sql"}, Pending{Missing: []string{"store 3"}}},
		{[]string{"0001_a.sql"}, Pending{Unknown: []string{"store 2"}}},
	} {
		if p, err := pending(ctx, pool, migrationsNamed(tc.files...), "1.0.0"); err != nil || !reflect.DeepEqual(p, tc.want) {
			t.Errorf("%v: %+v, %v; want %+v", tc.files, p, err, tc.want)
		}
	}
}

// TestMigrationsSayWhetherTheyAreCompatible needs no database: CI turns red
// when a new migration lacks the line.
func TestMigrationsSayWhetherTheyAreCompatible(t *testing.T) {
	// The embedded ones: migrationFiles refuses one without the line.
	if _, err := migrationFiles(migrations); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]struct {
		ok   bool
		from string
	}{
		"-- compatible: yes, from 0.2.0":     {true, "0.2.0"},
		"-- compatible: no, drops a column":  {true, ""},
		"-- compatible: yes":                 {},
		"-- compatible: yes, from 0.2":       {},
		"-- compatible: yes, from dev":       {},
		"-- compatible: no":                  {},
		"-- compatible: no, ":                {},
		"-- compatible: maybe":               {},
		"-- adds a column":                   {},
		"ALTER TABLE t ADD c int;":           {},
		"-- x\n-- compatible: no, too late.": {},
	} {
		fsys := markedUpTo(lastUnmarked + 1)
		fsys[fmt.Sprintf("migrations/%d_x.sql", lastUnmarked+1)].Data = []byte(line + "\nSELECT 1;")
		files, err := migrationFiles(fsys)
		if (err == nil) != want.ok {
			t.Errorf("%q: %v", line, err)
		} else if err == nil && files[lastUnmarked].compatibleFrom != want.from {
			t.Errorf("%q: compatible from %q", line, files[lastUnmarked].compatibleFrom)
		}
	}
}

// markedUpTo has the migrations 1 to n; those after lastUnmarked are marked
// compatible.
func markedUpTo(n int) fstest.MapFS {
	fsys := fstest.MapFS{}
	for v := 1; v <= n; v++ {
		sql := fmt.Sprintf("CREATE TABLE t_%d ();", v)
		if v > lastUnmarked {
			sql = "-- compatible: yes, from 1.0.0\n" + sql
		}
		fsys[fmt.Sprintf("migrations/%d_x.sql", v)] = &fstest.MapFile{Data: []byte(sql)}
	}
	return fsys
}

func TestMigrateStoresWhetherAMigrationIsCompatible(t *testing.T) {
	e := newEnv(t)
	var compatible []int
	rows, err := e.pool.Query(e.ctx, `SELECT version FROM partition_migrations WHERE compatible_from IS NOT NULL ORDER BY 1`)
	if err == nil {
		compatible, err = pgx.CollectRows(rows, pgx.RowTo[int])
	}
	if err != nil || !slices.Equal(compatible, []int{12, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33}) {
		t.Fatalf("compatible %v, %v", compatible, err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO partition_migrations (version, compatible_from) VALUES (998, '1.0.0'), (999, NULL)`); err != nil {
		t.Fatal(err)
	}
	p, err := PendingMigrations(e.ctx, e.pool, "1.0.0")
	want := Pending{Unknown: []string{"store 999"}, Compatible: []string{"store 998"}}
	if err != nil || !reflect.DeepEqual(p, want) {
		t.Errorf("%+v, %v; want %+v", p, err, want)
	}
}

// A version does not run on a removal that only a later release than itself is
// ready for, also when the release between is skipped.
func TestPendingMigrationsAfterASkippedRelease(t *testing.T) {
	e := newEnv(t)
	n := len(mustMigrationFiles(t))
	fsys := markedUpTo(n + 2)
	// Release 1.1.0 adds what replaces a column, release 1.2.0 drops it.
	fsys[fmt.Sprintf("migrations/%d_x.sql", n+2)].Data = []byte("-- compatible: yes, from 1.1.0\nSELECT 1;")
	if _, err := migrate(e.ctx, e.pool, fsys); err != nil {
		t.Fatal(err)
	}
	added, dropped := fmt.Sprintf("store %d", n+1), fmt.Sprintf("store %d", n+2)
	for _, tc := range []struct {
		version string
		// has is the number of migrations of that version.
		has  int
		want Pending
	}{
		{"1.0.0", n, Pending{Compatible: []string{added}, Unknown: []string{dropped}}},
		{"1.1.0", n + 1, Pending{Compatible: []string{dropped}}},
		// A release without a migration counts as its own.
		{"1.0.9", n + 1, Pending{Unknown: []string{dropped}}},
		{"1.1.0-rc.1", n + 1, Pending{Unknown: []string{dropped}}},
		{"1.10.0", n + 1, Pending{Compatible: []string{dropped}}},
		{"dev", n + 1, Pending{Unknown: []string{dropped}}},
	} {
		p, err := pending(e.ctx, e.pool, markedUpTo(tc.has), tc.version)
		if err != nil || !reflect.DeepEqual(p, tc.want) {
			t.Errorf("%s: %+v, %v; want %+v", tc.version, p, err, tc.want)
		}
	}
}

// A migration of release/next keeps its number: a database that applied 0021
// there as expiry_runs gets the tables of the wait reasons on top.
func TestMigrateAddsTheWaitTablesAfterTheExpiryRuns(t *testing.T) {
	url := storetest.NewDatabase(t)
	ctx := context.Background()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	before := fstest.MapFS{}
	names := []string{"0021_expiry_runs.sql"}
	for _, f := range mustMigrationFiles(t)[:20] {
		names = append(names, f.name)
	}
	for _, name := range names {
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		before["migrations/"+name] = &fstest.MapFile{Data: body}
	}
	if _, err := migrate(ctx, pool, before); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var there bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('wait_judged') IS NOT NULL AND to_regclass('wait_gaps') IS NOT NULL`).Scan(&there); err != nil || !there {
		t.Errorf("the tables of the wait reasons are there: %v, %v", there, err)
	}
}

func mustMigrationFiles(t *testing.T) []migration {
	t.Helper()
	files, err := migrationFiles(migrations)
	if err != nil {
		t.Fatal(err)
	}
	return files
}
