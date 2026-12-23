package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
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
			if _, err := tx.Exec(ctx, `INSERT INTO partition_migrations (version) VALUES ($1)`, f.version); err != nil {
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
	// Unknown are those the database has and this version has not: a newer
	// version migrated it.
	Unknown []string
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
		{"river", "river_migration", `SELECT version::int FROM river_migration WHERE line = 'main' ORDER BY 1`, river},
		{"store", "partition_migrations", `SELECT version FROM partition_migrations ORDER BY 1`, own},
	} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, set.table).Scan(&exists); err != nil {
			return out, fmt.Errorf("store: migrations: %w", err)
		}
		var applied []int
		if exists {
			rows, err := pool.Query(ctx, set.query)
			if err == nil {
				applied, err = pgx.CollectRows(rows, pgx.RowTo[int])
			}
			if err != nil {
				return out, fmt.Errorf("store: migrations: %w", err)
			}
		}
		for _, v := range set.versions {
			if !slices.Contains(applied, v) {
				out.Missing = append(out.Missing, set.name+" "+strconv.Itoa(v))
			}
		}
		for _, v := range applied {
			if !slices.Contains(set.versions, v) {
				out.Unknown = append(out.Unknown, set.name+" "+strconv.Itoa(v))
			}
		}
	}
	return out, nil
}

type migration struct {
	version int
	name    string
	sql     string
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
		out = append(out, migration{version: version, name: e.Name(), sql: string(body)})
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
