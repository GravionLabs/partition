// A limit lowers how many of its slots a worker uses, while it runs. The slots
// of its registration stay the maximum. One set by hand is in the event log
// only: of the events of a worker the last one counts, so it survives a restart
// and says who asked. Without one, the schedule of the worker counts, a setting
// of the worker (ADR 0010). It is read and worked out each time it is asked, so
// a change applies to the next claim and there is no timer.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/jackc/pgx/v5"
)

// Types of the events of a limit. They are of the dispatcher and of no item;
// their payload is a slotsPayload.
const (
	EventSlotsLimited   = "worker.slots_limited"
	EventSlotsUnlimited = "worker.slots_unlimited"
)

// SlotLimit is a limit that holds.
type SlotLimit struct {
	Slots int
	// Until is when it ends by itself; zero is never.
	Until time.Time
	// By names who asked; it is empty for a limit of the schedule.
	By string
	// Scheduled says that the schedule of the worker holds, not a number set
	// by hand.
	Scheduled bool
}

// WorkerName names a worker of a user.
type WorkerName struct {
	User, Worker string
}

// Schedule says how many slots a worker may use at a time.
type Schedule interface {
	// At returns the slots at t; ok is false where the maximum counts.
	At(t time.Time) (slots int, ok bool)
	// Until returns when that changes for a worker of max slots; zero is
	// never.
	Until(t time.Time, max int) time.Time
}

// SettingSchedule is the setting of a worker with its schedule. Its value is a
// config.WorkerSchedule, or null for none.
const SettingSchedule = "schedule"

// ScheduleValue is the value of SettingSchedule. The caller checks it.
func ScheduleValue(w config.WorkerSchedule) (json.RawMessage, error) {
	return json.Marshal(w)
}

// ParseSchedule reads a value of SettingSchedule, nil without a schedule.
func ParseSchedule(value json.RawMessage) (*config.WorkerSchedule, error) {
	var w *config.WorkerSchedule
	if err := json.Unmarshal(value, &w); err != nil || w == nil {
		return nil, err
	}
	if err := w.Check(); err != nil {
		return nil, err
	}
	return w, nil
}

// schedulesTx returns the schedules by worker, only that of one when it is
// given. A value it cannot use is an error, so that no job is given out without
// the schedule that was meant.
func schedulesTx(ctx context.Context, tx pgx.Tx, one ...WorkerName) (map[WorkerName]Schedule, error) {
	var user, worker string
	if len(one) == 1 {
		user, worker = one[0].User, one[0].Worker
	}
	rows, err := tx.Query(ctx, `
		SELECT user_name, worker, value FROM settings
		WHERE repo = '' AND name = $1 AND worker <> '' AND ($2 = '' OR (user_name = $2 AND worker = $3))`,
		SettingSchedule, user, worker)
	if err != nil {
		return nil, fmt.Errorf("store: schedules: %w", err)
	}
	schedules := map[WorkerName]Schedule{}
	var name WorkerName
	var value []byte
	if _, err := pgx.ForEachRow(rows, []any{&name.User, &name.Worker, &value}, func() error {
		w, err := ParseSchedule(value)
		if err != nil {
			return fmt.Errorf("%s/%s: %w", name.User, name.Worker, err)
		}
		if w != nil {
			schedules[name] = w.Schedule
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("store: schedules: %w", err)
	}
	return schedules, nil
}

// holding is the limit that holds for a worker at now: the one set by hand,
// else that of its schedule, nil where its maximum counts. schedule may be nil.
func holding(schedule Schedule, hand *SlotLimit, now time.Time) *SlotLimit {
	if hand != nil {
		return hand
	}
	if schedule != nil {
		if n, ok := schedule.At(now); ok {
			return &SlotLimit{Slots: n, Scheduled: true}
		}
	}
	return nil
}

// holdsUntil is when what holding returns ends by itself; zero is never.
func holdsUntil(schedule Schedule, limit *SlotLimit, max int, now time.Time) time.Time {
	if limit != nil && !limit.Scheduled {
		return limit.Until
	}
	if schedule != nil {
		return schedule.Until(now, max)
	}
	return time.Time{}
}

// WorkerSlots are the slots of one worker.
type WorkerSlots struct {
	// Max is what the worker registered last, Used its live leases.
	Max, Used int
	// Limit is nil without one.
	Limit *SlotLimit
}

// allowedSlots is how many sessions a worker may run: its slots, or a lower
// limit.
func allowedSlots(slots int, limit *SlotLimit) int {
	if limit != nil {
		return min(limit.Slots, slots)
	}
	return slots
}

// Allowed is how many sessions the worker may run.
func (w WorkerSlots) Allowed() int { return allowedSlots(w.Max, w.Limit) }

type slotsPayload struct {
	User     string     `json:"user"`
	Worker   string     `json:"worker"`
	WorkerID int64      `json:"worker_id"`
	Limit    *int       `json:"limit,omitempty"`
	Until    *time.Time `json:"until,omitempty"`
	By       string     `json:"by"`
	Via      Via        `json:"via,omitempty"`
}

// LimitError refuses a limit for its number or its end.
type LimitError struct{ message string }

func (e *LimitError) Error() string { return e.message }

func limitError(format string, args ...any) error {
	return &LimitError{fmt.Sprintf(format, args...)}
}

// slotLimitsTx returns the limits set by hand that hold at now, by worker id.
func slotLimitsTx(ctx context.Context, tx pgx.Tx, now time.Time) (map[int64]*SlotLimit, error) {
	// The types are literals, so the partial index serves the query.
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (payload->>'worker_id') type, `+payloadSince("events.payload", "events.position")+` FROM events
		WHERE type IN ('worker.slots_limited', 'worker.slots_unlimited') AND source = $1
		ORDER BY payload->>'worker_id', position DESC`, SourceDispatcher)
	if err != nil {
		return nil, fmt.Errorf("store: slot limits: %w", err)
	}
	limits := map[int64]*SlotLimit{}
	var typ string
	var raw []byte
	if _, err := pgx.ForEachRow(rows, []any{&typ, &raw}, func() error {
		var p slotsPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		if typ != EventSlotsLimited || p.Limit == nil || (p.Until != nil && !now.Before(*p.Until)) {
			return nil
		}
		l := &SlotLimit{Slots: *p.Limit, By: p.By}
		if p.Until != nil {
			l.Until = p.Until.UTC()
		}
		limits[p.WorkerID] = l
		return nil
	}); err != nil {
		return nil, fmt.Errorf("store: slot limits: %w", err)
	}
	return limits, nil
}

// lockWorkerSlots reads the slots of a worker and locks its row, which the
// claim locks too: once the caller commits, every claim sees what it wrote. A
// revoked worker is as unknown as one that does not exist.
func (s *Store) lockWorkerSlots(ctx context.Context, tx pgx.Tx, user, worker string) (int64, WorkerSlots, error) {
	var id int64
	var w WorkerSlots
	err := tx.QueryRow(ctx, `
		SELECT w.id, w.slots FROM workers w JOIN users u ON u.id = w.user_id
		WHERE u.name = $1 AND w.name = $2 AND w.revoked_at IS NULL FOR UPDATE OF w`, user, worker).Scan(&id, &w.Max)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, w, fmt.Errorf("worker %q of user %q: %w", worker, user, ErrNotFound)
	}
	if err != nil {
		return 0, w, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM leases WHERE worker_id = $1 AND released_at IS NULL`, id).Scan(&w.Used); err != nil {
		return 0, w, err
	}
	limits, err := slotLimitsTx(ctx, tx, utc(s.now()))
	if err != nil {
		return 0, w, err
	}
	w.Limit = limits[id]
	return id, w, nil
}

// WorkerSlots returns the slots of a worker.
func (s *Store) WorkerSlots(ctx context.Context, user, worker string) (WorkerSlots, error) {
	var w WorkerSlots
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		_, w, err = s.lockWorkerSlots(ctx, tx, user, worker)
		return err
	})
	return w, err
}

