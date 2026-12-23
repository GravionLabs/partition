package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// ran runs a command and requires its exit code and the texts of its output.
func ran(t *testing.T, code int, args []string, want ...string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	got := run(args, &stdout, &stderr)
	all := stdout.String() + stderr.String()
	if got != code {
		t.Fatalf("%v = %d, want %d: %s", args, got, code, all)
	}
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("%v: no %q in: %s", args, w, all)
		}
	}
}

func TestSettingsCommandsCheckTheirArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{"settings"}, {"settings", "other"}, {"settings", "show", "x"},
		{"settings", "cost-limit", "--by", "a"}, {"settings", "cost-limit", "5"},
		{"settings", "cost-limit", "5", "6", "--by", "a"}, {"settings", "cost-limit", "5", "--clear", "--by", "a"},
		{"settings", "cost-limit", "--clear", "--time-zone", "UTC", "--by", "a"},
		{"config", "import", "--by", "a"}, {"config", "import", "partition.yaml"},
	} {
		ran(t, 2, args, "usage:")
	}
	// The checks of config check.
	for _, value := range []string{"0", "-1", "NaN", "Inf"} {
		ran(t, 2, []string{"settings", "cost-limit", "--by", "a", "--", value}, "daily_cost_limit.usd")
	}
	ran(t, 2, []string{"settings", "cost-limit", "x", "--by", "a"}, "not an amount")
	ran(t, 2, []string{"settings", "cost-limit", "1", "--time-zone", "Local", "--by", "a"}, "daily_cost_limit.time_zone")
	ran(t, 2, []string{"settings", "cost-limit", "1", "--time-zone", "Mars/Olympus", "--by", "a"}, "daily_cost_limit.time_zone")
}

// database gives the commands of the test a migrated database with the user
// alice.
func database(t *testing.T) *store.Store {
	t.Helper()
	url := storetest.NewDatabase(t)
	t.Setenv(envDatabaseURL, url)
	ran(t, 0, []string{"db", "migrate"})
	ran(t, 0, []string{"user", "create", "alice"})
	pool, err := store.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSettingsCommands(t *testing.T) {
	s := database(t)
	limit := func(want float64) {
		t.Helper()
		day, err := s.CostDay(context.Background())
		if err != nil || (day == nil) != (want == 0) || (day != nil && day.LimitUSD != want) {
			t.Fatalf("day %+v, %v; want a limit of %v", day, err, want)
		}
	}
	ran(t, 0, []string{"settings", "show"}, "holds no setting")
	ran(t, 0, []string{"settings", "cost-limit", "--clear", "--by", "alice"}, "there is no limit")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")
	ran(t, 1, []string{"settings", "cost-limit", "5", "--by", "nobody"}, "nobody")
	limit(0)
	ran(t, 0, []string{"settings", "cost-limit", "25.5", "--time-zone", "Europe/Berlin", "--by", "alice"},
		"25.5 USD, time zone Europe/Berlin", "next claim")
	limit(25.5)
	ran(t, 0, []string{"settings", "show"}, `daily_cost_limit: {`, "Europe/Berlin", "changed by alice at ")
	ran(t, 0, []string{"settings", "cost-limit", "--clear", "--by", "alice"}, "Removed")
	limit(0)
	ran(t, 0, []string{"settings", "show"}, "daily_cost_limit: null, changed by alice")
}

func TestConfigImport(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"user", "create", "owner"}) // of the file
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := "github: {accept_label: agent:auto}\nrepos: [{repo: owner/repo, base: main, user: owner}]\n" + exchangeConfig + "daily_cost_limit: {usd: 40, time_zone: Europe/Berlin}\n"
	write := func(c string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	unchanged := func() {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != content {
			t.Fatalf("the file changed: %q, %v", data, err)
		}
	}
	write(content)
	// The dispatcher and config check refuse what the import reads.
	ran(t, 1, []string{"config", "check", path}, "daily_cost_limit", "partition config import")
	ran(t, 1, []string{"config", "import", path, "--by", "nobody"}, "nobody")
	// A repository is not switched on without the grant.
	ran(t, 1, []string{"config", "import", path, "--by", "alice"}, "partition user grant owner owner/repo")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")
	ran(t, 0, []string{"user", "grant", "owner", "owner/repo"})
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	ran(t, 0, []string{"config", "import", path, "--by", "alice"},
		"Imported daily_cost_limit: 40 USD, time zone Europe/Berlin", `Imported accept_label: "agent:auto"`,
		"Imported repository owner/repo, switched on", "Delete these keys from it: daily_cost_limit, repos, github.accept_label")
	ran(t, 0, []string{"settings", "repo", "show"}, "owner/repo: on", `"base":"main"`)
	unchanged()
	day, err := s.CostDay(context.Background())
	if err != nil || day == nil || day.LimitUSD != 40 || day.Start.Location().String() != "Europe/Berlin" {
		t.Fatalf("day %+v, %v", day, err)
	}
	ran(t, 1, []string{"config", "import", path, "--by", "alice"},
		"nothing is imported", "daily_cost_limit, accept_label, owner/repo repository already", "delete these keys")
	unchanged()

	write(exchangeConfig)
	ran(t, 0, []string{"config", "check", path}, "passes all checks")
	ran(t, 0, []string{"config", "import", path, "--by", "alice"}, "no setting to import")
}

