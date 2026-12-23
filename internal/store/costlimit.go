// The limit for the cost of a day: at it no job is given out, as during a
// pause, while everything else goes on. Nothing is stored for it: the cost of
// the day is summed from the results in the log each time it is asked, so the
// next day or a higher limit goes on by itself. The limit is a setting of the
// instance (ADR 0010), read each time, so a change applies to the next claim.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SettingCostLimit is the setting of the instance that limits the cost of the
// sessions of one day. Its value is a costLimit, or null for no limit.
const SettingCostLimit = "daily_cost_limit"

// costLimit is the value of SettingCostLimit.
type costLimit struct {
	USD float64 `json:"usd"`
	// TimeZone is the IANA name of the zone of the day; empty is UTC.
	TimeZone string `json:"time_zone,omitempty"`
}

// CostLimitValue is the value of SettingCostLimit for a limit of usd a day of
// timeZone. The caller checks both.
func CostLimitValue(usd float64, timeZone string) (json.RawMessage, error) {
	return json.Marshal(costLimit{USD: usd, TimeZone: timeZone})
}

// costLimitTx returns the limit, nil without one. A value it cannot use is an
// error, so that no job is given out without the limit that was meant.
func costLimitTx(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (*costLimit, *time.Location, error) {
	var value []byte
	err := q.QueryRow(ctx, `
		SELECT value FROM settings WHERE repo = '' AND user_name = '' AND worker = '' AND name = $1`,
		SettingCostLimit).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("store: cost limit: %w", err)
	}
	var limit *costLimit
	if err := json.Unmarshal(value, &limit); err != nil {
		return nil, nil, fmt.Errorf("store: cost limit: %w", err)
	}
	if limit == nil {
		return nil, nil, nil
	}
	if !(limit.USD > 0) {
		return nil, nil, fmt.Errorf("store: cost limit: %v is not a positive amount", limit.USD)
	}
	location, err := time.LoadLocation(limit.TimeZone)
	if err != nil {
		return nil, nil, fmt.Errorf("store: cost limit: %w", err)
	}
	return limit, location, nil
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

// Name is the item as ItemRef writes it.
func (u UncostedSession) Name() string {
	return ItemRef{Repo: u.Repo, Number: u.Number, Kind: u.Kind}.String()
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
	limit, location, err := costLimitTx(ctx, q)
	if err != nil || limit == nil {
		return nil, err
	}
	year, month, day := now.In(location).Date()
	d := &CostDay{Start: time.Date(year, month, day, 0, 0, 0, 0, location), LimitUSD: limit.USD}
	// The sum is exact, so costs that add up to the limit reach it. The result
	// of a session whose lease was lost is in its refusal.
	var unknown []byte
	err = q.QueryRow(ctx, `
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
