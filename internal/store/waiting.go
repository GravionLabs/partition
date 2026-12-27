package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// waitReasons are the reasons of a job by how far the furthest of the workers
// that may serve it gets through the rules of the claim.
var waitReasons = []string{
	protocol.WaitNoWorkerSeen, protocol.WaitNoWorkerWithTags, protocol.WaitNoFreeSlot,
	protocol.WaitAccountsAtLimit, protocol.WaitSlotLimit, protocol.WaitQueued,
}

// waitReasonsTx sets the reason of each waiting job: why no worker takes it,
// the first of the protocol.Wait codes that applies. A pause comes before all,
// then a limit for the cost of the day, days, with its scope, then a user who is
// switched off and a repository that is not granted to the user.
// Otherwise it judges the workers of
// the job's user that are not revoked, by what the claim asks of them and what
// they last reported. A harness no worker left runs counts as its accounts at their limit. What only
// a pull says, the repositories it is restricted to, is not known here.
func (s *Store) waitReasonsTx(ctx context.Context, tx pgx.Tx, jobs []WaitingJob, pauses Pauses, days CostDays, now time.Time) error {
	ids := make([]int64, len(jobs))
	byID := map[int64]*WaitingJob{}
	for i := range jobs {
		ids[i], byID[jobs[i].JobID] = jobs[i].JobID, &jobs[i]
		jobs[i].Reason = protocol.WaitNoWorker
	}
	if err := rightReasonsTx(ctx, tx, ids, byID); err != nil {
		return err
	}
	limits, err := slotLimitsTx(ctx, tx, now)
	if err != nil {
		return err
	}
	schedules, err := schedulesTx(ctx, tx)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT j.id, j.args->'session'->>'harness', j.args->'session'->'no_tools' IS NOT NULL, w.last_seen, `+needsMet("w.tags")+`, w.slots,
			(SELECT count(*) FROM leases l WHERE l.worker_id = w.id AND l.released_at IS NULL),
			w.harnesses, w.accounts_at_limit, w.id, ju.name, w.name
		FROM river_job j
		JOIN users ju ON ju.name = j.args->>'user'
		JOIN workers w ON w.user_id = ju.id AND w.revoked_at IS NULL
		WHERE j.id = ANY($1) AND ju.disabled_at IS NULL AND `+repoGranted("w.user_id"), ids)
	if err != nil {
		return err
	}
	furthest := map[int64]int{}
	var (
		workerID              int64
		id                    int64
		harness               string
		lastSeen              *time.Time
		bare                  bool
		tagged                bool
		slots, live           int
		user, worker          string
		harnesses, rawAtLimit []byte
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &harness, &bare, &lastSeen, &tagged, &slots, &live, &harnesses, &rawAtLimit, &workerID, &user, &worker}, func() error {
		// A worker that cannot run the job is as none for it.
		if bare {
			able, err := noToolsHarnesses(harnesses)
			if err != nil || !slices.Contains(able, harness) {
				return err
			}
		}
		atLimit, err := stillAtLimit(rawAtLimit, now)
		if err != nil {
			return err
		}
		usable, err := usableHarnesses(harnesses, atLimit)
		if err != nil {
			return err
		}
		stage := 0
		switch {
		case lastSeen == nil || now.Sub(*lastSeen) > protocol.WorkerSilentAfter:
		case !tagged:
			stage = 1
		case !hasFreeSlot(live, slots):
			stage = 2
		case !slices.Contains(usable, harness):
			stage = 3
		case !hasFreeSlot(live, allowedSlots(slots, holding(schedules[WorkerName{user, worker}], limits[workerID], now))):
			stage = 4
		default:
			stage = 5
		}
		// Full or not, this worker takes it once it has a free slot.
		if stage > 1 && slices.Contains(usable, harness) {
			byID[id].takeable = true
		}
		furthest[id] = max(furthest[id], stage)
		byID[id].Reason = waitReasons[furthest[id]]
		return nil
	})
	for i := range jobs {
		if _, paused := pauses.Covering(jobs[i].Item.Repo); paused {
			jobs[i].Reason, jobs[i].takeable = protocol.WaitPaused, false
		} else if scope := days.Reached(jobs[i].Item.Repo, jobs[i].User); scope != "" {
			jobs[i].Reason, jobs[i].CostScope, jobs[i].takeable = protocol.WaitCostLimit, scope, false
		}
	}
	return err
}

// limitReasonsTx sets the reason of the jobs the limit of open items of their
// repository or a pause of new items holds back. What a person has to change first, a pause, the limit
// for the cost of the day or a missing right, stays the reason.
func limitReasonsTx(ctx context.Context, tx pgx.Tx, work InWork, jobs []WaitingJob) error {
	items := make([]ItemRef, len(jobs))
	for i, j := range jobs {
		items[i] = j.Item
	}
	held, err := aboveLimitTx(ctx, tx, work, items)
	if err != nil {
		return err
	}
	for i, j := range jobs {
		switch j.Reason {
		case protocol.WaitPaused, protocol.WaitCostLimit, protocol.WaitUserDisabled, protocol.WaitNotGranted:
		default:
			if held[j.Item] {
				jobs[i].Reason, jobs[i].takeable = protocol.WaitOpenItemsLimit, false
				if _, paused := work.pauses.CoveringNewItems(j.Item.Repo); paused {
					jobs[i].Reason = protocol.WaitPaused
				}
			}
		}
	}
	return nil
}

// rightReasonsTx sets the reason of the jobs whose user lacks the right to
// them.
func rightReasonsTx(ctx context.Context, tx pgx.Tx, ids []int64, byID map[int64]*WaitingJob) error {
	rows, err := tx.Query(ctx, `
		SELECT j.id, u.disabled_at IS NOT NULL
		FROM river_job j JOIN users u ON u.name = j.args->>'user'
		WHERE j.id = ANY($1) AND (u.disabled_at IS NOT NULL OR NOT `+repoGranted("u.id")+`)`, ids)
	if err != nil {
		return err
	}
	var id int64
	var disabled bool
	_, err = pgx.ForEachRow(rows, []any{&id, &disabled}, func() error {
		byID[id].Reason = protocol.WaitNotGranted
		if disabled {
			byID[id].Reason = protocol.WaitUserDisabled
		}
		return nil
	})
	return err
}

// stillAtLimit returns the accounts a worker reported at their limit whose
// limit is not over.
func stillAtLimit(raw []byte, now time.Time) ([]protocol.Account, error) {
	var accounts []protocol.Account
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return nil, fmt.Errorf("store: accounts at their limit: %w", err)
	}
	out := []protocol.Account{}
	for _, a := range accounts {
		if a.ResetsAt == nil || a.ResetsAt.After(now) {
			out = append(out, a)
		}
	}
	return out, nil
}

// queueTx judges every waiting job, also those the reader may not see, as their
// places are counted among all jobs of a user: each has its reason and, when a
// worker can take it once a slot is free, its place.
func (s *Store) queueTx(ctx context.Context, tx pgx.Tx, work InWork, pauses Pauses, days CostDays, now time.Time) (map[int64]WaitingJob, error) {
	rows, err := tx.Query(ctx, `
		SELECT j.id, j.args->>'repo', (j.args->>'number')::integer, `+jobItemKind+`, j.args->>'user' FROM river_job j WHERE j.kind = $1 AND j.state = 'available'`, JobKind)
	if err != nil {
		return nil, err
	}
	jobs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaitingJob, error) {
		var j WaitingJob
		err := row.Scan(&j.JobID, &j.Item.Repo, &j.Item.Number, &j.Item.Kind, &j.User)
		return j, err
	})
	if err != nil {
		return nil, err
	}
	if err := s.waitReasonsTx(ctx, tx, jobs, pauses, days, now); err != nil {
		return nil, err
	}
	if err := limitReasonsTx(ctx, tx, work.under(pauses), jobs); err != nil {
		return nil, err
	}
	if err := holdReplayPlacesTx(ctx, tx, jobs); err != nil {
		return nil, err
	}
	var takeable []int64
	for _, j := range jobs {
		if j.takeable {
			takeable = append(takeable, j.JobID)
		}
	}
	places, err := placesTx(ctx, tx, work, takeable)
	if err != nil {
		return nil, err
	}
	var repos []string
	for _, j := range jobs {
		if !slices.Contains(repos, j.Item.Repo) {
			repos = append(repos, j.Item.Repo)
		}
	}
	repairs, err := redRepairsTx(ctx, tx, repos)
	if err != nil {
		return nil, err
	}
	judged := make(map[int64]WaitingJob, len(jobs))
	for _, j := range jobs {
		p := places[j.JobID]
		j.Place, j.Overlaps = p.number, p.overlaps
		j.RepairsRedBase = j.Item.Kind == KindIssue && repairs[keyOf(j.Item)]
		judged[j.JobID] = j
	}
	return judged, nil
}

// judgeQueueTx judges the queue as of now: the one way to the reasons, for the
// state and for their record.
func (s *Store) judgeQueueTx(ctx context.Context, tx pgx.Tx, work InWork, now time.Time) ([]Pause, *CostDay, map[int64]WaitingJob, error) {
	pauses, err := pausesTx(ctx, tx)
	if err != nil {
		return nil, nil, nil, err
	}
	days, err := s.costDaysTx(ctx, tx, now)
	if err != nil {
		return nil, nil, nil, err
	}
	queue, err := s.queueTx(ctx, tx, work, pauses, days, now)
	return pauses, days.Instance, queue, err
}

// judge sets on the job what queueTx found of it.
func (j *WaitingJob) judge(queue map[int64]WaitingJob) {
	found := queue[j.JobID]
	j.Reason, j.Place, j.Overlaps, j.RepairsRedBase = found.Reason, found.Place, found.Overlaps, found.RepairsRedBase
	j.CostScope = found.CostScope
}
