// Package leftovers removes what test runs that stopped left behind: a test run
// that is killed, or stopped for the time limit of go test, does not run its
// cleanup, and the containers of its Compose projects stay.
package leftovers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// testProject is the name of a Compose project of a test run, partition-*test-
// followed by the id of its process and what the test adds. It is exact, since
// what matches is removed with its data.
var testProject = regexp.MustCompile(`^partition-(?:[a-z]+-)*test-([0-9]+)(?:-[a-z0-9]+)*$`)

const label = "com.docker.compose.project"

// limit keeps a docker that hangs from taking the time of the tests.
const limit = 2 * time.Minute

// Remove removes the containers, volumes and networks of the test projects whose
// process no longer runs on this machine, and says on say what it removes. What
// fails is said there too and is no error: the tests run all the same.
func Remove(ctx context.Context, say io.Writer) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	report := func(err error) {
		fmt.Fprintf(say, "leftovers of stopped test runs: %v\n", err)
	}

	// A project may have nothing but a volume or a network left.
	var projects []string
	for _, list := range [][]string{{"ps", "--all"}, {"volume", "ls"}, {"network", "ls"}} {
		names, err := docker(ctx, append(list, "--filter", "label="+label, "--format", `{{.Label "`+label+`"}}`)...)
		if err != nil {
			report(err)
		}
		projects = append(projects, names...)
	}
	slices.Sort(projects)
	for _, project := range slices.Compact(projects) {
		if !stopped(project) {
			continue
		}
		fmt.Fprintf(say, "leftovers of stopped test runs: removing the Compose project %s\n", project)
		// Containers first: they hold the volumes and the networks.
		for _, kind := range []struct{ list, remove []string }{
			{[]string{"ps", "--all"}, []string{"rm", "--force", "--volumes"}},
			{[]string{"volume", "ls"}, []string{"volume", "rm"}},
			{[]string{"network", "ls"}, []string{"network", "rm"}},
		} {
			ids, err := docker(ctx, append(kind.list, "--quiet", "--filter", "label="+label+"="+project)...)
			if err == nil && len(ids) > 0 {
				_, err = docker(ctx, append(kind.remove, ids...)...)
			}
			if err != nil {
				report(fmt.Errorf("could not remove all of %s: %w", project, err))
			}
		}
	}
}

// stopped says whether project is of a test run whose process is gone. In doubt
// it is not: a process of another user counts as running.
func stopped(project string) bool {
	match := testProject.FindStringSubmatch(project)
	if match == nil {
		return false
	}
	pid, err := strconv.Atoi(match[1])
	// 0 is no process: signalling it means the group of the caller.
	if err != nil || pid <= 0 {
		return false
	}
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// docker runs docker and returns the lines it prints.
func docker(ctx context.Context, args ...string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = time.Second
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.Fields(string(out)), nil
}
