// The limits for the cost of a day: at one no job of its scope is given out,
// while everything else goes on. The instance, a repository and a user can each
// have one, each holds for itself (ADR 0023). Nothing is stored for them but the
// settings: the cost of the day is summed from the results in the log each time
// it is asked, so the next day or a higher limit goes on by itself. The
// settings are read each time, so a change applies to the next claim.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// SettingCostLimit is the setting that limits the cost of the sessions of one
// day: of the instance, of a repository or, with a user and no worker, of a
// user. Its value is a costLimit, or null for no limit.
const SettingCostLimit = "daily_cost_limit"

// SettingCostTimeZone is the setting of the instance that names the time zone
// of the day of all limits. Its value is the IANA name.
const SettingCostTimeZone = "cost_time_zone"

// costLimit is the value of SettingCostLimit.
type costLimit struct {
	USD float64 `json:"usd"`
	// TimeZone is the IANA name of the zone of the day, only of the limit of
	// the instance, from which SettingCostTimeZone takes it; empty is UTC.
	TimeZone string `json:"time_zone,omitempty"`
}

// CostLimitValue is the value of SettingCostLimit for a limit of usd a day of
// timeZone, which is empty for a repository or a user. The caller checks both.
func CostLimitValue(usd float64, timeZone string) (json.RawMessage, error) {
	return json.Marshal(costLimit{USD: usd, TimeZone: timeZone})
}

// parseCostLimit returns the limit, nil for null. A value it cannot use is an
// error, so that no job is given out without the limit that was meant.
func parseCostLimit(value []byte) (*costLimit, error) {
	var limit *costLimit
	if err := json.Unmarshal(value, &limit); err != nil {
		return nil, fmt.Errorf("store: cost limit: %w", err)
	}
	if limit != nil && !(limit.USD > 0) {
		return nil, fmt.Errorf("store: cost limit: %v is not a positive amount", limit.USD)
	}
	return limit, nil
}

// zoneOfLimit is the time zone a value of the limit of the instance names,
// false for null and for a value that is no limit.
func zoneOfLimit(value []byte) (string, bool) {
	var limit *costLimit
	if json.Unmarshal(value, &limit) != nil || limit == nil {
		return "", false
	}
	if limit.TimeZone == "" {
		return time.UTC.String(), true
	}
	return limit.TimeZone, true
}

