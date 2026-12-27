package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/GravionLabs/partition/internal/dispatcher"
)

func TestSettingsTaskAndBackupCheckTheirArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{"task"}, {"task", "a", "b"}, {"task", "observe", "--budget", "2"}, {"task", "observe", "--by", "a"},
		{"task", "observe", "--budget", "x", "--by", "a"}, {"task", "observe", "--default", "other", "--by", "a"},
		{"task", "observe", "--budget", "2", "--default", "budget", "--by", "a"}, {"task", "observe", "--tier=", "--by", "a"},
		{"backup", "x"}, {"backup", "--at", "03:00"}, {"backup", "--by", "a"}, {"backup", "--default", "", "--by", "a"},
	} {
		ran(t, 2, append([]string{"settings"}, args...))
	}
	// The checks of config check, before the store is asked.
	for _, tc := range [][3]string{
		{"nothing", "--budget=2", "there is no kind of task"},
		{"observe", "--budget=0", "tasks.observe.budget"},
		{"observe", "--run-cost-usd=0", "tasks.observe.run_cost_usd"},
		{"observe", "--week-cost-usd=+Inf", "tasks.observe.week_cost_usd"},
		{"answer", "--run-cost-usd=1", "only the kinds"},
	} {
		ran(t, 1, []string{"settings", "task", tc[0], tc[1], "--by", "a"}, tc[2])
	}
}

func TestSettingsTask(t *testing.T) {
	s := database(t)
	cmd := func(args ...string) []string { return append([]string{"settings", "task", "observe"}, args...) }
	ran(t, 0, cmd(), "tasks.observe.tier: strong, default", "tasks.observe.budget: 3, default",
		"tasks.observe.run_cost_usd: 5, default", "tasks.observe.week_cost_usd: 20, default")
	// A store without the setting stays without it.
	ran(t, 0, cmd("--default", "budget", "--by", "alice"), "Nothing changed")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")

	ran(t, 0, cmd("--run-cost-usd", "1.5", "--tier", "cheap", "--by", "alice"), "Changed the limits of tasks.observe")
	ran(t, 0, cmd("--run-cost-usd", "1.5", "--by", "alice"), "Nothing changed")
	ran(t, 1, cmd("--budget", "3", "--by", "nobody"), "nobody")
	ran(t, 0, cmd(), "tasks.observe.run_cost_usd: 1.5, set by alice at ", "tasks.observe.tier: cheap, set by alice at ",
		"tasks.observe.budget: 3, default")
	ran(t, 0, []string{"settings", "show"}, `task:observe: {`)
	ran(t, 0, cmd("--default", "tier,run_cost_usd", "--by", "alice"), "Changed")
	ran(t, 0, cmd(), "tasks.observe.tier: strong, default", "tasks.observe.run_cost_usd: 5, default")
	if n, err := s.InstanceSettingHistory(context.Background(), "task:observe"); err != nil || len(n) != 2 {
		t.Errorf("changes %+v, %v", n, err)
	}
}

func TestSettingsBackup(t *testing.T) {
	s := database(t)
	cmd := func(args ...string) []string { return append([]string{"settings", "backup"}, args...) }
	ran(t, 0, cmd(), "backup.at: no backup of the day, default", "backup.warn_after: no warning, default",
		"No dispatcher has said yet")
	if err := dispatcher.RecordBackupCommand(context.Background(), s, false); err != nil {
		t.Fatal(err)
	}
	// A time needs a zone, and nothing is written without one.
	ran(t, 1, cmd("--at", "03:00", "--by", "alice"), "backup.time_zone: is required")
	ran(t, 0, cmd("--at", "03:00", "--time-zone", "UTC", "--warn-after", "26h", "--by", "alice"),
		"Changed the settings of the backup", "No backup runs")
	ran(t, 0, cmd(), "backup.at: 03:00, set by alice at ", "backup.time_zone: UTC, set by alice", "backup.warn_after: 26h, set by alice",
		"No backup runs: the partition.yaml of the dispatcher has no backup.command")
	ran(t, 1, cmd("--default", "time_zone", "--by", "alice"), "backup.time_zone")
	ran(t, 1, cmd("--at", "25:00", "--by", "alice"), "backup.at")
	if err := dispatcher.RecordBackupCommand(context.Background(), s, true); err != nil {
		t.Fatal(err)
	}
	ran(t, 0, cmd("--default", "at,time_zone", "--by", "alice"), "Changed")
	ran(t, 0, cmd(), "backup.at: no backup of the day, default", "backup.warn_after: 26h")
}

func TestConfigImportOfTaskLimitsAndBackupTimes(t *testing.T) {
	database(t)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n" +
		"tasks:\n  observe: {run_cost_usd: 1.5, week_cost_usd: 8, harness: claude}\n  learn: {tier: cheap, budget: 2}\n" +
		"backup: {command: 'true', at: '03:00', time_zone: UTC, warn_after: 26h}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	keys := "backup.at, backup.time_zone, backup.warn_after, tasks.learn.tier, tasks.learn.budget, " +
		"tasks.observe.run_cost_usd, tasks.observe.week_cost_usd"
	ran(t, 1, []string{"config", "check", path}, keys, "partition config import")
	// One setting the store holds already: nothing is imported, no cost limit
	// is dropped.
	ran(t, 0, []string{"settings", "task", "learn", "--budget", "9", "--by", "alice"})
	ran(t, 1, []string{"config", "import", path, "--by", "alice"}, "nothing is imported", "task:learn", "tasks.observe.run_cost_usd")
	ran(t, 0, []string{"settings", "task", "observe"}, "tasks.observe.run_cost_usd: 5, default")

	database(t)
	ran(t, 0, []string{"config", "import", path, "--by", "alice"},
		`Imported tasks.learn: {"tier":"cheap","budget":2}`,
		`Imported tasks.observe: {"run_cost_usd":1.5,"week_cost_usd":8}`,
		`Imported backup: {"at":"03:00","time_zone":"UTC","warn_after":"26h"}`, "Delete these keys from it: "+keys)
	ran(t, 0, []string{"settings", "task", "observe"}, "tasks.observe.run_cost_usd: 1.5, set by alice",
		"tasks.observe.week_cost_usd: 8, set by alice")
}
