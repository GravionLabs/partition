// The limit for the cost of a day: at it no job is given out, as during a
// pause, while everything else goes on. Nothing is stored for it: the cost of
// the day is summed from the results in the log each time it is asked, so the
// next day or a higher limit goes on by itself.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// CostLimit is the limit for the cost of the sessions of one day.
type CostLimit struct {
	USD float64
	// Location is the time zone of the day; nil is UTC.
	Location *time.Location
}

// CostDay is the cost of the current day against its limit. The day counts the
// sessions that ended in it, of every user and repository.
type CostDay struct {
	// Start is the beginning of the day, in the time zone of the limit.
	Start    time.Time
	LimitUSD float64
	// SpentUSD is the sum of the known costs, so a lower bound.
	SpentUSD float64
	// Unknown are the ended sessions whose cost is not known; they count
	// nothing.
	Unknown []UncostedSession
	// UnknownCount is their number, also of those a reader is not shown.
	UnknownCount int
}

// UncostedSession is a session that ended without a known cost.
type UncostedSession struct {
	Lease  int64  `json:"lease"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Kind   Kind   `json:"kind"`
}

// Name is owner/repo#n, or owner/repo#task-n for a task.
func (u UncostedSession) Name() string {
	if u.Kind == KindTask {
		return fmt.Sprintf("%s#task-%d", u.Repo, u.Number)
	}
	return fmt.Sprintf("%s#%d", u.Repo, u.Number)
}

// Reached says that the known cost has reached the limit.
func (d CostDay) Reached() bool { return d.SpentUSD >= d.LimitUSD }

// Near says that the known cost has reached 80 % of the limit.
func (d CostDay) Near() bool { return d.SpentUSD*5 >= d.LimitUSD*4 }

// CostDay returns the cost of the current day, nil without a limit.
func (s *Store) CostDay(ctx context.Context) (*CostDay, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return s.costDayTx(ctx, s.pool, utc(s.now()))
}

func (s *Store) costDayTx(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, now time.Time) (*CostDay, error) {
	if s.costLimit == nil {
		return nil, nil
	}
	location := s.costLimit.Location
	if location == nil {
		location = time.UTC
	}
	year, month, day := now.In(location).Date()
	d := &CostDay{Start: time.Date(year, month, day, 0, 0, 0, 0, location), LimitUSD: s.costLimit.USD}
	// The sum is exact, so costs that add up to the limit reach it. The result
	// of a session whose lease was lost is in its refusal.
	var unknown []byte
	err := q.QueryRow(ctx, `
		SELECT coalesce(sum((r.payload->'usage'->>'cost_usd')::numeric), 0)::float8,
			coalesce(jsonb_agg(jsonb_build_object('lease', l.id, 'repo', l.item_repo, 'number', l.item_number, 'kind', l.item_kind)
				ORDER BY l.id) FILTER (WHERE r.payload->'usage'->>'cost_usd' IS NULL), '[]')
		FROM leases l
		LEFT JOIN events r ON r.source = $3 AND r.key = CASE l.release
			WHEN 'expired' THEN 'result_refused/' || l.id || '/' || l.fencing_token || '/' || l.worker_id
			ELSE 'result/' || l.id END
		WHERE l.released_at >= $1 AND l.released_at < $2`,
		d.Start.UTC(), d.Start.AddDate(0, 0, 1).UTC(), SourceDispatcher).Scan(&d.SpentUSD, &unknown)
	if err != nil {
		return nil, fmt.Errorf("store: cost of the day: %w", err)
	}
	if err := json.Unmarshal(unknown, &d.Unknown); err != nil {
		return nil, fmt.Errorf("store: cost of the day: %w", err)
	}
	d.UnknownCount = len(d.Unknown)
	return d, nil
}
