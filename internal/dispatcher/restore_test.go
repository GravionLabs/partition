package dispatcher

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// A worker that runs on across a restore asks with a lease of before it. The
// restored dispatcher gave its number and that of its job to the same worker
// again, for a job with another shape of result.
func TestALeaseFromBeforeARestoreIsLostInEveryExchange(t *testing.T) {
	t.Parallel()
	tokens := Options{SessionTokens: func(context.Context, string, string, string) (protocol.SessionToken, error) {
		return protocol.SessionToken{Token: "ghs_1", ExpiresAt: start}, nil
	}}
	first := newEnv(t, Options{})
	mac := first.worker("owner", "mac", 1, repo)
	first.http.Close()
	first.pool.Close()
	restored, goesOn := envOn(t, storetest.Copy(t, first.url), tokens), envOn(t, first.url, tokens)

	goesOn.enqueueRole(1, "implement", protocol.ResultPullRequest)
	old := goesOn.pull(mac, 1)
	restored.enqueueRole(2, "review", protocol.ResultVerdict)
	again := restored.pull(mac, 1)
	if old == nil || again == nil || old.LeaseID != again.LeaseID || old.JobID != again.JobID {
		t.Fatalf("jobs %+v and %+v, want one lease and one job number twice", old, again)
	}

	if resp := heartbeat(restored, mac, leaseOf(old)); resp.Status != protocol.StatusLeaseLost {
		t.Errorf("heartbeat: %+v, want lease_lost", resp)
	}
	var events protocol.EventsResponse
	restored.call(protocol.PathEvents, mac, protocol.EventsRequest{Header: header, Lease: leaseOf(old), Events: []protocol.EventEntry{
		{ID: "1", Event: json.RawMessage(`{"v":1,"seq":1,"ts":"2030-01-02T10:00:05Z","run":"01JFG0000000000000000000A1","type":"step.started","tone":"info","step":{"name":"test"}}`)},
	}}, &events)
	if events.Status != protocol.StatusLeaseLost {
		t.Errorf("events: %+v, want lease_lost", events)
	}
	if _, resp, _ := restored.newToken(mac, leaseOf(old), old.JobID); resp.Status != protocol.StatusLeaseLost || resp.GitHubToken != nil {
		t.Errorf("token: status %q, want lease_lost", resp.Status)
	}
	// Its result has the shape of its own job, not that of the job now.
	var result protocol.ResultResponse
	status := restored.call(protocol.PathResult, mac, protocol.ResultRequest{Header: header, Lease: leaseOf(old),
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(prResult), Summary: "Done."}, &result)
	if status != http.StatusConflict || result.Status != protocol.StatusLeaseLost {
		t.Errorf("result: %d %+v, want 409 lease_lost", status, result)
	}

	if resp := heartbeat(restored, mac, leaseOf(again)); resp.Status != protocol.StatusOK {
		t.Errorf("heartbeat of the new lease: %+v, want ok", resp)
	}
}
