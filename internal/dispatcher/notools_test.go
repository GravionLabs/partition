package dispatcher

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAJobWithoutToolsCarriesNoTokenAndGetsNone(t *testing.T) {
	t.Parallel()
	e, github := newTokenEnv(t)
	worker := e.worker("owner", "laptop", 1, repo)
	// The worker says that it runs one.
	e.post(protocol.PathRegister, worker, protocol.RegisterRequest{Header: header, Name: "laptop", Tags: []string{}, Slots: 1,
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}, NoTools: true}}})
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{
			User: "owner", Item: store.ItemRef{Repo: repo, Number: 1},
			Session: protocol.Session{Role: "writer", Prompt: "Judge it.", Ref: "main", Base: "main", Tier: "standard",
				Harness: "claude", ResultSchema: protocol.ResultReportCheck,
				NoTools: &protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, data := e.post(protocol.PathPull, worker, protocol.PullRequest{Header: header, FreeSlots: 1, Accounts: []protocol.Account{}})
	var resp protocol.PullResponse
	if err := protocol.Decode(data, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Job == nil || resp.Job.Session.NoTools == nil || strings.Contains(string(data), "github_token") {
		t.Fatalf("pull: %s", data)
	}
	if status, _, body := e.newToken(worker, leaseOf(resp.Job), resp.Job.JobID); status != http.StatusNotFound {
		t.Errorf("status %d %s", status, body)
	}
	github.set(func() {
		if github.tokens != 0 {
			t.Errorf("%d tokens were asked of GitHub", github.tokens)
		}
	})
}

func TestASessionOfAFlowKeepsWhatItAsksFor(t *testing.T) {
	t.Parallel()
	limits := &protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}
	got := sessionOf(flow.Job{Role: "r", Prompt: "p", Ref: "main", Base: "main", Tier: "t", Harness: "claude",
		Model: "m", ResultSchema: protocol.ResultReportCheck, NoTools: limits})
	want := protocol.Session{Role: "r", Prompt: "p", Ref: "main", Base: "main", Tier: "t", Harness: "claude",
		Model: "m", ResultSchema: protocol.ResultReportCheck, NoTools: limits}
	if got != want {
		t.Errorf("session %+v", got)
	}
}
