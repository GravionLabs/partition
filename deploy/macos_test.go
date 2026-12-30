package deploy

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
)

const (
	appInfo = "macos/Info.plist"
	appJob  = "macos/io.gravionlabs.partition-worker.plist"
)

// readPlist reads the dictionary of a property list, on every system.
func readPlist(t *testing.T, name string) map[string]any {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(readFile(t, name)))
	for {
		token, err := d.Token()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "dict" {
			value := plistValue(t, d, start)
			// The rest has to be well formed too.
			for {
				if _, err := d.Token(); errors.Is(err, io.EOF) {
					return value.(map[string]any)
				} else if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
		}
	}
}

func plistValue(t *testing.T, d *xml.Decoder, start xml.StartElement) any {
	t.Helper()
	switch kind := start.Name.Local; kind {
	case "dict", "array":
		dict, array, key := map[string]any{}, []any{}, ""
		for {
			token, err := d.Token()
			if err != nil {
				t.Fatal(err)
			}
			switch token := token.(type) {
			case xml.EndElement:
				if kind == "dict" {
					return dict
				}
				return array
			case xml.StartElement:
				switch {
				case kind == "array":
					array = append(array, plistValue(t, d, token))
				case token.Name.Local == "key":
					key = plistText(t, d, token)
				default:
					if _, twice := dict[key]; twice || key == "" {
						t.Fatalf("a value without a key of its own after %q", key)
					}
					dict[key] = plistValue(t, d, token)
				}
			}
		}
	case "true", "false":
		if err := d.Skip(); err != nil {
			t.Fatal(err)
		}
		return kind == "true"
	case "string":
		return plistText(t, d, start)
	case "integer":
		n, err := strconv.Atoi(plistText(t, d, start))
		if err != nil {
			t.Fatal(err)
		}
		return n
	default:
		t.Fatalf("unknown element %s", kind)
		return nil
	}
}

func plistText(t *testing.T, d *xml.Decoder, start xml.StartElement) string {
	t.Helper()
	var text string
	if err := d.DecodeElement(&text, &start); err != nil {
		t.Fatal(err)
	}
	return text
}

func TestTheLaunchAgentAndItsAppHaveOneName(t *testing.T) {
	info, job := readPlist(t, appInfo), readPlist(t, appJob)
	name, _ := info["CFBundleIdentifier"].(string)
	if name == "" {
		t.Fatal("Info.plist has no CFBundleIdentifier")
	}
	for _, key := range []string{"Label", "AssociatedBundleIdentifiers"} {
		if job[key] != name {
			t.Errorf("%s is %v, want %s", key, job[key], name)
		}
	}
	environment, _ := job["EnvironmentVariables"].(map[string]any)
	value, _ := environment[restart.EnvService].(string)
	service, err := restart.ParseService(value)
	if err != nil || service != (restart.Service{Manager: restart.Launchd, Name: name}) {
		t.Errorf("%s is %q: %v", restart.EnvService, value, err)
	}
	if filepath.Base(appJob) != name+".plist" {
		t.Errorf("the property list is %s, want %s.plist", appJob, name)
	}
	if !strings.Contains(readFile(t, "macos/build-app.sh"), "--identifier "+name+" ") {
		t.Errorf("build-app.sh does not sign as %s", name)
	}
	// Without the text macOS has nothing to ask with.
	if info["NSLocalNetworkUsageDescription"] == nil || info["LSUIElement"] != true {
		t.Errorf("Info.plist: %v", info)
	}
}

func TestTheLaunchAgentStartsTheWorkerThroughTheApp(t *testing.T) {
	info, job := readPlist(t, appInfo), readPlist(t, appJob)
	var args []string
	list, _ := job["ProgramArguments"].([]any)
	for _, arg := range list {
		args = append(args, arg.(string))
	}
	app := "/Users/you/Applications/Partition Worker.app/Contents/MacOS/" + info["CFBundleExecutable"].(string)
	if len(args) < 3 || args[0] != app || args[1] != "/Users/you/.local/bin/partition" || args[2] != "worker" {
		t.Fatalf("ProgramArguments: %q", args)
	}
	for _, flag := range []string{"--dispatcher", "--token-file", "--config", "--pid-file"} {
		if !slices.Contains(args, flag) {
			t.Errorf("the worker gets no %s", flag)
		}
	}
	// A failure restarts, an exit with 0 does not.
	if !reflect.DeepEqual(job["KeepAlive"], map[string]any{"SuccessfulExit": false}) || job["RunAtLoad"] != true {
		t.Errorf("KeepAlive %v, RunAtLoad %v", job["KeepAlive"], job["RunAtLoad"])
	}
}

