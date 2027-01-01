package worker

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheDeployCommandsOfTheConfigurationAreChecked(t *testing.T) {
	t.Parallel()
	document := smallestDocument(t)
	c, err := loadDocument(t, document)
	if err != nil {
		t.Fatal(err)
	}
	if c.Deploy != nil || c.deployedRepos() != nil {
		t.Errorf("deploys without an entry: %v", c.Deploy)
	}
	document["deploy"] = map[string]any{"acme/shop": map[string]any{"command": []any{"deploy", "now"}}}
	if c, err = loadDocument(t, document); err != nil {
		t.Fatal(err)
	}
	want := []protocol.DeployRepo{{Repo: "acme/shop", TimeLimitSeconds: 1800}}
	if !slices.Equal(c.deployedRepos(), want) {
		t.Errorf("%+v", c.deployedRepos())
	}
	for name, deploy := range map[string]map[string]any{
		"no repository": {"shop": map[string]any{"command": []any{"deploy"}}},
		"no command":    {"acme/shop": map[string]any{}},
		"a shell line":  {"acme/shop": map[string]any{"command": "deploy now"}},
		"a long limit":  {"acme/shop": map[string]any{"command": []any{"deploy"}, "time_limit": "25h"}},
		"twice": {"acme/shop": map[string]any{"command": []any{"deploy"}},
			"Acme/Shop": map[string]any{"command": []any{"deploy"}}},
	} {
		document["deploy"] = deploy
		if _, err := loadDocument(t, document); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

func deploying(command []string, limit time.Duration) *Worker {
	return &Worker{config: Config{Deploy: map[string]Deploy{"acme/shop": {Command: command, TimeLimit: Duration(limit)}}}}
}

func TestADeployCommandGetsTheVersionAndRunsWithoutAShell(t *testing.T) {
	t.Setenv("PARTITION_DATABASE_URL", "postgres://secret")
	t.Setenv("PARTITION_VERSION", "old")
	out := filepath.Join(t.TempDir(), "out")
	// The script is an argument of the program; $0 and $1 are the ones after
	// it, and no shell of the worker expands them.
	w := deploying([]string{"sh", "-c", `printf '%s|%s|%s' "$PARTITION_VERSION" "$PARTITION_DATABASE_URL" "$1" > "$0"`,
		out, "$(id);x"}, time.Minute)
	got := w.runDeploy(t.Context(), protocol.Deployment{ID: 1, Repo: "Acme/Shop", Version: "v1.4.0"})
	if got.Outcome != protocol.DeploySucceeded || got.Output != "" {
		t.Fatalf("%+v", got)
	}
	written, err := os.ReadFile(out)
	if err != nil || string(written) != "v1.4.0||$(id);x" {
		t.Errorf("%q %v", written, err)
	}
}

func TestADeploymentThatFailsOrRunsTooLongSaysHowItsOutputEnded(t *testing.T) {
	t.Parallel()
	d := protocol.Deployment{ID: 1, Repo: "acme/shop", Version: "v1"}
	got := deploying([]string{"sh", "-c", `head -c 100000 /dev/zero | tr '\0' a; echo the end >&2; exit 3`}, time.Minute).
		runDeploy(t.Context(), d)
	if got.Outcome != protocol.DeployFailed || !strings.HasSuffix(got.Output, "the end\n") ||
		len(got.Output) > protocol.MaxDeployOutput || !strings.Contains(got.Reason, "exit status 3") {
		t.Errorf("%s %q %d", got.Outcome, got.Reason, len(got.Output))
	}
	got = deploying([]string{"sh", "-c", "sleep 30"}, 100*time.Millisecond).runDeploy(t.Context(), d)
	if got.Outcome != protocol.DeployTimedOut {
		t.Errorf("%+v", got)
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	got = deploying([]string{"sh", "-c", "sleep 30"}, time.Minute).runDeploy(stopped, d)
	if got.Outcome != protocol.DeployFailed || got.Reason != "the worker stopped" {
		t.Errorf("%+v", got)
	}
	if got = deploying([]string{"true"}, time.Minute).runDeploy(t.Context(), protocol.Deployment{Repo: "acme/shop", Version: "-x y"}); got.Outcome != protocol.DeployFailed {
		t.Errorf("a version no command may get: %+v", got)
	}
}

func TestASessionGetsNothingOfTheDeployment(t *testing.T) {
	t.Parallel()
	taken, _ := Inherit{All: true}.split([]string{"PARTITION_VERSION=v1", "HOME=/h"})
	if !slices.Equal(taken, []string{"HOME=/h"}) {
		t.Errorf("%q", taken)
	}
}

func TestAWorkerRunsADeploymentWithoutASession(t *testing.T) {
	f := newFixture(t)
	d, w := f.dispatcher, f.worker
	d.deployment = &protocol.Deployment{ID: 7, Repo: "acme/shop", Version: "v2"}
	out := filepath.Join(t.TempDir(), "out")
	w.config.Deploy = map[string]Deploy{"acme/shop": {
		Command: []string{"sh", "-c", `printf %s "$PARTITION_VERSION" >> "$0"`, out}, TimeLimit: Duration(time.Minute),
	}}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx, nil) }()
	waitFor(t, "deployment", func() bool {
		var ended bool
		d.snapshot(func() { ended = len(d.deployed) == 1 && d.deployRequests > 2 })
		return ended
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	d.snapshot(func() {
		if d.deployed[0].ID != 7 || d.deployed[0].Outcome != protocol.DeploySucceeded {
			t.Errorf("%+v", d.deployed[0])
		}
		if !slices.Equal(d.registrations[0].Deploys, []string{"acme/shop"}) {
			t.Errorf("registered %v", d.registrations[0].Deploys)
		}
		// No session: no job, so no event and no result of one.
		if len(d.results) != 0 || len(d.batches) != 0 {
			t.Errorf("a session ran: %d results, %d batches", len(d.results), len(d.batches))
		}
	})
	if written, err := os.ReadFile(out); err != nil || string(written) != "v2" {
		t.Errorf("%q %v", written, err)
	}
}

func TestAWorkerThatDeploysEndsWhenItsTokenIsRefused(t *testing.T) {
	f := newFixture(t)
	f.dispatcher.revoked = true
	f.worker.config.Deploy = map[string]Deploy{"acme/shop": {Command: []string{"true"}, TimeLimit: Duration(time.Minute)}}
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(t.Context(), nil) }()
	select {
	case err := <-done:
		if !hasStatus(err, http.StatusUnauthorized) {
			t.Errorf("%v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the worker did not end")
	}
}
