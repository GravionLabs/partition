package deploy

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/worker"
)

var units = []string{"partition-dispatcher.service", "partition-worker@.service"}

// unitValues returns every value of key in a section of a unit.
func unitValues(t *testing.T, unit, section, key string) []string {
	t.Helper()
	var values []string
	in := ""
	for _, line := range strings.Split(readFile(t, unit), "\n") {
		if strings.HasPrefix(line, "[") {
			in = strings.Trim(line, "[]")
			continue
		}
		if value, ok := strings.CutPrefix(line, key+"="); ok && in == section {
			values = append(values, value)
		}
	}
	return values
}

func unitValue(t *testing.T, unit, section, key string) string {
	t.Helper()
	values := unitValues(t, unit, section, key)
	if len(values) != 1 {
		t.Fatalf("%s: [%s] has %s %d times, want once", unit, section, key, len(values))
	}
	return values[0]
}

// span reads a time span of systemd such as 10s, 12min or 1h.
func span(t *testing.T, value string) time.Duration {
	t.Helper()
	d, err := time.ParseDuration(strings.Replace(value, "min", "m", 1))
	if err != nil {
		t.Fatalf("time span %q: %v", value, err)
	}
	return d
}

func TestSystemdAcceptsTheUnits(t *testing.T) {
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Skip("systemd is not installed")
	}
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		t.Skip("no runtime directory of a user")
	}
	dir := t.TempDir()
	var files []string
	for _, unit := range units {
		// The binary of the person is not there here.
		text := strings.ReplaceAll(readFile(t, unit), "%h/.local/bin/partition", "/bin/true")
		text = strings.ReplaceAll(text, "%h/", dir+"/")
		if err := os.WriteFile(filepath.Join(dir, unit), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, filepath.Join(dir, strings.Replace(unit, "@.", "@server.", 1)))
	}
	if err := os.Symlink("partition-worker@.service", files[1]); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("systemd-analyze", append([]string{"--user", "--man=no", "verify"}, files...)...).CombinedOutput()
	// An unknown key is only a warning. Other units of this machine may have
	// warnings of their own, which are not looked at.
	if err != nil || strings.Contains(string(out), "partition-") {
		t.Errorf("systemd-analyze verify: %v\n%s", err, out)
	}
}

