package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	content := exchangeConfig + "daily_cost_limit: {usd: 40, time_zone: Europe/Berlin}\n"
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
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	ran(t, 0, []string{"config", "import", path, "--by", "alice"},
		"Imported daily_cost_limit: 40 USD, time zone Europe/Berlin", "Delete these keys from it: daily_cost_limit")
	unchanged()
	day, err := s.CostDay(context.Background())
	if err != nil || day == nil || day.LimitUSD != 40 || day.Start.Location().String() != "Europe/Berlin" {
		t.Fatalf("day %+v, %v", day, err)
	}
	ran(t, 1, []string{"config", "import", path, "--by", "alice"},
		"nothing is imported", "holds daily_cost_limit already", "delete these keys")
	unchanged()

	write(exchangeConfig)
	ran(t, 0, []string{"config", "check", path}, "passes all checks")
	ran(t, 0, []string{"config", "import", path, "--by", "alice"}, "no setting to import")
}
