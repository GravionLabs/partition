package dispatcher

import (
	"net/http"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/logs/logstest"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestLinesForTheViewerNameTheItem(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	viewer := logstest.New(t)
	shipper, err := logs.New(logs.Options{
		URL: viewer.URL(), Key: logstest.Key, Fingerprint: viewer.Fingerprint(),
		Service: "dispatcher", Terminal: e.server.log.Handler(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(shipper.Close)
	e.server.log = shipper.Logger()

	token := e.worker("owner", "server", 1, repo)
	e.enqueue(42)
	var pulled protocol.PullResponse
	if status := e.call(protocol.PathPull, token, protocol.PullRequest{
		Header: header, FreeSlots: 1, Accounts: []protocol.Account{{Harness: "claude", Account: "personal"}},
	}, &pulled); status != http.StatusOK || pulled.Job == nil {
		t.Fatalf("pull: %d %+v", status, pulled)
	}
	var beat protocol.HeartbeatResponse
	e.call(protocol.PathHeartbeat, token, protocol.HeartbeatRequest{
		Header: header, Lease: protocol.Lease{LeaseID: pulled.Job.LeaseID, FencingToken: pulled.Job.FencingToken},
	}, &beat)
	e.clock.Advance(time.Hour)
	if err := e.server.ExpireOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	shipper.Close()

	job := map[string]string{
		"service": "dispatcher", "worker": "server", "repo": repo, "item": repo + "#42",
		"job": pulled.Job.JobID, "lease": pulled.Job.LeaseID, "role": "writer",
	}
	for _, exchange := range []string{"pull", "heartbeat"} {
		fields := map[string]string{"exchange": exchange}
		for k, v := range job {
			fields[k] = v
		}
		viewer.Want("request", fields)
	}
	viewer.Want("lease expired", job)
	for _, unwanted := range []string{"item=", "service=", "role="} {
		if got := e.log.lines(unwanted, `msg="lease expired"`); len(got) != 0 {
			t.Errorf("the terminal shows %s: %v", unwanted, got)
		}
	}
}