func TestAStopWaitsLongerThanTheGraceOfTheWorker(t *testing.T) {
	for _, unit := range units {
		// mixed: SIGTERM to the process alone, SIGKILL only later.
		if mode := unitValue(t, unit, "Service", "KillMode"); mode != "mixed" {
			t.Errorf("%s: KillMode=%s", unit, mode)
		}
		for _, key := range []string{"KillSignal", "ExecStop", "SendSIGHUP"} {
			if v := unitValues(t, unit, "Service", key); len(v) != 0 {
				t.Errorf("%s: %s=%q changes how it is stopped", unit, key, v)
			}
		}
	}
	configured, err := worker.LoadConfig("worker.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	stop := span(t, unitValue(t, "partition-worker@.service", "Service", "TimeoutStopSec"))
	// A minute for the sessions that are stopped at the end of grace to report.
	for _, grace := range []time.Duration{worker.DefaultGrace, time.Duration(configured.Grace)} {
		if stop < grace+time.Minute {
			t.Errorf("TimeoutStopSec %s, grace %s", stop, grace)
		}
	}
}

func TestAFailureRestartsAndStaysDownInTheEnd(t *testing.T) {
	for _, unit := range units {
		if policy := unitValue(t, unit, "Service", "Restart"); policy != "on-failure" {
			t.Errorf("%s: Restart=%s", unit, policy)
		}
		pause := span(t, unitValue(t, unit, "Service", "RestartSec"))
		interval := span(t, unitValue(t, unit, "Unit", "StartLimitIntervalSec"))
		burst, err := strconv.Atoi(unitValue(t, unit, "Unit", "StartLimitBurst"))
		if err != nil {
			t.Fatal(err)
		}
		// A start that fails at once, and one that waits for the database as
		// long as partition does.
		if least := time.Duration(burst) * pause; least < 5*time.Minute {
			t.Errorf("%s: tries for %s only", unit, least)
		}
		most := time.Duration(burst) * (pause + store.DefaultQueryTimeout + 2*time.Second)
		if most > 15*time.Minute {
			t.Errorf("%s: may try for %s", unit, most)
		}
		// Else the limit is not reached and the unit is started for ever.
		if interval < most || interval > 15*time.Minute {
			t.Errorf("%s: interval %s, the tries may take %s", unit, interval, most)
		}
	}
}

func TestAPidFileLeftOverDoesNotKeepAUnitFromStarting(t *testing.T) {
	for _, unit := range units {
		start := unitValue(t, unit, "Service", "ExecStart")
		_, after, found := strings.Cut(start, "--pid-file ")
		pidFile, _, _ := strings.Cut(after, " ")
		directory := unitValue(t, unit, "Service", "RuntimeDirectory")
		if !found || !strings.HasPrefix(pidFile, "%t/"+directory+"/") {
			t.Fatalf("%s: the pid file %q is not in the runtime directory %q", unit, pidFile, directory)
		}
		remove := unitValue(t, unit, "Service", "ExecStartPre")
		if remove != "-/bin/rm -f "+pidFile {
			t.Fatalf("%s: ExecStartPre=%s does not remove %s", unit, remove, pidFile)
		}
		// After a restart of a machine the number may be that of another
		// process, which makes a start refuse the file.
		left := filepath.Join(t.TempDir(), "left.pid")
		if err := os.WriteFile(left, []byte(strconv.Itoa(os.Getppid())+"\n1.0.0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if restart.CheckPIDFile(left) == nil {
			t.Fatal("a pid file of a running process is not refused; this test shows nothing")
		}
		command := strings.Fields(strings.TrimPrefix(strings.Replace(remove, pidFile, left, 1), "-"))
		if out, err := exec.Command(command[0], command[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if err := restart.CheckPIDFile(left); err != nil {
			t.Errorf("%s: %v", unit, err)
		}
	}
}

func TestTheStateOfAnExchangeSurvivesARestart(t *testing.T) {
	for _, unit := range units {
		// Else systemd removes the runtime directory, and with it the state
		// beside the pid file, before it starts the process again.
		if v := unitValue(t, unit, "Service", "RuntimeDirectoryPreserve"); v != "restart" {
			t.Errorf("%s: RuntimeDirectoryPreserve=%s", unit, v)
		}
	}
}

func TestNoSecretIsInAUnitAndThePathHasOnePlace(t *testing.T) {
	for _, unit := range units {
		text := readFile(t, unit)
		for _, banned := range []string{"postgres://", "PASSWORD", "TOKEN=", "PATH=", "User=", "sudo"} {
			if strings.Contains(text, banned) {
				t.Errorf("%s names %s", unit, banned)
			}
		}
		service := unitValues(t, unit, "Service", "Environment")
		if !slices.Equal(service, []string{"PARTITION_SERVICE=systemd:%n"}) {
			t.Errorf("%s: Environment=%q", unit, service)
		}
		if target := unitValue(t, unit, "Install", "WantedBy"); target != "default.target" {
			t.Errorf("%s: WantedBy=%s", unit, target)
		}
	}
	if !strings.Contains(readFile(t, "service.env.example"), "\nPATH=") {
		t.Error("service.env.example sets no PATH")
	}
	files := unitValues(t, "partition-dispatcher.service", "Service", "EnvironmentFile")
	if !slices.Contains(files, "%h/.config/partition/database.env") {
		t.Errorf("the dispatcher does not read the database URL from its file: %q", files)
	}
	if !strings.Contains(readFile(t, "database.env.example"), "mode 0600") {
		t.Error("database.env.example does not name the mode")
	}
}

// restartPolicies returns the restart policy of each service, as Compose reads
// the files.
func restartPolicies(t *testing.T, files ...string) map[string]string {
	t.Helper()
	args := []string{"compose", "--env-file", os.DevNull}
	for _, file := range files {
		args = append(args, "--file", file)
	}
	cmd := exec.Command("docker", append(args, "--profile", "*", "config", "--format", "json")...)
	cmd.Env = os.Environ()
	for _, name := range append([]string{"POSTGRES_PASSWORD"}, keycloakVariables...) {
		// An address: Compose refuses another value for a published port.
		cmd.Env = append(cmd.Env, name+"=127.0.0.1")
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config %v: %v", files, err)
	}
	var config struct {
		Services map[string]struct {
			Restart string `json:"restart"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &config); err != nil {
		t.Fatal(err)
	}
	policies := map[string]string{}
	for name, service := range config.Services {
		policies[name] = service.Restart
	}
	return policies
}

func TestOnlyTheServicesThatStayGetARestartPolicy(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Docker with Compose is not installed")
	}
	for _, c := range []struct {
		base, added string
		stay        []string
	}{
		{"compose.yaml", "compose.restart.yaml", []string{"postgres"}},
		{"compose.keycloak.yaml", "compose.keycloak.restart.yaml", []string{"keycloak", "proxy"}},
	} {
		without := restartPolicies(t, c.base)
		with := restartPolicies(t, c.base, c.added)
		if len(with) != len(without) {
			t.Errorf("%s adds services", c.added)
		}
		for name, policy := range without {
			if policy != "no" {
				t.Errorf("%s: %s has %q without the added file", c.base, name, policy)
			}
			want := "no"
			if slices.Contains(c.stay, name) {
				want = "unless-stopped"
			}
			if with[name] != want {
				t.Errorf("%s: %s has %q, want %q", c.added, name, with[name], want)
			}
		}
	}
}

// systemctl status shows on its own only how a process ended, so a unit puts
// the last line partition wrote on itself.
func TestAUnitShowsWhyARunFailed(t *testing.T) {
	bin := t.TempDir()
	for name, script := range map[string]string{
		// Answers only the question for the last line of this run.
		"journalctl":     `[ "$*" = "--user -o cat -n 1 -t partition _SYSTEMD_INVOCATION_ID=run1" ] && echo "partition: the reason"`,
		"systemd-notify": `printf '%s\n' "$@" >"$NOTIFIED"`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, unit := range units {
		// Only the commands of the unit: a session cannot set the text.
		if access := unitValue(t, unit, "Service", "NotifyAccess"); access != "exec" {
			t.Errorf("%s: NotifyAccess=%s", unit, access)
		}
		command, ok := strings.CutPrefix(unitValue(t, unit, "Service", "ExecStopPost"), "-/bin/sh -c '")
		if !ok || !strings.HasSuffix(command, "'") {
			t.Fatalf("%s: ExecStopPost is not one command of a shell: %s", unit, command)
		}
		// systemd reads $$ as $.
		command = strings.ReplaceAll(strings.TrimSuffix(command, "'"), "$$", "$")
		for result, want := range map[string]string{"exit-code": "--status=partition: the reason\n", "success": ""} {
			notified := filepath.Join(t.TempDir(), "notified")
			cmd := exec.Command("/bin/sh", "-c", command)
			cmd.Env = []string{"PATH=" + bin, "NOTIFIED=" + notified, "SERVICE_RESULT=" + result, "INVOCATION_ID=run1"}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s after %s: %v: %s", unit, result, err, out)
			}
			got, err := os.ReadFile(notified)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(got) != want {
				t.Errorf("%s after %s: told systemd %q, want %q", unit, result, got, want)
			}
		}
	}
}

// The keys the example only shows in comments load too.
func TestTheExampleShowsTheBoundsOfTheSettingsOfTheStore(t *testing.T) {
	example := readFile(t, "worker.example.yaml")
	for _, line := range []string{"# max_slots: 4", "# root: ~/Source"} {
		if !strings.Contains(example, "\n"+line+"\n") {
			t.Fatalf("no %q in the example", line)
		}
		example = strings.Replace(example, "\n"+line+"\n", "\n"+strings.TrimPrefix(line, "# ")+"\n", 1)
	}
	path := filepath.Join(t.TempDir(), "worker.yaml")
	if err := os.WriteFile(path, []byte(example), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := worker.LoadConfig(path); err != nil || c.Root == "" || c.MaxSlots == nil || *c.MaxSlots != 4 {
		t.Errorf("%+v, %v", c, err)
	}
}
