package dispatcher

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// deployer registers a worker of owner that deploys repo.
func deployer(t *testing.T, side *env, name string) string {
	t.Helper()
	token := side.token("owner", name, repo)
	var resp protocol.RegisterResponse
	if status := side.call(protocol.PathRegister, token, protocol.RegisterRequest{
		Header: header, Name: name, Tags: []string{}, Slots: 1, Deploys: []string{repo},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}},
	}, &resp); status != http.StatusOK || !resp.Accepted {
		t.Fatalf("register: %d %+v", status, resp)
	}
	return token
}

func takeDeployment(t *testing.T, side *env, token string) *protocol.Deployment {
	t.Helper()
	var resp protocol.DeployResponse
	if status := side.call(protocol.PathDeploy, token, protocol.DeployRequest{
		Header: header, Repos: []protocol.DeployRepo{{Repo: repo, TimeLimitSeconds: 600}},
	}, &resp); status != http.StatusOK {
		t.Fatalf("deploy: %d", status)
	}
	return resp.Deployment
}

func endDeployment(t *testing.T, side *env, token string, id int64, outcome, output string) protocol.LeaseStatus {
	t.Helper()
	var resp protocol.DeployResultResponse
	if status := side.call(protocol.PathDeployResult, token, protocol.DeployResultRequest{
		Header: header, ID: id, Outcome: outcome, Output: output,
	}, &resp); status != http.StatusOK {
		t.Fatalf("deploy result: %d", status)
	}
	return resp.Status
}

// publish ends the release of merged as released with the version.
func publish(e *releaseEnv, sha, version string) {
	e.t.Helper()
	e.host.SetReleaseRun(repo, sha, flow.ReleaseRunRead{Run: deployRun(90, 1, e), Status: "completed", Conclusion: "success",
		Version: version, URL: "https://github.example/releases/tag/" + version})
	if item, _ := e.later(flow.ReleaseRunWait); item.Step != flow.StepReleased {
		e.t.Fatalf("not released: %s", item.Step)
	}
}

