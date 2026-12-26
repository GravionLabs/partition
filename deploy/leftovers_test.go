package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The tests that start a stack, run with a docker that holds the project of a
// stopped run and stops them soon after: that project is removed first, and a
// removal that fails is reported and lets the test go on. The demo test starts
// its stack through heavyStack as the image test does.
func TestStacksStartAfterTheLeftoversAreRemoved(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	project := "partition-test-" + strconv.Itoa(gone.Process.Pid)
	for _, c := range []struct{ name, test, set, next string }{
		{"image", "TestTheImageRunsTheDispatcherWithCompose", "", "version "},
		{"sign-in", "TestSignInThroughTheStandIn", "PARTITION_STANDIN=1", "compose --project-name partition-standin-test-"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "log")
			script := `#!/bin/sh
echo "$*" >>"$FAKE_LOG"
case "$*" in
info|"compose version") ;;
"ps --all --filter"*) echo "$FAKE_PROJECT" ;;
"ps --all --quiet"*) echo container ;;
"rm "*) echo "it is in use" >&2; exit 1 ;;
"volume "*|"network "*) ;;
*) exit 1 ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^"+c.test+"$", "-test.timeout=2m", "-test.v")
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"FAKE_LOG="+log, "FAKE_PROJECT="+project, "PARTITION_TURN_FILE="+filepath.Join(dir, "turn"), c.set)
			out, _ := cmd.CombinedOutput()
			calls, _ := os.ReadFile(log)
			removal := strings.Index(string(calls), "rm --force --volumes container\n")
			next := strings.Index(string(calls), "\n"+c.next)
			if removal < 0 || next < removal {
				t.Errorf("the leftovers are not removed first:\n%s\n%s", calls, out)
			}
			if !strings.Contains(string(out), "could not remove all of "+project) {
				t.Errorf("the failed removal is not reported:\n%s", out)
			}
		})
	}
}
