package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// timerSet is the payload of timer.set.
type timerSet struct {
	Name     string    `json:"name"`
	At       time.Time `json:"at"`
	FiredKey string    `json:"fired_key"`
}

// fireTimers appends timer.fired for every timer that is due, except those of
// a paused repository: they stay due until the pause ends. The flow then moves
// the deadline of its wait by the paused time, so no wait ends because of a
// pause. Its key is
// fixed per item, name and time, so a timer fires once however often this
// runs, and a restart neither loses nor doubles it.
func (r *Reactor) fireTimers(ctx context.Context) error {
	due, err := r.store.DueTimers(ctx, r.now())
	if err != nil {
		return err
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, ev := range due {
		if ev.Item != nil {
			if _, paused := pauses.Covering(ev.Item.Repo); paused {
				continue
			}
		}
		var set timerSet
		if err := json.Unmarshal(ev.Payload, &set); err != nil || set.FiredKey == "" || ev.Item == nil {
			failed = errors.Join(failed, fmt.Errorf("timer %d: the payload cannot be read", ev.Position))
			continue
		}
		payload, err := json.Marshal(flow.Timer{Name: set.Name, At: set.At})
		if err != nil {
			return err
		}
		_, duplicate, err := r.store.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Key: set.FiredKey, Type: store.EventTimerFired, Item: ev.Item, Payload: payload,
		})
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if !duplicate {
			r.log.Info("timer fired", "item", ev.Item.String(), "name", set.Name, "at", set.At)
		}
	}
	return failed
}