func TestRepositoryCommands(t *testing.T) {
	s := database(t)
	repo := func(code int, verb string, args []string, want ...string) {
		t.Helper()
		ran(t, code, append([]string{"settings", "repo", verb}, args...), want...)
	}
	for _, args := range [][]string{
		{"settings", "repo"}, {"settings", "repo", "delete", "o/r", "--by", "alice"},
		{"settings", "repo", "add", "o/r"}, {"settings", "repo", "set", "o/r", "--by", "alice"},
		{"settings", "repo", "on", "o/r", "--base", "x", "--by", "alice"},
		{"settings", "labels", "--accept", "a"}, {"settings", "labels", "--accept", "a", "--skip", "b", "--by", "alice"},
	} {
		ran(t, 2, args, "usage:")
	}
	// The checks of config check; a refused change writes nothing.
	repo(1, "add", []string{"o/r", "--user", "alice", "--by", "alice"}, "base: is required")
	repo(1, "add", []string{"nope", "--base", "main", "--user", "alice", "--by", "alice"}, "nope")
	repo(1, "add", []string{"o/r", "--base", "main", "--user", "bob", "--by", "alice"}, `no user "bob"`)
	repo(1, "add", []string{"o/r", "--base", "main", "--user", "alice", "--plan-label", "p", "--by", "alice"}, "plan_issues")
	repo(1, "add", []string{"o/r", "--base", "main", "--user", "alice", "--by", "nobody"}, "nobody")
	repo(1, "set", []string{"o/r", "--base", "main", "--by", "alice"}, "does not hold")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	// It starts switched off, and is not switched on without the grant.
	repo(0, "add", []string{"o/r", "--base", "main", "--user", "alice", "--release", "--by", "alice"}, "switched off")
	repo(1, "add", []string{"o/r", "--base", "main", "--user", "alice", "--by", "alice"}, "already")
	repo(1, "on", []string{"o/r", "--by", "alice"}, "partition user grant alice o/r")
	repo(0, "show", nil, "o/r: off")
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	repo(0, "on", []string{"O/R", "--by", "alice"}, "switched on")
	repo(0, "on", []string{"o/r", "--by", "alice"}, "Nothing changed")
	// Another user of a repository that is on needs the grant too.
	ran(t, 0, []string{"user", "create", "bob"})
	repo(1, "set", []string{"o/r", "--user", "bob", "--by", "alice"}, "partition user grant bob o/r")

	ran(t, 0, []string{"settings", "labels", "--accept", "go", "--by", "alice"}, "Set accept_label")
	ran(t, 0, []string{"settings", "labels"}, "accept label: go")
	ran(t, 1, []string{"settings", "labels", "--skip", "GO", "--by", "alice"}, "also a skip label")
	ran(t, 0, []string{"settings", "labels"}, "skip labels: interactive, needs-decision")
	ran(t, 0, []string{"settings", "labels", "--inherit", "accept-label", "--by", "alice"}, "Set accept_label")
	ran(t, 0, []string{"settings", "labels", "--inherit", "skip-labels", "--by", "alice"}, "Nothing changed")

	repo(0, "set", []string{"o/r", "--base", "release/next", "--accept-label", "x", "--test=false", "--by", "alice"}, "Changed")
	repo(0, "set", []string{"o/r", "--inherit", "accept-label", "--release=false", "--by", "alice"}, "Changed")
	repo(0, "off", []string{"o/r", "--by", "alice"}, "switched off")
	settings, err := s.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stored, err := dispatcher.DecodeRepositories(settings)
	if err != nil || len(stored.Repos) != 1 {
		t.Fatalf("%+v, %v", stored, err)
	}
	if r := stored.Repos[0]; r.Repo != "o/r" || !r.Off || r.Base != "release/next" || r.User != "alice" ||
		r.AcceptLabel != nil || r.SkipLabels != nil || r.Release != nil {
		t.Errorf("%+v", r)
	}
}

func TestConfigCheckWarnsOfANameTheStoreDoesNotHold(t *testing.T) {
	database(t)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := exchangeConfig + "repositories: {o/gone: {release: {faults: propose}}}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ran(t, 0, []string{"config", "check", path}, "warning:", "names o/gone, which the store does not hold", "passes all checks")
}
