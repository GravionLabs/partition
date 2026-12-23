package report

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// TaskKind are the figures of the tasks of one kind that were active in the
// period.
type TaskKind struct {
	Kind string `json:"kind"`
	// Sessions, Cost and Stopped are of the sessions started in the period,
	// LeaseLosses of the leases that expired in it.
	Sessions    int  `json:"sessions"`
	Cost        Cost `json:"cost"`
	LeaseLosses int  `json:"lease_losses"`
	Stopped     int  `json:"stopped_sessions"`
	// The tasks by what they are at the end of the period.
	Done    int `json:"done"`
	Failed  int `json:"failed"`
	Dropped int `json:"dropped"`
	Open    int `json:"open"`
}

// buildTasks counts the tasks by kind: their events in order and their
// sessions, among those of all items.
func buildTasks(evs []store.Event, sessions map[store.ItemRef][]store.SessionRecord, period span) ([]TaskKind, error) {
	type task struct{ kind, step string }
	tasks := map[store.ItemRef]*task{}
	of := func(ref store.ItemRef) *task {
		if tasks[ref] == nil {
			tasks[ref] = &task{}
		}
		return tasks[ref]
	}
	for _, ev := range evs {
		var p struct {
			Kind string `json:"kind"`
			To   string `json:"to"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		t := of(*ev.Item)
		if ev.Type == flow.EventTaskRequested {
			t.kind = p.Kind
		} else {
			t.step = p.To
		}
	}
	for ref, list := range sessions {
		if ref.Kind != store.KindTask {
			continue
		}
		// The role of a session of a task is its kind.
		if t := of(ref); t.kind == "" {
			t.kind = list[0].Role
		}
	}
	kinds := map[string]*TaskKind{}
	for ref, t := range tasks {
		k := kinds[t.kind]
		if k == nil {
			k = &TaskKind{Kind: t.kind}
			kinds[t.kind] = k
		}
		switch t.step {
		case flow.StepDone:
			k.Done++
		case flow.StepFailed:
			k.Failed++
		case flow.StepDropped:
			k.Dropped++
		default:
			k.Open++
		}
		for _, s := range sessions[ref] {
			if s.Expired {
				k.LeaseLosses++
			}
			if s.LeasedAt.Before(period.from) {
				continue
			}
			k.Sessions++
			if s.ReleasedAt != nil {
				k.Cost.add(s)
			}
			if s.Outcome == "cancelled" {
				k.Stopped++
			}
		}
	}
	out := []TaskKind{}
	for _, name := range slices.Sorted(maps.Keys(kinds)) {
		out = append(out, *kinds[name])
	}
	return out, nil
}
