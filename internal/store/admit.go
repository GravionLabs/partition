package store

// What a claim is asked with, which of the matching jobs it takes, and whether
// a lease still holds.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// Capabilities is what a worker reports when it asks for a job.
type Capabilities struct {
	FreeSlots int
	Accounts  []protocol.Account
	// Work tells which items are in work and how many may be. The zero value
	// compares no paths and has no limit.
	Work InWork
	// Repos restricts the claim to jobs of these repositories, compared
	// without case; nil is every repository.
	Repos []string
	// Admit is asked about the job that is about to be leased, inside the
	// claim; nil admits every job. A job it refuses is not leased and stays in
	// the queue, and the next one that matches is asked about.
	Admit func(ctx context.Context, repo string, session protocol.Session) error
}

// narrow drops the candidates on a flow version that is gone and those that the limit of open items or a replay run
// holds back and orders the rest by the overlap of their files.
func (s *Store) narrow(ctx context.Context, tx pgx.Tx, work InWork, pauses Pauses, candidates []*candidate) ([]*candidate, error) {
	candidates, err := dropBelow(ctx, tx, work, candidates)
	if err != nil {
		return nil, err
	}
	candidates, err = dropAboveLimit(ctx, tx, work.under(pauses), candidates)
	if err != nil {
		return nil, err
	}
	if candidates, err = s.holdReplays(ctx, tx, candidates); err != nil {
		return nil, err
	}
	return candidates, orderByOverlap(ctx, tx, work, candidates)
}

// pickJob locks the first of the candidates, in their order, that no other
// claim holds and admit does not refuse; false is none.
func pickJob(ctx context.Context, tx pgx.Tx, candidates []*candidate,
	admit func(context.Context, string, protocol.Session) error) (int64, SessionArgs, bool, error) {
	for _, c := range candidates {
		// Another claim may hold the job or have taken it: the next one then.
		var jobID int64
		var rawArgs []byte
		err := tx.QueryRow(ctx, `
			SELECT j.id, j.args FROM river_job j
			WHERE j.id = $1 AND j.state = 'available'
			  AND NOT `+jobItemLeased+`
			FOR UPDATE OF j SKIP LOCKED`, c.job).Scan(&jobID, &rawArgs)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, SessionArgs{}, false, err
		}
		var args SessionArgs
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return 0, SessionArgs{}, false, fmt.Errorf("store: job %d: %w", jobID, err)
		}
		if admit != nil && admit(ctx, args.Repo, args.Session) != nil {
			continue
		}
		return jobID, args, true, nil
	}
	return 0, SessionArgs{}, false, nil
}

// CheckLease says whether a lease of the worker still holds; ErrLeaseLost says
// that it does not.
func (s *Store) CheckLease(ctx context.Context, workerID int64, ref LeaseRef) error {
	now := utc(s.now())
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		_, err := lockLive(ctx, tx, workerID, ref, now)
		return err
	})
}
