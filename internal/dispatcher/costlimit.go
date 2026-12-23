// The log lines of the limit for the cost of a day: one at 80 % of it and one
// at it, per day, limit and start of the dispatcher.

package dispatcher

import (
	"context"
	"strings"
	"time"
)

// costLogged is the day and limit whose lines were written. Only the expiry loop uses it.
type costLogged struct {
	day           string
	limit         float64
	near, reached bool
}

// logCost writes the lines of the cost of the day that are due.
func (s *Server) logCost(ctx context.Context) {
	d, err := s.store.CostDay(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("cost of the day", "error", err)
		}
		return
	}
	if d == nil {
		return
	}
	if day := d.Start.Format(time.DateOnly); day != s.costLogged.day || d.LimitUSD != s.costLogged.limit {
		s.costLogged = costLogged{day: day, limit: d.LimitUSD}
	}
	names := make([]string, len(d.Unknown))
	for i, u := range d.Unknown {
		names[i] = u.Name()
	}
	args := []any{
		"day", s.costLogged.day, "time_zone", d.Start.Location().String(), "spent_usd", d.SpentUSD, "limit_usd", d.LimitUSD,
		"sessions_without_cost", d.UnknownCount, "without_cost", strings.Join(names, ", "),
	}
	if d.Near() && !s.costLogged.near {
		s.costLogged.near = true
		s.log.Warn("cost of the day at 80 % of its limit", args...)
	}
	if d.Reached() && !s.costLogged.reached {
		s.costLogged.reached = true
		s.log.Warn("cost of the day at its limit: no new job is given out", args...)
	}
}
