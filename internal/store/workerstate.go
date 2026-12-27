package store

// A worker of the state, as ReadState reads it.

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// WorkerState is a worker that is not revoked.
type WorkerState struct {
	id         int64
	User, Name string
	// UserDisabled says that the user of the worker is switched off.
	UserDisabled bool
	// Version is empty when the worker named none.
	Version string
	Tags    []string
	Slots   int
	Used    int
	// Limit is what holds below the maximum, by hand or by the schedule; nil
	// where the maximum counts.
	Limit *SlotLimit
	// Until is when what holds ends by itself; zero is never.
	Until    time.Time
	LastSeen *time.Time
	// AtLimit holds the accounts of the last pull whose limit is not over.
	AtLimit []protocol.Account
	// Applied is the revision of the settings the worker applies, nil when it
	// does not follow settings, and Revision the one that holds.
	Applied  *int64
	Revision int64
	MaxSlots int
	Refused  []protocol.RefusedSetting
	// Harnesses are those of the last registration.
	Harnesses []protocol.Harness
	// KeptWorktrees and KeptBytes are those of the last registration, nil when
	// it named none.
	KeptWorktrees *int
	KeptBytes     *int64
	// Kept are those it named, in its order.
	Kept []KeptWorktree
	// Preconditions are those of the last registration.
	Preconditions []protocol.Precondition
}

// scanWorker reads a row of the workers of ReadState, with their schedules and
// the limits set by hand as of now.
func scanWorker(row pgx.CollectableRow, schedules map[WorkerName]Schedule, limits map[int64]*SlotLimit, now time.Time) (WorkerState, error) {
	var w WorkerState
	var raw, refused, preconditions, harnesses []byte
	if err := row.Scan(&w.User, &w.Name, &w.Tags, &w.Slots, &w.Used, &w.LastSeen, &raw, &w.Version, &w.id,
		&w.Applied, &w.MaxSlots, &refused, &w.Revision, &w.UserDisabled,
		&w.KeptWorktrees, &w.KeptBytes, &preconditions, &harnesses); err != nil {
		return w, err
	}
	if err := json.Unmarshal(harnesses, &w.Harnesses); err != nil {
		return w, fmt.Errorf("worker %s: %w", w.Name, err)
	}
	if preconditions != nil {
		if err := json.Unmarshal(preconditions, &w.Preconditions); err != nil {
			return w, fmt.Errorf("worker %s: %w", w.Name, err)
		}
	}
	if refused != nil {
		if err := json.Unmarshal(refused, &w.Refused); err != nil {
			return w, fmt.Errorf("worker %s: %w", w.Name, err)
		}
	}
	schedule := schedules[WorkerName{w.User, w.Name}]
	w.Limit = holding(schedule, limits[w.id], now)
	w.Until = holdsUntil(schedule, w.Limit, w.Slots, now)
	var err error
	if w.AtLimit, err = stillAtLimit(raw, now); err != nil {
		return w, fmt.Errorf("worker %s: %w", w.Name, err)
	}
	return w, nil
}
