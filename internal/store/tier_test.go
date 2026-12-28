package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// enqueueOn adds a claude session job on a tier.
func (e *env) enqueueOn(tier string, number int) int64 {
	e.t.Helper()
	var id int64
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) (err error) {
		id, err = e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: number},
			Session: protocol.Session{Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
				Tier: tier, Harness: "claude", ResultSchema: protocol.ResultPullRequest},
		})
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// withTiers is a claude worker that names tiers.
func withTiers(tiers ...string) Registration {
	reg := claude(4)
	reg.Harnesses[0].Tiers = tiers
	return reg
}

func TestAJobWithoutAWorkerOfItsTierRunsOnStandard(t *testing.T) {
	for name, c := range map[string]struct {
		tiers    []string
		asked    string
		runs     string
		fellBack bool
	}{
		"fast, and the worker has it":           {[]string{"fast", "standard"}, "fast", "fast", false},
		"fast, and the worker lacks it":         {[]string{"standard", "strong"}, "fast", "standard", true},
		"fast, and the worker names no tier":    {nil, "fast", "standard", true},
		"another tier the worker does not name": {[]string{"standard"}, "strong", "strong", false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "laptop", []string{repo}, withTiers(c.tiers...))
			id := e.enqueueOn(c.asked, 1)
			job := e.claim(w, free(1))
			if job == nil || job.JobID != id || job.Session.Tier != c.runs || job.FellBack != c.fellBack {
				t.Fatalf("job %+v, want one on %s", job, c.runs)
			}
			// The report reads the job, the page of the item the event.
			var ran string
			var raw []byte
			if err := e.pool.QueryRow(e.ctx, `SELECT j.args->'session'->>'tier', v.payload
				FROM river_job j, events v WHERE v.type = 'job.leased'`).Scan(&ran, &raw); err != nil {
				t.Fatal(err)
			}
			if ran != c.runs {
				t.Errorf("the job says %s, want %s", ran, c.runs)
			}
			var leased struct {
				Tier string `json:"tier"`
			}
			if err := json.Unmarshal(raw, &leased); err != nil || leased.Tier != c.runs {
				t.Errorf("job.leased %s: %v, want the tier %s", raw, err, c.runs)
			}
		})
	}
}