func deploymentEvents(e *releaseEnv, typ string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1`, typ)
}

func TestAReleasedReleaseIsDeployedOnceByAWorkerThatAnnouncesTheRepository(t *testing.T) {
	t.Parallel()
	e, sha := merged(t)
	side := e.readSide()
	token := deployer(t, side, "server")
	other := side.worker("owner", "laptop", 1, repo)
	if d := takeDeployment(t, side, token); d != nil {
		t.Fatalf("a deployment before the release: %+v", d)
	}
	publish(e, sha, "v1.4.0")
	e.restart()
	e.react()
	if n := deploymentEvents(e, store.EventDeploymentRequested); n != 1 {
		t.Fatalf("%d requests", n)
	}
	// A worker that names nothing to deploy pulls sessions only, and none exists.
	if job := side.pull(other, 1); job != nil {
		t.Fatalf("a session for a deployment: %+v", job)
	}
	d := takeDeployment(t, side, token)
	if d == nil || d.Version != "v1.4.0" || d.Repo != repo {
		t.Fatalf("%+v", d)
	}
	// A restart of the worker or a second one does not get it again.
	if again := takeDeployment(t, side, token); again != nil {
		t.Fatalf("given twice: %+v", again)
	}
	if status := endDeployment(t, side, other, d.ID, protocol.DeploySucceeded, ""); status != protocol.StatusLeaseLost {
		t.Errorf("another worker ended it: %s", status)
	}
	for range 2 {
		if status := endDeployment(t, side, token, d.ID, protocol.DeploySucceeded, ""); status != protocol.StatusOK {
			t.Fatalf("result: %s", status)
		}
	}
	// A restart of the dispatcher, as a new server on the store.
	side = e.readSide()
	if again := takeDeployment(t, side, token); again != nil {
		t.Fatalf("a finished deployment again: %+v", again)
	}
	if n := deploymentEvents(e, store.EventDeploymentSucceeded); n != 1 {
		t.Errorf("%d successes", n)
	}
	if n := e.count(`SELECT count(*) FROM river_job`); n != 0 {
		t.Errorf("%d session jobs", n)
	}
	state := readState(mustState(e), e.clock.Now())
	if len(state.Releases) != 1 || state.Releases[0].Deployment == nil || state.Releases[0].Deployment.State != "succeeded" {
		t.Errorf("the state: %+v", state.Releases)
	}
}

func mustState(e *releaseEnv) store.State {
	e.t.Helper()
	st, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, store.InWork{})
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func TestAReleaseOfARepositoryNobodyDeploysChangesNothing(t *testing.T) {
	t.Parallel()
	e, sha := merged(t)
	side := e.readSide()
	side.worker("owner", "server", 1, repo)
	publish(e, sha, "v1.4.0")
	if n := e.count(`SELECT count(*) FROM events WHERE type LIKE 'deployment.%'`) + e.count(`SELECT count(*) FROM deployments`); n != 0 {
		t.Errorf("%d deployments", n)
	}
}

func TestOnlyAPersonRunsAFailedDeploymentAgain(t *testing.T) {
	t.Parallel()
	e, sha := merged(t)
	side := e.readSide()
	token := deployer(t, side, "server")
	publish(e, sha, "v1.4.0")
	d := takeDeployment(t, side, token)
	if _, err := e.store.RetryDeployment(e.ctx, repo); err == nil {
		t.Error("retried a running one")
	}
	endDeployment(t, side, token, d.ID, protocol.DeployFailed, "no space left")
	e.clock.Advance(time.Hour)
	if again := takeDeployment(t, side, token); again != nil {
		t.Fatalf("run again by itself: %+v", again)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'output' = 'no space left'`, store.EventDeploymentFailed); n != 1 {
		t.Errorf("%d failures with the output", n)
	}
	if _, err := e.store.RetryDeployment(e.ctx, repo); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(time.Second)
	again := takeDeployment(t, side, token)
	if again == nil || again.ID != d.ID {
		t.Fatalf("%+v", again)
	}
	// The worker does not answer: it fails, and a late answer still counts.
	if err := e.store.ExpireDeployments(e.ctx, e.clock.Now().Add(16*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, err := e.store.LatestDeployment(e.ctx, repo); err != nil || got.State != store.DeploymentFailed {
		t.Fatalf("%+v %v", got, err)
	}
	if status := endDeployment(t, side, token, d.ID, protocol.DeployTimedOut, ""); status != protocol.StatusOK {
		t.Errorf("late result: %s", status)
	}
	if got, _ := e.store.LatestDeployment(e.ctx, repo); !strings.Contains(got.Reason, "timed out") {
		t.Errorf("reason %q", got.Reason)
	}
}

func TestAFailedDeploymentIsToldOnceAndASucceededOneIsNot(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	token := deployer(t, e.env, "server")
	deploy := func(number int, outcome, output string) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.RequestDeploymentTx(ctx, tx, store.ItemRef{Repo: repo, Number: number, Kind: store.KindRelease},
				"v"+strconv.Itoa(number))
		}); err != nil {
			t.Fatal(err)
		}
		d := takeDeployment(t, e.env, token)
		if d == nil {
			t.Fatal("no deployment")
		}
		if status := endDeployment(t, e.env, token, d.ID, outcome, output); status != protocol.StatusOK {
			t.Fatalf("result: %s", status)
		}
	}
	deploy(101, protocol.DeploySucceeded, "")
	e.expect()
	deploy(102, protocol.DeployFailed, "no space left")
	e.once()
	// The whole message: it names the repository and carries no output.
	if len(e.sender.sent) != 1 || e.sender.sent[0] != notify.Deploy(repo) || e.sender.sent[0].Reason != "deploy_failed" {
		t.Fatalf("sent %+v", e.sender.sent)
	}
	e.sender.take()
	e.expect()
	e.restart()
	e.expect()
}

func TestOneDeploymentOfARepositoryRunsAndOnlyTheNewestThatWaits(t *testing.T) {
	t.Parallel()
	e, _ := merged(t)
	side := e.readSide()
	first, second := deployer(t, side, "server"), deployer(t, side, "laptop")
	request := func(number int) {
		t.Helper()
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.RequestDeploymentTx(ctx, tx, store.ItemRef{Repo: repo, Number: number, Kind: store.KindRelease},
				"v"+strconv.Itoa(number))
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	request(101)
	running := takeDeployment(t, side, first)
	request(102)
	request(103)
	if d := takeDeployment(t, side, second); d != nil {
		t.Fatalf("a second one beside the running: %+v", d)
	}
	endDeployment(t, side, first, running.ID, protocol.DeploySucceeded, "")
	if d := takeDeployment(t, side, second); d == nil || d.Version != "v103" {
		t.Fatalf("not the newest: %+v", d)
	}
	if n := deploymentEvents(e, store.EventDeploymentSuperseded); n != 1 {
		t.Errorf("%d superseded", n)
	}
}
