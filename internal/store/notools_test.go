package store

import (
	"context"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestAJobWithoutToolsGoesOnlyToAWorkerThatSaysItRunsOne(t *testing.T) {
	e := newEnv(t)
	old := e.worker("owner", "old", []string{repo}, claude(2))
	reg := claude(2)
	reg.Harnesses[0].NoTools = true
	able := e.worker("owner", "new", []string{repo}, reg)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: 1},
			Session: protocol.Session{Role: "writer", Harness: "claude",
				NoTools: &protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if job := e.claim(old, free(2)); job != nil {
		t.Fatalf("a worker that does not say so got job %d", job.JobID)
	}
	job := e.claim(able, free(2))
	if job == nil || job.Session.NoTools == nil || *job.Session.NoTools != (protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}) {
		t.Fatalf("job: %+v", job)
	}
	// Every other job goes to both as before.
	e.enqueue(repo, 2)
	if job := e.claim(old, free(2)); job == nil || job.Item.Number != 2 || job.Session.NoTools != nil {
		t.Fatalf("job: %+v", job)
	}
}

func TestAJobWithoutToolsNoWorkerCanRunHasNoWorker(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "old", []string{repo}, claude(2))
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: 1},
			Session: protocol.Session{Role: "writer", Harness: "claude",
				NoTools: &protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		_, _, queue, err := e.store.judgeQueueTx(ctx, tx, InWork{}, e.clock.Now())
		for _, j := range queue {
			if j.Reason != protocol.WaitNoWorker {
				t.Errorf("reason %q", j.Reason)
			}
		}
		if len(queue) != 1 {
			t.Errorf("%d waiting jobs", len(queue))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
