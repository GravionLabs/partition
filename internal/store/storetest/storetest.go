// Package storetest gives each test a database of its own on the Postgres
// server of PARTITION_TEST_DATABASE_URL, and skips the test without one. A
// migrated database is a copy of a template that is migrated once per test
// binary; a package that asks for one calls Run in its TestMain, which also
// bounds how many tests run beside each other.
package storetest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Together is how many tests of a package run beside each other when -parallel
// is not given. A test waits for Postgres much of its time, so this is more
// than the processors of a small machine; on a large one it keeps the packages
// of a run below the 100 connections a Postgres takes by default.
const Together = 8

// EnvURL names the variable that points the tests at a Postgres server.
const EnvURL = "PARTITION_TEST_DATABASE_URL"

// template is the migrated database of this test binary.
var template struct {
	sync.Mutex
	run  bool   // Run drops the template at the end
	name string // empty until there is a database to drop
	done bool   // name is migrated, or err says why not
	err  error
}

// Run runs the tests of a package, drops the template they made and returns the
// code to exit with. A run that is aborted leaves its template; no later run
// uses it, as each names its own.
func Run(m interface{ Run() int }) int {
	if err := limitParallel(); err != nil {
		fmt.Fprintf(os.Stderr, "storetest: %v\n", err)
		return 1
	}
	template.Lock()
	template.run = true
	template.Unlock()
	code := m.Run()
	template.Lock()
	defer template.Unlock()
	if template.name != "" {
		if err := drop(os.Getenv(EnvURL), template.name); err != nil {
			fmt.Fprintf(os.Stderr, "storetest: drop %s: %v\n", template.name, err)
			code = max(code, 1)
		}
	}
	return code
}

// limitParallel sets -parallel to Together, unless the command line has it.
func limitParallel() error {
	const name = "test.parallel"
	if !flag.Parsed() {
		flag.Parse()
	}
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	if given {
		return nil
	}
	return flag.Set(name, strconv.Itoa(Together))
}

// NewDatabase creates an empty database, drops it when the test ends and
// returns its URL. Without PARTITION_TEST_DATABASE_URL the test is skipped.
func NewDatabase(t testing.TB) string {
	t.Helper()
	raw, u := server(t)
	return database(t, raw, u, "")
}

// NewMigratedDatabase is NewDatabase with a copy of the template, which the
// first call of the test binary migrates with migrate (store.Migrate).
func NewMigratedDatabase(t testing.TB, migrate func(context.Context, *pgxpool.Pool) ([]int, error)) string {
	t.Helper()
	raw, u := server(t)
	name, err := migrated(raw, *u, migrate)
	if err != nil {
		t.Fatalf("migrated template: %v", err)
	}
	return database(t, raw, u, name)
}

// Copy creates a copy of the database of a test as it is now, as a backup that
// is restored, drops it when the test ends and returns its URL. Nobody may be
// connected to the database at url.
func Copy(t testing.TB, url string) string {
	t.Helper()
	raw, u := server(t)
	from, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal("the database to copy is not a URL")
	}
	return database(t, raw, u, from.Database)
}

// server returns the URL of the test server, or skips the test.
func server(t testing.TB) (string, *url.URL) {
	t.Helper()
	raw := os.Getenv(EnvURL)
	if raw == "" {
		t.Skip(EnvURL + " is not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		// The error of url.Parse repeats the URL with its password.
		t.Fatal(EnvURL + " is not a URL")
	}
	return raw, u
}

// database creates a database of the test, empty or a copy of from.
func database(t testing.TB, raw string, u *url.URL, from string) string {
	t.Helper()
	name, err := newName("partition_t_")
	if err != nil {
		t.Fatal(err)
	}
	statement := "CREATE DATABASE " + name
	if from != "" {
		statement += " TEMPLATE " + from
	}
	if err := admin(raw, statement); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		if err := drop(raw, name); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})
	u.Path = "/" + name
	return u.String()
}

// migrated returns the name of the template and makes it at the first call.
func migrated(raw string, u url.URL, migrate func(context.Context, *pgxpool.Pool) ([]int, error)) (string, error) {
	template.Lock()
	defer template.Unlock()
	if !template.run {
		return "", errors.New("TestMain of the package must call storetest.Run")
	}
	if !template.done {
		template.done, template.err = true, makeTemplate(raw, u, migrate)
	}
	return template.name, template.err
}

// makeTemplate creates and migrates the template; template is locked.
func makeTemplate(raw string, u url.URL, migrate func(context.Context, *pgxpool.Pool) ([]int, error)) error {
	name, err := newName("partition_tpl_")
	if err != nil {
		return err
	}
	if err := admin(raw, "CREATE DATABASE "+name); err != nil {
		return err
	}
	template.name = name
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		return err
	}
	_, err = migrate(ctx, pool)
	// Postgres copies a database only while nobody is connected to it.
	pool.Close()
	if err != nil {
		return err
	}
	return admin(raw, "ALTER DATABASE "+name+" ALLOW_CONNECTIONS false")
}

func newName(prefix string) (string, error) {
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(suffix), nil
}

func drop(raw, name string) error { return admin(raw, "DROP DATABASE "+name+" WITH (FORCE)") }

// admin runs one statement on the test server.
func admin(raw, statement string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, raw)
	if err != nil {
		return fmt.Errorf("connect to the test server: %w", err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, statement)
	return err
}
