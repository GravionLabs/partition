package fake

import (
	"context"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// RequestBreakdown appends breakdown.requested for a Feature with the
// breakdown label; labelEvent stands for the event that set it, and the same
// one is one request.
func (t *Tracker) RequestBreakdown(ctx context.Context, item store.ItemRef, labelEvent int64) error {
	return appendEvent(ctx, t.log, events.BreakdownRequested, events.BreakdownKey(item.Repo, item.Number, labelEvent, 0), nil,
		events.Breakdown{Repo: item.Repo, Issue: item.Number, Label: config.DefaultBreakdownLabel, LabelEvent: labelEvent})
}

// Unasked makes a Feature ask for no breakdown any more, as one that lost the
// label or was closed.
func (t *Tracker) Unasked(item store.ItemRef) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.unasked == nil {
		t.unasked = map[store.ItemRef]bool{}
	}
	t.unasked[item] = true
}

// BreakdownFeature returns a Feature of the number.
func (t *Tracker) BreakdownFeature(_ context.Context, item store.ItemRef, _ string) (github.Feature, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.fail != nil:
		return github.Feature{}, t.fail
	case t.unasked[item]:
		return github.Feature{}, github.ErrNotAsked
	}
	return github.Feature{Number: item.Number, Title: "[Feature] big"}, nil
}

// RemoveBreakdownLabel records the removal of a breakdown label.
func (t *Tracker) RemoveBreakdownLabel(_ context.Context, item store.ItemRef, label string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fail != nil {
		return t.fail
	}
	t.writes = append(t.writes, Write{Item: item, Kind: WriteUnbreak, Text: label})
	return nil
}
