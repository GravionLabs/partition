// Why jobs waited (docs/events.md): the dispatcher judges the queue at most
// once a minute and records the reason of a job when it first does and when the
// reason changes.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// EventJobWaiting records why a job waits. It is of no item, so that it wakes
// no flow.
const EventJobWaiting = "job.waiting"

const (
	// WaitsEvery is how often the queue is judged at most.
	WaitsEvery = time.Minute
	// WaitsStoodStill is the time between two judgments after which the queue
	// counts as not judged in between, and after the last one as not judged
	// any more.
	WaitsStoodStill = 2 * WaitsEvery
)

// JobWaiting is the payload of EventJobWaiting.
type JobWaiting struct {
	Job    int64  `json:"job"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Kind   Kind   `json:"kind"`
	// Reason is a protocol.Wait code.
	Reason string `json:"reason"`
	// CostScope is the protocol.CostScope of the limit, only with the reason
	// protocol.WaitCostLimit.
	CostScope string `json:"cost_scope,omitempty"`
	// At is when the queue was judged, by the clock of the dispatcher.
	At time.Time `json:"at"`
}

// WaitGap is a time in which the queue was not judged.
type WaitGap struct{ Since, Until time.Time }

// RecordWaits judges every waiting job as ReadState does and records the reason
// of each whose reason, or the scope of its cost limit, is not the one recorded
// last. It does nothing within
// WaitsEvery of the judgment before.
func (s *Store) RecordWaits(ctx context.Context, work InWork, now time.Time) error {
	now = utc(now)
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var last time.Time
		err := tx.QueryRow(ctx, `SELECT at FROM wait_judged FOR UPDATE`).Scan(&last)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		case now.Sub(last) < WaitsEvery:
			return nil
		case now.Sub(last) > WaitsStoodStill:
			if _, err := tx.Exec(ctx, `INSERT INTO wait_gaps (since, until) VALUES ($1, $2) ON CONFLICT (since) DO NOTHING`, last, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wait_judged (at) VALUES ($1) ON CONFLICT (only_row) DO UPDATE SET at = excluded.at`, now); err != nil {
			return err
		}
		_, _, queue, err := s.judgeQueueTx(ctx, tx, work, now)
		if err != nil {
			return err
		}
		recorded, before, err := recordedWaitsTx(ctx, tx, slices.Collect(maps.Keys(queue)))
		if err != nil {
			return err
		}
		for _, id := range slices.Sorted(maps.Keys(queue)) {
			j := queue[id]
			if recorded[id] == (waitRecorded{j.Reason, j.CostScope}) {
				continue
			}
			if err := s.appendWaitTx(ctx, tx, JobWaiting{
				Job: id, Repo: j.Item.Repo, Number: j.Item.Number, Kind: j.Item.Kind, Reason: j.Reason, CostScope: j.CostScope, At: now,
			}, before[id]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("store: record waits: %w", err)
	}
	return nil
}

// waitRecorded is what a record says of why a job waits.
type waitRecorded struct{ reason, costScope string }

// recordedWaitsTx returns of each of the jobs that has a record what the last
// one says and its position.
func recordedWaitsTx(ctx context.Context, tx pgx.Tx, jobs []int64) (map[int64]waitRecorded, map[int64]int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON ((payload->>'job')::bigint) (payload->>'job')::bigint, payload->>'reason', coalesce(payload->>'cost_scope', ''), position
		FROM events WHERE type = 'job.waiting' AND source = $1 AND (payload->>'job')::bigint = ANY($2)
		ORDER BY (payload->>'job')::bigint, position DESC`, SourceDispatcher, jobs)
	if err != nil {
		return nil, nil, err
	}
	records, positions := map[int64]waitRecorded{}, map[int64]int64{}
	var id, position int64
	var record waitRecorded
	_, err = pgx.ForEachRow(rows, []any{&id, &record.reason, &record.costScope, &position}, func() error {
		records[id], positions[id] = record, position
		return nil
	})
	return records, positions, err
}

// appendWaitTx records a reason; before is the position of the record before,
// which makes the key.
func (s *Store) appendWaitTx(ctx context.Context, tx pgx.Tx, wait JobWaiting, before int64) error {
	payload, err := json.Marshal(wait)
	if err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: fmt.Sprintf("job_waiting/%d/%d", wait.Job, before),
		Type: EventJobWaiting, Payload: payload,
	})
	return err
}

// AppendWait records a reason as RecordWaits does, without judging the queue:
// for the invented past of the demo.
func (s *Store) AppendWait(ctx context.Context, wait JobWaiting) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		_, before, err := recordedWaitsTx(ctx, tx, []int64{wait.Job})
		if err != nil {
			return err
		}
		return s.appendWaitTx(ctx, tx, wait, before[wait.Job])
	})
}

// waitRecordsTx reads what a report needs to say why the jobs waited: their
// records and the times the queue was not judged, the last one open when the
// dispatcher has not judged it for WaitsStoodStill before now.
func waitRecordsTx(ctx context.Context, tx pgx.Tx, jobs []int64, now time.Time) ([]JobWaiting, []WaitGap, error) {
	rows, err := tx.Query(ctx, `
		SELECT payload FROM events WHERE type = 'job.waiting' AND source = $1 AND (payload->>'job')::bigint = ANY($2)
		ORDER BY position`, SourceDispatcher, jobs)
	if err != nil {
		return nil, nil, err
	}
	waits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (JobWaiting, error) {
		var w JobWaiting
		var payload []byte
		if err := row.Scan(&payload); err != nil {
			return w, err
		}
		return w, json.Unmarshal(payload, &w)
	})
	if err != nil {
		return nil, nil, err
	}
	rows, err = tx.Query(ctx, `
		SELECT since, until FROM wait_gaps
		UNION ALL SELECT at, $1 FROM wait_judged WHERE at < $2
		ORDER BY 1`, utc(now), utc(now.Add(-WaitsStoodStill)))
	if err != nil {
		return nil, nil, err
	}
	gaps, err := pgx.CollectRows(rows, pgx.RowToStructByPos[WaitGap])
	return waits, gaps, err
}