func TestTheFilesForMacOSHoldNoSecretAndNoPerson(t *testing.T) {
	entries, err := os.ReadDir("macos")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
		text := readFile(t, "macos/"+entry.Name())
		for _, banned := range []string{"postgres://", "PASSWORD", "TOKEN=", "sudo"} {
			if strings.Contains(text, banned) {
				t.Errorf("%s names %s", entry.Name(), banned)
			}
		}
		if strings.Count(text, "/Users/") != strings.Count(text, "/Users/you/") {
			t.Errorf("%s names the path of a person", entry.Name())
		}
	}
	want := []string{"Info.plist", "build-app.sh", "io.gravionlabs.partition-worker.plist", "launcher.c"}
	if !slices.Equal(names, want) {
		t.Errorf("deploy/macos has %q, want %q", names, want)
	}
}

// buildApp runs build-app.sh with only the given commands on the PATH.
func buildApp(t *testing.T, commands map[string]string) (string, error) {
	t.Helper()
	bin := t.TempDir()
	for name, script := range commands {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(t.TempDir(), "apps")
	cmd := exec.Command("/bin/sh", "macos/build-app.sh", target)
	cmd.Env = []string{"PATH=" + bin}
	out, err := cmd.CombinedOutput()
	if _, stat := os.Stat(target); !os.IsNotExist(stat) {
		t.Errorf("the refused build wrote %s", target)
	}
	return string(out), err
}

func TestBuildAppSaysWhyItCannotBuild(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	for _, c := range []struct{ system, want string }{
		{"Linux", "build-app: the app is for macOS only; this system is Linux\n"},
		{"Darwin", "build-app: clang is missing; install the Xcode Command Line Tools with: xcode-select --install\n"},
	} {
		out, err := buildApp(t, map[string]string{"uname": "echo " + c.system})
		if err == nil || out != c.want {
			t.Errorf("on %s without clang: %v, %q", c.system, err, out)
		}
	}
	if info, err := os.Stat("macos/build-app.sh"); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("build-app.sh cannot be run: %v", err)
	}
}

// needCommandLineTools skips where the launcher cannot be compiled.
func needCommandLineTools(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("plutil, codesign and the app are checked on macOS only")
	}
	if exec.Command("xcode-select", "-p").Run() != nil {
		t.Skip("the Xcode Command Line Tools are not installed")
	}
}

// builtLauncher builds the app into a temporary folder, twice, and returns its
// program. It skips where the app cannot be built.
func builtLauncher(t *testing.T) string {
	t.Helper()
	needCommandLineTools(t)
	dir := t.TempDir()
	// The second time over the app of the first.
	for range 2 {
		if out, err := exec.Command("macos/build-app.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build-app.sh: %v\n%s", err, out)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("build-app.sh left %v: %v", entries, err)
	}
	app := filepath.Join(dir, "Partition Worker.app")
	if out, err := exec.Command("codesign", "--verify", "--strict", app).CombinedOutput(); err != nil {
		t.Errorf("codesign: %v\n%s", err, out)
	}
	out, err := exec.Command("codesign", "--display", "--verbose=2", app).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "\nIdentifier=io.gravionlabs.partition-worker\n") ||
		!strings.Contains(string(out), "Signature=adhoc") {
		t.Errorf("codesign: %v\n%s", err, out)
	}
	return filepath.Join(app, "Contents", "MacOS", "partition-worker")
}

// status returns the exit status of a command that ran.
func status(t *testing.T, err error) int {
	t.Helper()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	}
	t.Fatal(err)
	return -1
}

func TestThePropertyListsOfMacOSAreValid(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("plutil is on macOS only")
	}
	if out, err := exec.Command("plutil", "-lint", appInfo, appJob).CombinedOutput(); err != nil {
		t.Errorf("plutil: %v\n%s", err, out)
	}
}

