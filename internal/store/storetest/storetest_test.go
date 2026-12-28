package storetest

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMain(m *testing.M) { os.Exit(Run(m)) }

// migrations counts the migrations of this test binary.
var migrations int

func countingMigrate(ctx context.Context, pool *pgxpool.Pool) ([]int, error) {
	migrations++
	return store.Migrate(ctx, pool)
}

func connect(t *testing.T, url string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func TestEachTestGetsItsOwnCopyOfOneTemplate(t *testing.T) {
	ctx := context.Background()
	first := connect(t, NewMigratedDatabase(t, countingMigrate))
	if _, err := first.Exec(ctx, `INSERT INTO partition_migrations (version) VALUES (999)`); err != nil {
		t.Fatal(err)
	}
	second := connect(t, NewMigratedDatabase(t, countingMigrate))
	for name, c := range map[string]struct {
		conn *pgx.Conn
		want int
	}{"the written one": {first, 1}, "the other one": {second, 0}} {
		var written, migrated int
		if err := c.conn.QueryRow(ctx, `SELECT count(*) FILTER (WHERE version = 999), count(*) FILTER (WHERE version = 1)
			FROM partition_migrations`).Scan(&written, &migrated); err != nil {
			t.Fatal(err)
		}
		if written != c.want || migrated != 1 {
			t.Errorf("%s: %d rows written, %d of migration 1; want %d and 1", name, written, migrated, c.want)
		}
	}
	if migrations != 1 {
		t.Errorf("migrated %d times, want once", migrations)
	}
}

func TestAsManyTestsRunBesideEachOtherAsSaid(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"nothing is said", nil, "parallel=8"},
		{"the command line says it", []string{"-test.parallel=3"}, "parallel=3"},
	} {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestParallelOfThisRun$"}, c.args...)...)
		cmd.Env = append(os.Environ(), childEnv+"=parallel")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, out)
		}
		if !strings.Contains(string(out), c.want+"\n") {
			t.Errorf("%s: no %s in\n%s", c.name, c.want, out)
		}
	}
}

func TestParallelOfThisRun(t *testing.T) {
	if os.Getenv(childEnv) != "parallel" {
		t.Skip("run by TestAsManyTestsRunBesideEachOtherAsSaid")
	}
	fmt.Printf("parallel=%s\n", flag.Lookup("test.parallel").Value)
}

// childEnv makes TestChild a test binary of its own that ends as it says.
const childEnv = "PARTITION_STORETEST_CHILD"

func TestChild(t *testing.T) {
	end := os.Getenv(childEnv)
	if end == "" {
		t.Skip("run by TestTemplateOfAnotherRun")
	}
	migrate := countingMigrate
	if end == "broken" {
		migrate = func(context.Context, *pgxpool.Pool) ([]int, error) {
			fmt.Printf("template=%s\n", template.name)
			return nil, errors.New("a broken migration")
		}
	}
	NewMigratedDatabase(t, migrate)
	fmt.Printf("template=%s\nmigrations=%d\n", template.name, migrations)
	switch end {
	case "fail":
		t.Error("a failing test")
	case "abort":
		os.Exit(3)
	}
}

func TestTemplateOfAnotherRun(t *testing.T) {
	ctx := context.Background()
	raw, _ := server(t)
	conn := connect(t, raw)
	exists := func(name string) (found bool) {
		t.Helper()
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&found); err != nil {
			t.Fatal(err)
		}
		return found
	}
	// The template of this run is there while the others run.
	NewMigratedDatabase(t, countingMigrate)
	names := map[string]bool{template.name: true}
	child := func(end string, wantFailure bool) string {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestChild$")
		cmd.Env = append(os.Environ(), childEnv+"="+end)
		out, err := cmd.CombinedOutput()
		if (err != nil) != wantFailure {
			t.Fatalf("%s: %v\n%s", end, err, out)
		}
		found := regexp.MustCompile(`template=(partition_tpl_[0-9a-f]+)`).FindSubmatch(out)
		if found == nil {
			t.Fatalf("%s: no template\n%s", end, out)
		}
		name := string(found[1])
		if names[name] {
			t.Errorf("%s: the template %s is of another run", end, name)
		}
		names[name] = true
		if end != "broken" && !regexp.MustCompile(`migrations=1\b`).Match(out) {
			t.Errorf("%s: not migrated in this run\n%s", end, out)
		}
		return name
	}

	aborted := child("abort", true)
	if !exists(aborted) {
		t.Fatalf("an aborted run left no %s", aborted)
	}
	t.Cleanup(func() {
		if err := drop(raw, aborted); err != nil {
			t.Error(err)
		}
	})
	for _, c := range []struct {
		end   string
		fails bool
	}{{"pass", false}, {"fail", true}, {"broken", true}} {
		if name := child(c.end, c.fails); exists(name) {
			t.Errorf("%s: the template %s is left", c.end, name)
		}
	}
	if !exists(template.name) {
		t.Error("another run dropped the template of this one")
	}
}
