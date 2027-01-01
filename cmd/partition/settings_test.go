package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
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

// Not parallel: it sets environment variables.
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
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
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

// Not parallel: it sets environment variables.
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

// Not parallel: it sets environment variables.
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
		"nothing is imported", "daily_cost_limit, accept_label, owner/repo repository already",
		"delete only these keys from "+path+": daily_cost_limit, github.accept_label, the entry of owner/repo in repos\n")
	unchanged()

	write(exchangeConfig)
	ran(t, 0, []string{"config", "check", path}, "passes all checks")
	ran(t, 0, []string{"config", "import", path, "--by", "alice"}, "no setting to import")
}

// Not parallel: it sets environment variables.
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
	ran(t, 0, []string{"settings", "labels"}, "skip labels: interactive, needs-decision, needs-refinement")
	ran(t, 0, []string{"settings", "labels", "--inherit", "accept-label", "--by", "alice"}, "Set accept_label")
	ran(t, 0, []string{"settings", "labels", "--inherit", "skip-labels", "--by", "alice"}, "Nothing changed")

	repo(0, "set", []string{"o/r", "--base", "release/next", "--accept-label", "x", "--test=false", "--by", "alice"}, "Changed")
	repo(0, "set", []string{"o/r", "--inherit", "accept-label", "--release=false", "--by", "alice"}, "Changed")
	repo(0, "set", []string{"o/r", "--dependency-issues", "--by", "alice"}, "Changed")
	repo(0, "show", nil, `"dependency_issues":true`)
	repo(0, "set", []string{"o/r", "--dependency-issues=false", "--by", "alice"}, "Changed")
	repo(0, "show", nil, `"dependency_issues":false`)
	repo(0, "set", []string{"o/r", "--observe-patterns", "--by", "alice"}, "Changed")
	repo(0, "show", nil, `"observe_patterns":true`)
	repo(0, "set", []string{"o/r", "--observe-patterns=false", "--by", "alice"}, "Changed")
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

// Not parallel: it sets environment variables.
func TestTheReviewRhythmOfARepository(t *testing.T) {
	database(t)
	repo := func(code int, verb string, args []string, want ...string) {
		t.Helper()
		ran(t, code, append([]string{"settings", "repo", verb}, args...), want...)
	}
	repo(0, "add", []string{"o/r", "--base", "main", "--user", "alice", "--by", "alice"}, "switched off")
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	repo(0, "on", []string{"o/r", "--by", "alice"}, "switched on")
	set := func(code int, want string, keys ...string) {
		t.Helper()
		repo(code, "set", append(append([]string{"o/r"}, keys...), "--by", "alice"), want)
	}
	set(1, "name --review-every", "--review-at", "02:00")
	set(1, "time_zone: is required", "--review-every", "4", "--review-at", "02:00")
	set(1, "not between 1 and 26", "--review-every", "27", "--review-at", "02:00", "--review-time-zone", "UTC")
	set(0, "Changed", "--review-every", "4", "--review-at", "02:00", "--review-time-zone", "UTC")
	repo(0, "show", nil, `"every_weeks":4`, "project-review every 4 weeks: next due", "02:00 UTC")
	// One key of it, the others stay.
	set(0, "Changed", "--review-at", "03:00")
	repo(0, "show", nil, `"every_weeks":4`, "03:00 UTC")
	ran(t, 0, []string{"pause", "--repo", "o/r", "--reason", "why"})
	repo(0, "show", nil, "none starts: the repository is paused")
	set(1, "takes no other key", "--review-every", "0", "--review-at", "03:00")
	set(0, "Changed", "--review-every", "0")
	var out bytes.Buffer
	if code := run([]string{"settings", "repo", "show"}, &out, &out); code != 0 ||
		strings.Contains(out.String(), "rhythms") || strings.Contains(out.String(), "next due") {
		t.Errorf("the rhythm stays: %d\n%s", code, out.String())
	}
}

