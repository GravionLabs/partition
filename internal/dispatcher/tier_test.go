package dispatcher

import (
	"context"
	"net/http"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAPullLogsThatAJobOnFastRunsOnStandard(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.worker("owner", "laptop", 1, repo)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{
			User: "owner", Item: store.ItemRef{Repo: repo, Number: 42},
			Session: protocol.Session{Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
				Tier: protocol.TierFast, Harness: "claude", ResultSchema: protocol.ResultPullRequest},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var pulled protocol.PullResponse
	if status := e.call(protocol.PathPull, token, protocol.PullRequest{
		Header: header, FreeSlots: 1, Accounts: []protocol.Account{},
	}, &pulled); status != http.StatusOK || pulled.Job == nil || pulled.Job.Session.Tier != protocol.TierStandard {
		t.Fatalf("pull: %d %+v", status, pulled.Job)
	}
	if got := e.log.lines("the worker has no tier fast, the session runs on standard", repo+"#42", pulled.Job.JobID, "worker=laptop"); len(got) != 1 {
		t.Errorf("log lines: %q", got)
	}
}