// keepCostZoneTx takes SettingCostTimeZone over from the limit of the instance,
// in the transaction of a change of that limit from old to value, nil for a
// removal, under lockSettings. A limit names the zone; without one the zone
// stays that of the limit before, so that removing it does not move the day of
// the others.
func (s *Store) keepCostZoneTx(ctx context.Context, tx Tx, old, value []byte, by string) error {
	zone, named := zoneOfLimit(value)
	if !named {
		var held bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM settings WHERE repo = '' AND user_name = '' AND worker = '' AND name = $1)`,
			SettingCostTimeZone).Scan(&held); err != nil {
			return err
		}
		if zone, named = zoneOfLimit(old); held || !named {
			return nil
		}
	}
	data, err := json.Marshal(zone)
	if err != nil {
		return err
	}
	_, err = s.setSettingTx(ctx, tx, Setting{Name: SettingCostTimeZone, Value: data}, by, nil)
	return err
}

// costLimits are the limits that are set, in the zone of their day.
type costLimits struct {
	instance *float64
	// repos is by the repository in lower case, users by the name of the user.
	repos, users map[string]float64
	location     *time.Location
}

func (l costLimits) none() bool { return l.instance == nil && len(l.repos) == 0 && len(l.users) == 0 }

type costQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// costLimitsTx reads the limits of all scopes and the time zone in one query.
func costLimitsTx(ctx context.Context, q costQuerier) (costLimits, error) {
	limits := costLimits{repos: map[string]float64{}, users: map[string]float64{}}
	rows, err := q.Query(ctx, `
		SELECT repo, user_name, name, value FROM settings WHERE worker = '' AND name = ANY($1)`,
		[]string{SettingCostLimit, SettingCostTimeZone})
	if err != nil {
		return limits, fmt.Errorf("store: cost limit: %w", err)
	}
	var (
		repo, user, name string
		value            []byte
		zone             *string
		instanceZone     string
	)
	_, err = pgx.ForEachRow(rows, []any{&repo, &user, &name, &value}, func() error {
		if name == SettingCostTimeZone {
			if repo != "" || user != "" {
				return nil
			}
			if err := json.Unmarshal(value, &zone); err != nil {
				return fmt.Errorf("store: cost limit: %w", err)
			}
			return nil
		}
		limit, err := parseCostLimit(value)
		if err != nil || limit == nil {
			return err
		}
		switch {
		case repo != "":
			limits.repos[strings.ToLower(repo)] = limit.USD
		case user != "":
			limits.users[user] = limit.USD
		default:
			limits.instance, instanceZone = &limit.USD, limit.TimeZone
		}
		return nil
	})
	if err != nil {
		return limits, fmt.Errorf("store: cost limit: %w", err)
	}
	if limits.none() {
		return limits, nil
	}
	// A limit of the instance from before the setting of the zone names it.
	if zone != nil {
		instanceZone = *zone
	}
	if limits.location, err = time.LoadLocation(instanceZone); err != nil {
		return limits, fmt.Errorf("store: cost limit: %w", err)
	}
	return limits, nil
}

// CostDay is the cost of the current day against one limit. The day counts the
// sessions that ended in it: of the limit of the instance all, of that of a
// repository those of its items and tasks, of that of a user those of their
// workers.
type CostDay struct {
	// Start is the beginning of the day, in the time zone of the limits.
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

// CostDays are the days of the limits that are set.
type CostDays struct {
	// Instance is nil without a limit of the instance.
	Instance *CostDay
	// Repos is by the repository in lower case, Users by the name of the user.
	Repos, Users map[string]*CostDay
}

// Reached is the protocol.CostScope of the first limit that holds back a job of
// the user in the repository, empty when none does.
func (d CostDays) Reached(repo, user string) string {
	switch {
	case d.Instance != nil && d.Instance.Reached():
		return protocol.CostScopeInstance
	case d.Users[user] != nil && d.Users[user].Reached():
		return protocol.CostScopeUser
	case d.Repos[strings.ToLower(repo)] != nil && d.Repos[strings.ToLower(repo)].Reached():
		return protocol.CostScopeRepository
	}
	return ""
}

// CostDay returns the cost of the current day against the limit of the
// instance, nil without one.
func (s *Store) CostDay(ctx context.Context) (*CostDay, error) {
	days, err := s.CostDays(ctx)
	return days.Instance, err
}

// CostDays returns the cost of the current day against each limit.
func (s *Store) CostDays(ctx context.Context) (CostDays, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return s.costDaysTx(ctx, s.pool, utc(s.now()))
}

// costDaysTx works out the day of every limit in one read of the sessions, so
// that no caller asks per repository or user.
func (s *Store) costDaysTx(ctx context.Context, q costQuerier, now time.Time) (CostDays, error) {
	out := CostDays{Repos: map[string]*CostDay{}, Users: map[string]*CostDay{}}
	limits, err := costLimitsTx(ctx, q)
	if err != nil || limits.none() {
		return out, err
	}
	year, month, day := now.In(limits.location).Date()
	start := time.Date(year, month, day, 0, 0, 0, 0, limits.location)
	newDay := func(usd float64) *CostDay {
		return &CostDay{Start: start, LimitUSD: usd, Unknown: []UncostedSession{}}
	}
	if limits.instance != nil {
		out.Instance = newDay(*limits.instance)
	}
	for repo, usd := range limits.repos {
		out.Repos[repo] = newDay(usd)
	}
	for user, usd := range limits.users {
		out.Users[user] = newDay(usd)
	}
	// The sums are exact, so costs that add up to a limit reach it. The result
	// of a session whose lease was lost is in its refusal.
	rows, err := q.Query(ctx, `
		SELECT grouping(s.repo_key) = 0, grouping(s.user_name) = 0, coalesce(s.repo_key, ''), coalesce(s.user_name, ''),
			coalesce(sum(s.cost), 0)::float8,
			coalesce(jsonb_agg(jsonb_build_object('lease', s.id, 'repo', s.item_repo, 'number', s.item_number, 'kind', s.item_kind)
				ORDER BY s.id) FILTER (WHERE s.id IS NOT NULL AND s.cost IS NULL), '[]')
		FROM (
			SELECT l.id, l.item_repo, l.item_number, l.item_kind, lower(l.item_repo) AS repo_key, u.name AS user_name,
				(r.payload->'usage'->>'cost_usd')::numeric AS cost
			FROM leases l
			LEFT JOIN workers w ON w.id = l.worker_id
			LEFT JOIN users u ON u.id = w.user_id
			LEFT JOIN events r ON r.source = $3 AND r.key = CASE l.release
				WHEN 'expired' THEN 'result_refused/' || l.id || '/' || l.fencing_token || '/' || l.worker_id
				ELSE 'result/' || l.id END
			WHERE l.released_at >= $1 AND l.released_at < $2) s
		GROUP BY GROUPING SETS ((), (s.repo_key), (s.user_name))`,
		start.UTC(), start.AddDate(0, 0, 1).UTC(), SourceDispatcher)
	if err != nil {
		return out, fmt.Errorf("store: cost of the day: %w", err)
	}
	var (
		byRepo, byUser bool
		repo, user     string
		spent          float64
		unknown        []byte
	)
	_, err = pgx.ForEachRow(rows, []any{&byRepo, &byUser, &repo, &user, &spent, &unknown}, func() error {
		d := out.Instance
		switch {
		case byRepo:
			d = out.Repos[repo]
		case byUser:
			d = out.Users[user]
		}
		if d == nil {
			return nil
		}
		// Unmarshal would write into the slice of the row before.
		var sessions []UncostedSession
		if err := json.Unmarshal(unknown, &sessions); err != nil {
			return err
		}
		d.SpentUSD, d.Unknown, d.UnknownCount = spent, sessions, len(sessions)
		return nil
	})
	if err != nil {
		return out, fmt.Errorf("store: cost of the day: %w", err)
	}
	return out, nil
}

// costHeldTx is what the limits hold back from a claim for a worker of the
// user: held says every job, else reached are the repositories, in lower case,
// whose jobs stay. reached is never nil, which SQL would read as unknown.
func (s *Store) costHeldTx(ctx context.Context, q costQuerier, user string, now time.Time) (held bool, reached []string, err error) {
	days, err := s.costDaysTx(ctx, q, now)
	// Without a repository this asks for the limits of the instance and of the
	// user.
	if err != nil || days.Reached("", user) != "" {
		return true, nil, err
	}
	reached = []string{}
	for _, repo := range slices.Sorted(maps.Keys(days.Repos)) {
		if days.Repos[repo].Reached() {
			reached = append(reached, repo)
		}
	}
	return false, reached, nil
}