// Not parallel: it sets environment variables.
func TestTheRhythmsOfObserveAndLearn(t *testing.T) {
	database(t)
	repo := func(code int, verb string, args []string, want ...string) {
		t.Helper()
		ran(t, code, append([]string{"settings", "repo", verb}, args...), want...)
	}
	repo(0, "add", []string{"o/r", "--base", "main", "--user", "alice", "--by", "alice"}, "switched off")
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	repo(0, "on", []string{"o/r", "--by", "alice"}, "switched on")
	set := func(code int, want string, keys ...string) {
		t.Helper()
		repo(code, "set", append(append([]string{"o/r"}, keys...), "--by", "alice"), want)
	}
	for _, name := range []string{"observe", "learn"} {
		set(1, "name --"+name+"-every", "--"+name+"-at", "02:00")
		set(1, "is not a number of days or weeks", "--"+name+"-every", "1", "--"+name+"-at", "02:00")
		set(1, "not between 1 and 6", "--"+name+"-every", "7d", "--"+name+"-at", "02:00", "--"+name+"-time-zone", "UTC")
		set(0, "Changed", "--"+name+"-every", "1d", "--"+name+"-at", "02:00", "--"+name+"-time-zone", "UTC")
		repo(0, "show", nil, name+" every 1 day: next due", "02:00 UTC")
		set(0, "Changed", "--"+name+"-every", "2w")
		repo(0, "show", nil, name+" every 2 weeks: next due")
	}
	set(0, "Changed", "--review-every", "4", "--review-at", "02:00", "--review-time-zone", "UTC")
	ran(t, 0, []string{"pause", "--repo", "o/r", "--reason", "why"})
	repo(0, "show", nil, "learn every 2 weeks", "observe every 2 weeks", "project-review every 4 weeks",
		"none starts: the repository is paused")
	set(1, "takes no other key", "--learn-every", "0", "--learn-at", "03:00")
	set(0, "Changed", "--learn-every", "0")
	var out bytes.Buffer
	if code := run([]string{"settings", "repo", "show"}, &out, &out); code != 0 ||
		strings.Contains(out.String(), "learn every") || !strings.Contains(out.String(), "observe every") {
		t.Errorf("after ending learn: %d\n%s", code, out.String())
	}
}

// Not parallel: it sets environment variables.
func TestConfigCheckWarnsOfANameTheStoreDoesNotHold(t *testing.T) {
	database(t)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := exchangeConfig + "repositories: {o/gone: {required_checks_only: true}}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ran(t, 0, []string{"config", "check", path}, "warning:", "names o/gone, which the store does not hold", "passes all checks")
}

// The dispatcher warns of the name and serves all the same.
func TestDispatcherWarnsOfANameTheStoreDoesNotHold(t *testing.T) {
	t.Parallel()
	d := startDispatcher(t, "repositories: {o/gone: {required_checks_only: true}}\n")
	d.serves(1)
	d.says("level=WARN", "names o/gone, which the store does not hold")
	d.stop()
}

// Not parallel: it sets environment variables.
func TestRemovingARepository(t *testing.T) {
	database(t)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := exchangeConfig + "repositories: {o/r: {required_checks_only: true}}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	remove := func(code int, args []string, want ...string) {
		t.Helper()
		ran(t, code, append([]string{"settings", "repo", "remove"}, args...), want...)
	}
	remove(2, []string{"o/r"}, "usage:")
	remove(2, []string{"o/r", "--base", "main", "--by", "alice"}, "usage:")
	remove(1, []string{"o/r", "--by", "alice"}, "does not hold o/r")
	remove(1, []string{"nope", "--by", "alice"}, "not a repository")
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"}, "switched off")
	remove(1, []string{"o/r", "--by", "nobody"}, "nobody")
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	ran(t, 0, []string{"settings", "repo", "on", "o/r", "--by", "alice"}, "switched on")
	remove(1, []string{"o/r", "--by", "alice"}, "it is switched on")
	ran(t, 0, []string{"settings", "repo", "off", "o/r", "--by", "alice"}, "switched off")
	remove(0, []string{"O/R", "--by", "alice"}, "Removed")
	ran(t, 0, []string{"settings", "repo", "show"}, "holds no repository")
	ran(t, 0, []string{"config", "check", path}, "names o/r, which the store does not hold", "passes all checks")
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"}, "switched off")
}

const scheduleFile = `time_zone: Europe/Berlin
schedule:
  - {days: [mon, tue], from: "08:00", to: "18:00", slots: 1}
`