// LimitSlots lets the worker run at most n sessions, until the given time or,
// with a zero one, until it is changed. Running sessions go on. More than the
// slots of the worker is refused. It returns the slots with the new limit.
func (s *Store) LimitSlots(ctx context.Context, user, worker string, n int, until time.Time, by string, via ...Via) (WorkerSlots, error) {
	if n < 0 {
		return WorkerSlots{}, limitError("store: a limit must not be negative")
	}
	if !until.IsZero() && !until.After(s.now()) {
		return WorkerSlots{}, limitError("store: %s is not in the future", until.UTC().Format(time.RFC3339))
	}
	p := slotsPayload{User: user, Worker: worker, Limit: &n, By: by, Via: viaOf(via)}
	if !until.IsZero() {
		t := utc(until)
		p.Until = &t
	}
	w, _, err := s.writeSlots(ctx, EventSlotsLimited, p)
	return w, err
}

// UnlimitSlots removes the limit of a worker. changed is false when none
// holds.
func (s *Store) UnlimitSlots(ctx context.Context, user, worker, by string, via ...Via) (w WorkerSlots, changed bool, err error) {
	return s.writeSlots(ctx, EventSlotsUnlimited, slotsPayload{User: user, Worker: worker, By: by, Via: viaOf(via)})
}

func (s *Store) writeSlots(ctx context.Context, typ string, p slotsPayload) (w WorkerSlots, changed bool, err error) {
	if p.By == "" {
		return WorkerSlots{}, false, errors.New("store: a limit needs who asks for it")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		changed = false
		var id int64
		var err error
		id, w, err = s.lockWorkerSlots(ctx, tx, p.User, p.Worker)
		if err != nil {
			return err
		}
		if p.Limit != nil && *p.Limit > w.Max {
			return limitError("store: %s/%s takes at most %d slots, not %d", p.User, p.Worker, w.Max, *p.Limit)
		}
		if typ == EventSlotsUnlimited && w.Limit == nil {
			return nil
		}
		p.WorkerID = id
		if err := s.appendSlots(ctx, tx, typ, p); err != nil {
			return err
		}
		changed = true
		w.Limit = nil
		if p.Limit != nil {
			w.Limit = &SlotLimit{Slots: *p.Limit, By: p.By}
			if p.Until != nil {
				w.Limit.Until = *p.Until
			}
		}
		return nil
	})
	if err != nil {
		return WorkerSlots{}, false, err
	}
	return w, changed, nil
}

// appendSlots appends the event of a limit. The caller holds the lock of the
// row of the worker, which makes the last position of its events stable.
func (s *Store) appendSlots(ctx context.Context, tx pgx.Tx, typ string, p slotsPayload) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var last int64
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(max(position), 0) FROM events
		WHERE type IN ('worker.slots_limited', 'worker.slots_unlimited') AND payload->>'worker_id' = $1`,
		strconv.FormatInt(p.WorkerID, 10)).Scan(&last); err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: fmt.Sprintf("slots/%d/%d", p.WorkerID, last),
		Type: typ, Payload: payload,
	})
	return err
}
