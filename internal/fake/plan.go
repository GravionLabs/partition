package fake

import (
	"context"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// RequestPlan appends plan.requested for an issue with the plan label: text
// stands for its title and text, labelEvent for the event that set the label.
// The same pair is one request.
func (t *Tracker) RequestPlan(ctx context.Context, item store.ItemRef, text string, labelEvent int64) error {
	return appendEvent(ctx, t.log, events.PlanRequested, events.PlanKey(item.Repo, item.Number, text, labelEvent, 0), nil,
		events.Plan{Repo: item.Repo, Issue: item.Number, Label: config.DefaultPlanLabel, TextSHA256: text, LabelEvent: labelEvent})
}

// RemovePlanLabel records the removal of a plan label.
func (t *Tracker) RemovePlanLabel(_ context.Context, item store.ItemRef, label, _ string) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return false, t.fail
	}
	t.writes = append(t.writes, Write{Item: item, Kind: WriteUnplan, Text: label})
	return true, nil
}