// Not parallel: it sets environment variables.
func TestScheduleCommand(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"token", "create", "alice", "mac"})
	dir := t.TempDir()
	file := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := file("good.yaml", scheduleFile)
	schedule := []string{"settings", "schedule", "alice", "mac"}
	with := func(more ...string) []string { return append(slices.Clone(schedule), more...) }

	for _, args := range [][]string{
		{"settings", "schedule", "alice"}, with(good), with("--clear"), with("--by", "alice"),
		with(good, "--clear", "--by", "alice"), with(good, "x", "--by", "alice"),
	} {
		ran(t, 2, args, "usage:")
	}
	for name, content := range map[string]string{
		"schedule: names no entry": "time_zone: UTC\n",
		"time_zone: is required":   "",
		"is below 0":               strings.Replace(scheduleFile, "slots: 1", "slots: -1", 1),
		"not found in type":        scheduleFile + "slots: 1\n",
		"names another worker":     "user: bob\n" + scheduleFile,
		"more than one YAML":       scheduleFile + "---\n" + scheduleFile,
	} {
		ran(t, 1, with(file("bad.yaml", content), "--by", "alice"), name)
	}
	ran(t, 1, []string{"settings", "schedule", "alice", "typo"}, `no worker "typo" of user "alice"`)
	ran(t, 1, []string{"settings", "schedule", "alice", "typo", good, "--by", "alice"}, "no worker")
	ran(t, 1, []string{"settings", "schedule", "alice", "typo", "--clear", "--by", "alice"}, "no worker")
	ran(t, 1, with(good, "--by", "nobody"), "nobody")
	ran(t, 0, schedule, "alice/mac has no schedule")
	ran(t, 0, with("--clear", "--by", "alice"), "Nothing changed")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	ran(t, 0, with(good, "--by", "alice"), "Set the schedule of alice/mac", "next claim")
	ran(t, 0, with(good, "--by", "alice"), "Nothing changed")
	ran(t, 0, []string{"settings", "show"}, "alice/mac schedule: {", "Europe/Berlin", "changed by alice at ")

	// What is shown can be set again.
	var shown, stderr bytes.Buffer
	if code := run(schedule, &shown, &stderr); code != 0 {
		t.Fatalf("show = %d: %s", code, stderr.String())
	}
	ran(t, 0, with(file("shown.yaml", shown.String()), "--by", "alice"), "Nothing changed")

	ran(t, 0, with("--clear", "--by", "alice"), "Removed the schedule")
	ran(t, 0, schedule, "has no schedule")
	state, err := s.ReadState(context.Background(), store.Reader{All: true}, nil, store.InWork{})
	if err != nil || len(state.Workers) != 1 || state.Workers[0].Limit != nil {
		t.Errorf("state %+v, %v", state.Workers, err)
	}
}

// Not parallel: it sets environment variables.
func TestConfigImportOfSchedules(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"user", "create", "owner"}) // of the file
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := exchangeConfig + "daily_cost_limit: {usd: 40}\n" +
		"workers: [{user: alice, worker: mac, time_zone: UTC, schedule: [{days: [mon], from: \"08:00\", to: \"18:00\", slots: 1}]}]\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ran(t, 1, []string{"config", "check", path}, "daily_cost_limit, workers", "partition config import")
	ran(t, 1, []string{"config", "import", path, "--by", "alice"}, `no worker "mac" of user "alice"`)
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	ran(t, 0, []string{"token", "create", "alice", "mac"})
	ran(t, 0, []string{"config", "import", path, "--by", "alice"},
		"Imported schedule of alice/mac", "Delete these keys from it: daily_cost_limit, workers")
	settings, err := s.Settings(context.Background())
	if err != nil || len(settings) != 2 {
		t.Fatalf("settings %+v, %v", settings, err)
	}
	ran(t, 0, []string{"settings", "schedule", "alice", "mac"}, "time_zone: UTC", "08:00")
	ran(t, 1, []string{"config", "import", path, "--by", "alice"}, "nothing is imported", "alice/mac schedule", "the entry of alice/mac in workers")
}

// Not parallel: it sets environment variables.
func TestTheCheckAfterAReleaseOfARepository(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	set := func(code int, want string, keys ...string) {
		t.Helper()
		ran(t, code, append(append([]string{"settings", "repo", "set", "o/r"}, keys...), "--by", "alice"), want)
	}
	// The flag alone gives the repository a release section.
	set(0, "Changed", "--release-check", "docs/release-check.md")
	ran(t, 0, []string{"settings", "repo", "show"}, `"release_check":"docs/release-check.md"`)
	set(1, "release_check", "--release-check", "../x.md")
	set(1, "removes the release section", "--release=false", "--release-check", "x.md")
	set(0, "Changed", "--release-check", "")
	var out bytes.Buffer
	if code := run([]string{"settings", "repo", "show"}, &out, &out); code != 0 || strings.Contains(out.String(), "release_check") {
		t.Errorf("the check stays: %d\n%s", code, out.String())
	}
	ran(t, 2, []string{"task", "start", "release-check", "o/r"}, "started by a release that ends")
}

