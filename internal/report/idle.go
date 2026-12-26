package report

import (
	"encoding/json"
	"fmt"

	"github.com/GravionLabs/partition/internal/store"
)

// IdleTime is the time of a period in which the instance was idle: nothing
// ran, and what was released waited for a person or for a blocker.
type IdleTime struct {
	// Times is the number of idle times that reach into the period.
	Times   int     `json:"times"`
	Seconds Seconds `json:"seconds"`
}

func (i IdleTime) String() string {
	if i.Times == 0 {
		return length(i.Seconds)
	}
	return fmt.Sprintf("%s in %d times", length(i.Seconds), i.Times)
}

// buildIdle sums the idle times of the period from their events in the order
// of the log. An idle time without an end lasts to the end of the period; one
// begins when its quiet time began.
func buildIdle(evs []store.Event, period span) (IdleTime, error) {
	var out IdleTime
	var total span
	var open *store.Idle
	add := func(s span) {
		if total = s.clip(period); total.length() > 0 {
			out.Times++
			out.Seconds += Seconds(total.length())
		}
	}
	for _, ev := range evs {
		switch ev.Type {
		case store.EventIdleStarted:
			var idle store.Idle
			if err := json.Unmarshal(ev.Payload, &idle); err != nil {
				return out, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
			}
			open = &idle
		case store.EventIdleEnded:
			if open != nil {
				add(span{open.Since, ev.Time})
				open = nil
			}
		}
	}
	if open != nil {
		add(span{open.Since, period.to})
	}
	return out, nil
}
