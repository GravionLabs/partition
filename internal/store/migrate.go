package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrateLock is the key of the advisory lock that serializes migrators.
const migrateLock = 0x7061727469 // "parti"

// lastUnmarked is the number of the last migration from before a migration said
// whether the version before still runs on it. Each later one says so in its
// first line.
const lastUnmarked = 11

// compatibleLine is that first line.
var compatibleLine = regexp.MustCompile(`^-- compatible: (yes|no, \S.*)$`)

// Migrate applies River's migrations and then the store's own, all in one
// transaction. It returns the versions of the store's migrations it applied.
// Migrations whose numbers collide or leave a gap are refused before the
// database is used.
func Migrate(ctx context.Context, pool *pgxpool.Pool) ([]int, error) {
	return migrate(ctx, pool, migrations)
}

// migrate is Migrate with the migrations in the directory "migrations" of
// fsys.
func migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) ([]int, error) {
	files, err := migrationFiles(fsys)
	if err != nil {
		return nil, fmt.Errorf("store: migrate: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var applied []int
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrateLock); err != nil {
			return err
		}
		migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
		if err != nil {
			return err
		}
		if _, err := migrator.MigrateTx(ctx, tx, rivermigrate.DirectionUp, nil); err != nil {
			return fmt.Errorf("river: %w", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS partition_migrations (
			version    integer PRIMARY KEY,
			applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		for _, f := range files {
			var done bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM partition_migrations WHERE version = $1)`, f.version).Scan(&done); err != nil {
				return err
			}
			if done {
				continue
			}
			if _, err := tx.Exec(ctx, f.sql); err != nil {
				return fmt.Errorf("migration %s: %w", f.name, err)
			}
			// Migration 12 adds the column, so it is there for a marked one.
			insert, args := `INSERT INTO partition_migrations (version) VALUES ($1)`, []any{f.version}
			if f.version > lastUnmarked {
				insert, args = `INSERT INTO partition_migrations (version, compatible) VALUES ($1, $2)`, []any{f.version, f.compatible}
			}
			if _, err := tx.Exec(ctx, insert, args...); err != nil {
				return err
			}
			applied = append(applied, f.version)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: migrate: %w", err)
	}
	return applied, nil
}

// Pending is how a database differs from the migrations of this version. Each
// entry names the set, "store" or "river", and the number, such as "store 12".
type Pending struct {
	// Missing are those this version has and the database has not.
	Missing []string
	// Unknown are those the database has and this version has not, and that are
	// not marked compatible: a newer version migrated it, and this one must
	// not run on it.
	Unknown []string
	// Compatible are those a newer version applied and marked compatible: this
	// version runs on them.
	Compatible []string
}

// PendingMigrations compares the database with the embedded migrations and
// River's. It only reads.
func PendingMigrations(ctx context.Context, pool *pgxpool.Pool) (Pending, error) {
	return pending(ctx, pool, migrations)
}

// pending is PendingMigrations with the migrations of fsys.
func pending(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) (Pending, error) {
	ctx, cancel := context.WithTimeout(ctx, DefaultQueryTimeout)
	defer cancel()
	var out Pending
	files, err := migrationFiles(fsys)
	if err != nil {
		return out, fmt.Errorf("store: migrations: %w", err)
	}
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return out, fmt.Errorf("store: migrations: %w", err)
	}
	var river, own []int
	for _, m := range migrator.AllVersions() {
		river = append(river, m.Version)
	}
	for _, f := range files {
		own = append(own, f.version)
	}
	// River's own reading fails on a version it does not know.
	for _, set := range []struct {
		name, table, query string
		versions           []int
	}{
		// River's migrations carry no mark.
		{"river", "river_migration", `SELECT version::int, false FROM river_migration WHERE line = 'main' ORDER BY 1`, river},
		// Read through jsonb: a database from before migration 12 has no column.
		{"store", "partition_migrations", `SELECT version, COALESCE((to_jsonb(m)->>'compatible')::boolean, false)
			FROM partition_migrations m ORDER BY 1`, own},
	} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, set.table).Scan(&exists); err != nil {
			return out, fmt.Errorf("store: migrations: %w", err)
		}
		type record struct {
			Version    int
			Compatible bool
		}
		var applied []record
		if exists {
			rows, err := pool.Query(ctx, set.query)
			if err == nil {
				applied, err = pgx.CollectRows(rows, pgx.RowToStructByPos[record])
			}
			if err != nil {
				return out, fmt.Errorf("store: migrations: %w", err)
			}
		}
		for _, v := range set.versions {
			if !slices.ContainsFunc(applied, func(r record) bool { return r.Version == v }) {
				out.Missing = append(out.Missing, set.name+" "+strconv.Itoa(v))
			}
		}
		for _, r := range applied {
			name := set.name + " " + strconv.Itoa(r.Version)
			switch {
			case slices.Contains(set.versions, r.Version):
			case r.Compatible:
				out.Compatible = append(out.Compatible, name)
			default:
				out.Unknown = append(out.Unknown, name)
			}
		}
	}
	return out, nil
}

type migration struct {
	version int
	name    string
	sql     string
	// compatible says that the version before runs on the schema with it.
	compatible bool
}

// migrationFiles returns the migrations of fsys in order of their version,
// the number before the first underscore of the file name. The versions are
// 1, 2, 3 and so on: one that two files share or that no file has is an error.
func migrationFiles(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		prefix, _, ok := strings.Cut(e.Name(), "_")
		version, err := strconv.Atoi(prefix)
		if !ok || err != nil || version < 1 {
			return nil, fmt.Errorf("migration %s: the name does not start with a version", e.Name())
		}
		body, err := fs.ReadFile(fsys, "migrations/"+e.Name())
		if err != nil {
			return nil, err
		}
		m := migration{version: version, name: e.Name(), sql: string(body)}
		if version > lastUnmarked {
			first, _, _ := strings.Cut(m.sql, "\n")
			mark := compatibleLine.FindStringSubmatch(strings.TrimSuffix(first, "\r"))
			if mark == nil {
				return nil, fmt.Errorf("migration %s: the first line is not \"-- compatible: yes\" or \"-- compatible: no, <reason>\"", e.Name())
			}
			m.compatible = mark[1] == "yes"
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].version < out[j].version })
	last := migration{}
	for _, m := range out {
		switch {
		case m.version == last.version:
			return nil, fmt.Errorf("migrations %s and %s have the same number %d", last.name, m.name, m.version)
		case m.version != last.version+1:
			return nil, fmt.Errorf("migration %s: no migration has the number %d before it", m.name, last.version+1)
		}
		last = m
	}
	return out, nil
}