// Not parallel: it sets environment variables.
func TestWhoStartsAReleaseOfARepository(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	set := func(code int, want string, keys ...string) {
		t.Helper()
		ran(t, code, append(append([]string{"settings", "repo", "set", "o/r"}, keys...), "--by", "alice"), want)
	}
	shows := func(want string, held bool) {
		t.Helper()
		var out bytes.Buffer
		if code := run([]string{"settings", "show"}, &out, &out); code != 0 || strings.Contains(out.String(), want) != held {
			t.Errorf("settings show, %q: %d\n%s", want, code, out.String())
		}
	}
	// person is the default and gives no release section by itself.
	var out bytes.Buffer
	run([]string{"settings", "repo", "set", "o/r", "--release-start", "person", "--by", "alice"}, &out, &out)
	shows(`"release": {`, false)
	set(1, "person or milestone", "--release-start", "always")
	set(0, "Changed", "--release-start", "milestone")
	shows(`"release_start": "milestone"`, true)
	set(0, "Changed", "--release-start", "person")
	shows(`"release_start": "person"`, true)
}

// Not parallel: it sets environment variables.
func TestWhomTheItemsOfARepositoryBelongTo(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	set := func(code int, want, rule string) {
		t.Helper()
		ran(t, code, []string{"settings", "repo", "set", "o/r", "--item-user", rule, "--by", "alice"}, want)
	}
	set(0, "Changed", "repository")
	ran(t, 0, []string{"settings", "repo", "show"}, `"item_user":"repository"`)
	set(1, "not releaser or repository", "nobody")
	set(0, "Changed", "releaser")
	ran(t, 0, []string{"settings", "repo", "show"}, `"item_user":"releaser"`)
}

// Not parallel: it sets environment variables.
func TestTheBreakdownIssuesOfARepository(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	var out bytes.Buffer
	if code := run([]string{"settings", "repo", "show"}, &out, &out); code != 0 || strings.Contains(out.String(), "breakdown_issues") {
		t.Errorf("off by default: %q", out.String())
	}
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--breakdown-issues", "--by", "alice"}, "Changed")
	ran(t, 0, []string{"settings", "repo", "show"}, `"breakdown_issues":true`)
}

// Not parallel: it sets environment variables.
func TestTheBreakdownLabelOfARepository(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--breakdown-issues", "--by", "alice"})
	shown := func(want bool) {
		t.Helper()
		var out bytes.Buffer
		if code := run([]string{"settings", "repo", "show"}, &out, &out); code != 0 || strings.Contains(out.String(), `"breakdown_label":"team:break"`) != want {
			t.Errorf("shown %t: %q", want, out.String())
		}
	}
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--breakdown-label", "team:break", "--by", "alice"}, "Changed")
	shown(true)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--inherit", "breakdown-label", "--by", "alice"}, "Changed")
	shown(false)
}

// Not parallel: it sets environment variables.
func TestTheAcceptedLabelOfARepository(t *testing.T) {
	database(t)
	set := func(code int, want string, keys ...string) {
		t.Helper()
		ran(t, code, append([]string{"settings", "repo", "set", "o/r", "--by", "alice"}, keys...), want)
	}
	shown := func(key string, want bool) {
		t.Helper()
		var out bytes.Buffer
		if code := run([]string{"settings", "repo", "show"}, &out, &out); code != 0 || strings.Contains(out.String(), key) != want {
			t.Errorf("%s shown %t: %q", key, want, out.String())
		}
	}
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	shown("accept_by_label", false)
	shown("accepted_label", false)
	set(1, "is the accept label", "--accepted-label", "ready")
	set(1, "is empty", "--accepted-label", "")
	set(0, "Changed", "--accepted-label", "team:go", "--accept-by-label=false")
	// Another setting keeps both.
	set(0, "Changed", "--close-issues")
	shown(`"accept_by_label":false`, true)
	shown(`"accepted_label":"team:go"`, true)
	set(0, "Changed", "--inherit", "accepted-label", "--accept-by-label")
	shown("accepted_label", false)
	shown(`"accept_by_label":true`, true)
}
