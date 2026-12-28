package store

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// hasTier reports whether a worker with the registered harnesses has a tier for
// one of them. A worker of an older version may name none.
func hasTier(registered []byte, harness, tier string) (bool, error) {
	harnesses, err := registeredHarnesses(registered)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(harnesses, func(h protocol.Harness) bool {
		return h.Harness == harness && slices.Contains(h.Tiers, tier)
	}), nil
}

// fallBackTx gives a leased job on the tier fast the tier standard when its
// worker has no fast, so that no job waits for one. The job row says what runs.
func fallBackTx(ctx context.Context, tx pgx.Tx, job *ClaimedJob, registered []byte) error {
	if job.Session.Tier != protocol.TierFast {
		return nil
	}
	has, err := hasTier(registered, job.Session.Harness, protocol.TierFast)
	if err != nil || has {
		return err
	}
	job.Session.Tier, job.FellBack = protocol.TierStandard, true
	_, err = tx.Exec(ctx, `UPDATE river_job SET args = jsonb_set(args, '{session,tier}', to_jsonb($2::text)) WHERE id = $1`,
		job.JobID, job.Session.Tier)
	return err
}

// leasedPayload is the payload of job.leased.
func leasedPayload(job *ClaimedJob, worker string, args SessionArgs) ([]byte, error) {
	leased := map[string]any{
		"job": job.JobID, "lease": job.LeaseRef.LeaseID, "fencing_token": job.LeaseRef.FencingToken,
		"user": job.User, "worker": worker, "expires_at": job.ExpiresAt,
	}
	if job.Session.Tier != "" {
		leased["tier"] = job.Session.Tier
	}
	if args.PromptVersion != 0 {
		leased["prompt_version"] = args.PromptVersion
	}
	if len(args.PartVersions) != 0 {
		leased["part_versions"] = args.PartVersions
	}
	return json.Marshal(leased)
}
