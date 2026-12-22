package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// quotaWindow is the length of a window of a quota of GitHub.
	quotaWindow = time.Hour
	// lastReading is how close to its reset a window must have been read to
	// count as seen to its end: the interval of the readings of a worker and
	// the time until one arrives.
	lastReading = 6 * time.Minute
	// highUse marks a window, the exit criterion of the study (H2).
	highUse = 2500
)

// Measured are the figures counted over the event log. A figure without data
// in the period is null, never zero.
type Measured struct {
	// Events are those of the period by source and type.
	Events []store.EventCount `json:"events"`
	// RefusedLost are the results refused because their lease was lost.
	RefusedLost  *int `json:"refused_results_of_lost_leases"`
	EventToLease Wait `json:"github_event_to_lease"`
	// Calls is null when the dispatcher recorded none.
	Calls *Calls `json:"dispatcher_calls"`
	Quota Quota  `json:"quota"`
}

// Wait is the time from the event of GitHub that caused a session, at the time
// it was read and not at that of the change, to the lease of the session.
type Wait struct {
	Sessions int      `json:"sessions"`
	Median   *Seconds `json:"median_seconds"`
	Max      *Seconds `json:"max_seconds"`
}

// Calls are the calls of the dispatcher to GitHub, of all repositories.
type Calls struct {
	// From and To are the time the records count. It can begin before the
	// period and end after it, and has gaps when the dispatcher did not run or
	// could not record; Counted is its length without the gaps.
	From    time.Time     `json:"from"`
	To      time.Time     `json:"to"`
	Counted Seconds       `json:"counted_seconds"`
	Routes  []events.Call `json:"routes"`
}

// Quota are the windows of the quotas of the login: everything the login used,
// also what is not of partition. A quota without a reading is null.
type Quota struct {
	Core    []Window `json:"core"`
	GraphQL []Window `json:"graphql"`
}

// Window is one window of a quota.
type Window struct {
	Reset time.Time `json:"reset"`
	// Used is the greatest use read before the reset.
	Used  int `json:"used"`
	Limit int `json:"limit"`
	// Partial marks a window that reaches out of the period or that was not
	// read close to its reset: more may have been used than Used says.
	Partial bool `json:"partial"`
	// High marks a use of 2,500 or more.
	High bool `json:"high"`
}

func measure(records store.Records, since, until time.Time) (Measured, error) {
	var m Measured
	if len(records.Counts) > 0 {
		m.Events = records.Counts
		refused := records.RefusedLost
		m.RefusedLost = &refused
	}
	if n := len(records.Waits); n > 0 {
		longest := Seconds(slices.Max(records.Waits))
		m.EventToLease = Wait{Sessions: n, Median: median(slices.Clone(records.Waits)), Max: &longest}
	}

	sum := map[[2]string]events.Call{}
	for _, ev := range records.Calls {
		var record events.Calls
		if err := json.Unmarshal(ev.Payload, &record); err != nil {
			return m, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if m.Calls == nil {
			m.Calls = &Calls{From: record.Since.UTC(), To: ev.Time.UTC(), Routes: []events.Call{}}
		}
		if record.Since.Before(m.Calls.From) {
			m.Calls.From = record.Since.UTC()
		}
		if ev.Time.After(m.Calls.To) {
			m.Calls.To = ev.Time.UTC()
		}
		m.Calls.Counted += Seconds(ev.Time.Sub(record.Since))
		for _, c := range record.Calls {
			key := [2]string{c.Route, c.Token}
			c.Calls += sum[key].Calls
			c.NotModified += sum[key].NotModified
			sum[key] = c
		}
	}
	if m.Calls != nil {
		m.Calls.Routes = append(m.Calls.Routes, slices.SortedFunc(maps.Values(sum), func(a, b events.Call) int {
			return cmp.Or(cmp.Compare(a.Route, b.Route), cmp.Compare(a.Token, b.Token))
		})...)
	}

	for _, r := range records.Readings {
		w := Window{
			Reset: r.Reset.UTC(), Used: r.Used, Limit: r.Limit, High: r.Used >= highUse,
			Partial: r.Reset.Add(-quotaWindow).Before(since) || r.Reset.After(until) || r.Reset.Sub(r.Last) > lastReading,
		}
		switch r.Quota {
		case "core":
			m.Quota.Core = append(m.Quota.Core, w)
		case "graphql":
			m.Quota.GraphQL = append(m.Quota.GraphQL, w)
		}
	}
	return m, nil
}

const missing = "missing"

func count(n *int) string {
	if n == nil {
		return missing
	}
	return fmt.Sprint(*n)
}

// figure is a time of the wait with the number of sessions it is of.
func (w Wait) figure(s *Seconds) string {
	if s == nil {
		return missing
	}
	return fmt.Sprintf("%s (of %d sessions)", length(*s), w.Sessions)
}

// markdown writes the tables of the measured figures.
func (m Measured) markdown(b *strings.Builder) {
	b.WriteString("\nThe time from a GitHub event begins when the event was read, not when GitHub changed: " +
		"the interval of the reader is not in it.\n")

	b.WriteString("\n### Events\n\n")
	if m.Events == nil {
		b.WriteString(missing + "\n")
	} else {
		b.WriteString("| Source | Type | Count |\n| :-- | :-- | --: |\n")
		for _, e := range m.Events {
			fmt.Fprintf(b, "| %s | %s | %d |\n", cell(e.Source), cell(e.Type), e.Count)
		}
	}

	b.WriteString("\n### Calls of the dispatcher to GitHub\n\n")
	if m.Calls == nil {
		b.WriteString(missing + "\n")
	} else {
		fmt.Fprintf(b, "All repositories. Counted for %s between %s and %s UTC.\n\n",
			length(m.Calls.Counted), stamp(m.Calls.From), stamp(m.Calls.To))
		b.WriteString("| Route | Token | Calls | Answered 304 |\n| :-- | :-- | --: | --: |\n")
		for _, c := range m.Calls.Routes {
			fmt.Fprintf(b, "| %s | %s | %d | %d |\n", cell(c.Route), cell(c.Token), c.Calls, c.NotModified)
		}
	}

	b.WriteString("\n### Quota of the login per window\n\n" +
		"Everything the login used, also what is not of partition. It is read only while a session runs.\n\n" +
		"| Quota | Window ends (UTC) | Greatest use | Limit | Marks |\n| :-- | :-- | --: | --: | :-- |\n")
	for _, q := range []struct {
		name    string
		windows []Window
	}{{"core", m.Quota.Core}, {"graphql", m.Quota.GraphQL}} {
		if q.windows == nil {
			fmt.Fprintf(b, "| %s | %s | %s | %s | |\n", q.name, missing, missing, missing)
		}
		for _, w := range q.windows {
			var marks []string
			if w.High {
				marks = append(marks, "**2,500 or more**")
			}
			if w.Partial {
				marks = append(marks, "seen in part")
			}
			fmt.Fprintf(b, "| %s | %s | %d | %d | %s |\n", q.name, stamp(w.Reset), w.Used, w.Limit, strings.Join(marks, ", "))
		}
	}
}