func TestTheLauncherEndsWithTheStatusOfItsChild(t *testing.T) {
	launcher := builtLauncher(t)
	for _, c := range []struct {
		args []string
		want int
	}{
		{[]string{"/bin/sh", "-c", `[ "$1" = "a b" ]`, "sh", "a b"}, 0},
		{[]string{"/bin/sh", "-c", "exit 7"}, 7},
		{[]string{"/bin/sh", "-c", "kill -KILL $$"}, 128 + int(syscall.SIGKILL)},
		{[]string{"/nothing/here"}, 71},
		{nil, 64},
	} {
		if got := status(t, exec.Command(launcher, c.args...).Run()); got != c.want {
			t.Errorf("%q: status %d, want %d", c.args, got, c.want)
		}
	}
}

// waitForLine waits until the file has the line.
func waitForLine(t *testing.T, file, line string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		text, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if slices.Contains(strings.Split(string(text), "\n"), line) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no line %q, only %q", line, text)
		}
	}
}

func TestTheLauncherHandsOnEachSignalOnce(t *testing.T) {
	launcher := builtLauncher(t)
	dir := t.TempDir()
	log, end := filepath.Join(dir, "log"), filepath.Join(dir, "end")
	script := `for s in TERM INT HUP; do trap "echo $s >>'$1'" $s; done
[ "$(ps -o pgid= -p $$ | tr -d ' ')" = $$ ] && echo own-group >>"$1"
echo ready >>"$1"
while [ ! -e "$2" ]; do sleep 0.05; done
exit 3`
	cmd := exec.Command(launcher, "/bin/sh", "-c", script, "sh", log, end)
	// A group of its own, as a job of launchd has.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Ends a child that is left after a failure.
		_ = os.WriteFile(end, nil, 0o600)
		_ = cmd.Process.Kill()
	})
	waitForLine(t, log, "ready")
	for _, s := range []struct {
		signal syscall.Signal
		name   string
	}{{syscall.SIGTERM, "TERM"}, {syscall.SIGINT, "INT"}, {syscall.SIGHUP, "HUP"}} {
		// To the whole group, as launchd does: the child is not in it.
		if err := syscall.Kill(-cmd.Process.Pid, s.signal); err != nil {
			t.Fatal(err)
		}
		waitForLine(t, log, s.name)
	}
	if err := os.WriteFile(end, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := status(t, cmd.Wait()); got != 3 {
		t.Errorf("status %d, want 3", got)
	}
	want := "own-group\nready\nTERM\nINT\nHUP\n"
	if got := readFile(t, log); got != want {
		t.Errorf("the child saw %q, want %q", got, want)
	}
}

// signalingSpawn stands in for posix_spawn in the launcher: the signal reaches
// the launcher when the child runs and the launcher does not know it yet.
const signalingSpawn = `#include <signal.h>
#include <spawn.h>
#include <stdlib.h>
#include <unistd.h>

int signaling_spawn(pid_t *pid, const char *path, const posix_spawn_file_actions_t *actions,
                    const posix_spawnattr_t *attributes, char *const argv[], char *const envp[]) {
  int failed = posix_spawn(pid, path, actions, attributes, argv, envp);
  if (!failed) kill(getpid(), atoi(getenv("SIGNAL_AT_SPAWN")));
  return failed;
}
`

func TestTheLauncherLosesNoSignalWhileTheChildStarts(t *testing.T) {
	needCommandLineTools(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "spawn.c")
	if err := os.WriteFile(source, []byte(signalingSpawn), 0o600); err != nil {
		t.Fatal(err)
	}
	object, launcher := filepath.Join(dir, "spawn.o"), filepath.Join(dir, "launcher")
	for _, args := range [][]string{
		{"-c", "-o", object, source},
		{"-Dposix_spawn=signaling_spawn", "-o", launcher, "macos/launcher.c", object},
	} {
		if out, err := exec.Command("clang", append([]string{"-Wall", "-Wextra", "-Werror"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("clang: %v\n%s", err, out)
		}
	}
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP} {
		// A lost signal leaves the child to end by itself, with 0.
		cmd := exec.Command(launcher, "/bin/sleep", "5")
		cmd.Env = append(os.Environ(), "SIGNAL_AT_SPAWN="+strconv.Itoa(int(signal)))
		if got := status(t, cmd.Run()); got != 128+int(signal) {
			t.Errorf("%v: status %d, want %d", signal, got, 128+int(signal))
		}
	}
}
