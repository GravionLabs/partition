package leftovers

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeDocker puts a docker in the path that holds one container, one volume and
// one network per project of the named ones, logs how it is changed, and fails
// the command that starts with fail.
func fakeDocker(t *testing.T, containers, volumes, networks []string, fail string) (changes func() []string) {
	t.Helper()
	dir := t.TempDir()
	for name, projects := range map[string][]string{"ps": containers, "volume": volumes, "network": networks} {
		var text strings.Builder
		for _, p := range projects {
			text.WriteString(p + "\n")
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A list with --quiet answers with the id of the project it filters for.
	script := `#!/bin/sh
case "$1 $2" in
"ps --all") kind=ps ;;
"volume ls") kind=volume ;;
"network ls") kind=network ;;
*) kind= ;;
esac
case "$*" in
"$FAKE_FAIL"*) [ -z "$FAKE_FAIL" ] || { echo "it is in use" >&2; exit 1; } ;;
esac
[ -n "$kind" ] || { echo "$*" >>"$FAKE_DIR/log"; exit; }
case "$*" in
*--quiet*) for last; do :; done; echo "$kind-of-${last#label=com.docker.compose.project=}" ;;
*) while read -r project; do echo "$project"; done <"$FAKE_DIR/$kind" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_FAIL", fail)
	return func() []string {
		log, err := os.ReadFile(filepath.Join(dir, "log"))
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSpace(string(log)), "\n")
	}
}

// goneProcess is the id of a process that ran and ended.
func goneProcess(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(cmd.Process.Pid)
}

func removed(project string) []string {
	return []string{"rm --force --volumes ps-of-" + project, "volume rm volume-of-" + project, "network rm network-of-" + project}
}

func TestRemoveWhatStoppedRunsLeft(t *testing.T) {
	pid := goneProcess(t)
	gate, image, demo := "partition-test-"+pid, "partition-image-test-"+pid+"-17", "partition-demo-test-"+pid+"-18-failed"
	// Each is found by what is left of it, also by that alone.
	changes := fakeDocker(t, []string{gate, gate}, []string{image, gate}, []string{demo}, "")
	var said strings.Builder
	Remove(context.Background(), &said)
	want := slices.Concat(removed(demo), removed(image), removed(gate))
	if got := changes(); !slices.Equal(got, want) {
		t.Errorf("changes = %q, want %q", got, want)
	}
	for _, project := range []string{gate, image, demo} {
		if !strings.Contains(said.String(), "removing the Compose project "+project+"\n") {
			t.Errorf("not said: %s in %q", project, said.String())
		}
	}
}

func TestLeavesRunningAndOtherProjects(t *testing.T) {
	pid, running := goneProcess(t), strconv.Itoa(os.Getpid())
	projects := []string{
		"partition-test-" + running,
		"partition-demo-test-" + running + "-19-pictures",
		// A process of another user.
		"partition-test-1",
		"partition-test-0",
		"partition-test-99999999999999999999",
		"partition",
		"partition-demo",
		"partition-keycloak",
		"partition-screenshots-" + pid + "-4",
		"partition-candidate-" + pid,
		"partition-test-" + pid + "x",
		"partition-test-data",
		"partition-latest-" + pid,
		"partition-contest-" + pid,
		"other-test-" + pid,
		"my-partition-test-" + pid,
		"partition-test-" + pid + "_old",
	}
	changes := fakeDocker(t, projects, projects, projects, "")
	var said strings.Builder
	Remove(context.Background(), &said)
	if got := changes(); got != nil || said.Len() != 0 {
		t.Errorf("changes = %q, said %q", got, said.String())
	}
}

func TestReportsWhatFails(t *testing.T) {
	pid := goneProcess(t)
	first, second := "partition-demo-test-"+pid+"-1", "partition-test-"+pid
	projects := []string{first, second}
	changes := fakeDocker(t, projects, projects, projects, "volume rm volume-of-"+first)
	var said strings.Builder
	Remove(context.Background(), &said)
	// The rest is removed all the same.
	want := slices.Concat(removed(first), removed(second))
	want = slices.Delete(want, 1, 2)
	if got := changes(); !slices.Equal(got, want) {
		t.Errorf("changes = %q, want %q", got, want)
	}
	for _, part := range []string{"could not remove all of " + first, "it is in use"} {
		if !strings.Contains(said.String(), part) {
			t.Errorf("not said: %q in %q", part, said.String())
		}
	}
}

func TestReportsADockerThatDoesNotAnswer(t *testing.T) {
	changes := fakeDocker(t, nil, nil, nil, "ps")
	var said strings.Builder
	Remove(context.Background(), &said)
	if got := changes(); got != nil || !strings.Contains(said.String(), "it is in use") {
		t.Errorf("changes = %q, said %q", got, said.String())
	}
}
