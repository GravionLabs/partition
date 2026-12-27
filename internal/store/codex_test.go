package store

import (
	"context"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// enqueueHarness adds a session job of the harness.
func (e *env) enqueueHarness(number int, harness string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: number},
			Session: protocol.Session{Role: "review", Harness: harness},
		})
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func harnesses(names ...string) Registration {
	reg := Registration{Slots: 4}
	for _, name := range names {
		reg.Harnesses = append(reg.Harnesses, protocol.Harness{Harness: name, Accounts: []string{"personal"}})
	}
	return reg
}

func TestAJobGoesOnlyToAWorkerWithItsHarness(t *testing.T) {
	e := newEnv(t)
	one := e.worker("owner", "one", []string{repo}, harnesses("claude"))
	both := e.worker("owner", "both", nil, harnesses("claude", "codex"))
	e.enqueueHarness(1, "codex")
	if job := e.claim(one, free(1)); job != nil {
		t.Fatalf("a worker without codex took job %d", job.JobID)
	}
	if job := e.claim(both, free(1)); job == nil || job.Session.Harness != "codex" {
		t.Fatalf("the worker with both took %+v", job)
	}
}

func TestALimitOfOneAccountHoldsBackOnlyTheJobsOfItsHarness(t *testing.T) {
	for limited, other := range map[string]string{"claude": "codex", "codex": "claude"} {
		t.Run(limited, func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "mac", []string{repo}, harnesses("claude", "codex"))
			e.enqueueHarness(1, limited)
			e.enqueueHarness(2, other)
			// Both accounts have the same name: the harness tells them apart.
			caps := Capabilities{FreeSlots: 2, Accounts: []protocol.Account{
				{Harness: limited, Account: "personal", AtLimit: true},
				{Harness: other, Account: "personal"},
			}}
			if job := e.claim(w, caps); job == nil || job.Session.Harness != other {
				t.Fatalf("took %+v, want the job of %s", job, other)
			}
			if job := e.claim(w, caps); job != nil {
				t.Fatalf("took the job of %s at its limit", job.Session.Harness)
			}
		})
	}
}

func TestTheUsageOfASessionWithoutACostKeepsItsTokensAndNoCost(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, harnesses("codex"))
	e.enqueueHarness(1, "codex")
	job := e.claim(w, free(1))
	if job == nil {
		t.Fatal("no job")
	}
	tokens := int64(300)
	if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{
		Outcome: protocol.OutcomeSucceeded, Summary: "Done.",
		Usage: &protocol.Usage{Models: []protocol.ModelUsage{{Model: "m", InputTokens: &tokens}}},
	}); err != nil {
		t.Fatal(err)
	}
	var input, cost, modelCost *string
	if err := e.pool.QueryRow(e.ctx, `SELECT payload->'usage'->'models'->0->>'input_tokens', payload->'usage'->>'cost_usd',
		payload->'usage'->'models'->0->>'cost_usd' FROM events WHERE type = $1`, EventJobResult).Scan(&input, &cost, &modelCost); err != nil {
		t.Fatal(err)
	}
	if input == nil || *input != "300" || cost != nil || modelCost != nil {
		t.Errorf("input %v, cost %v, %v", input, cost, modelCost)
	}
}
