package github

// The breakdown label: an open Feature that has it asks for a breakdown. The
// event only says so; the dispatcher starts the task and takes the label back.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// ErrNotAsked says that an issue asks for no breakdown any more: it is gone,
// closed, no Feature or without the label.
var ErrNotAsked = errors.New("the issue asks for no breakdown")

// NotFeature is an open issue with the breakdown label that is no Feature, so
// the label starts nothing.
type NotFeature struct {
	Repo   string
	Number int
}

// observeBreakdown appends breakdown.requested for an open Feature with the
// breakdown label of its repository, once per event that set the label. Another
// open issue with the label is kept for NotFeatures and logged. The caller
// holds the lock of the issue.
func (s *Source) observeBreakdown(ctx context.Context, via Via, repo string, number int, i issue) error {
	ctx, set := s.pin(ctx)
	label := set.BreakdownLabel(repo)
	labeled := label != "" && i.State == "open" && i.hasLabel(label)
	feature := labeled && i.isKind("feature")
	s.noteNotFeature(repo, number, labeled && !feature)
	if !feature {
		return nil
	}
	event, _, err := s.client.labelEvent(ctx, repo, number, []string{label})
	if err != nil {
		return err
	}
	latest, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.BreakdownRequested)
	if err != nil {
		return err
	}
	// The configured spelling, which the key goes by.
	if name, ok := set.Name(repo); ok {
		repo = name
	}
	after := int64(0)
	if last, ok := latest[number]; ok {
		var before events.Breakdown
		if err := json.Unmarshal(last.Payload, &before); err != nil {
			return fmt.Errorf("github: event %s: %w", last.Key, err)
		}
		if before.LabelEvent == event {
			return nil
		}
		after = last.Position
	}
	return s.emit(ctx, via, events.BreakdownRequested, events.BreakdownKey(repo, number, event, after), nil,
		events.Breakdown{Repo: repo, Issue: number, Label: label, LabelEvent: event})
}

func (s *Source) noteNotFeature(repo string, number int, is bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	of := strings.ToLower(repo)
	switch {
	case !is:
		delete(s.notFeatures[of], number)
	case !s.notFeatures[of][number]:
		if s.notFeatures[of] == nil {
			s.notFeatures[of] = map[int]bool{}
		}
		s.notFeatures[of][number] = true
		s.logger.Warn("the breakdown label starts nothing: the issue is no Feature, its title does not begin with [Feature] and it has no label feature",
			"item", store.ItemRef{Repo: repo, Number: number}.String())
	}
}

// listBreakdowns adds the issues with the breakdown label to numbers and
// forgets those of NotFeatures that have it no more. Without a label it forgets
// them all.
func (s *Source) listBreakdowns(ctx context.Context, repo, label string, numbers map[int]bool) error {
	labeled := map[int]bool{}
	if label != "" {
		var err error
		if labeled, err = s.listLabeled(ctx, repo, label); err != nil {
			return err
		}
	}
	maps.Copy(numbers, labeled)
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.notFeatures[strings.ToLower(repo)], func(n int, _ bool) bool { return !labeled[n] })
	return nil
}

// NotFeatures are the issues with the breakdown label that are no Feature, of
// the repositories that have the label now, by repository and number.
func (s *Source) NotFeatures() []NotFeature {
	_, set := s.pin(context.Background())
	var out []NotFeature
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, repo := range set.Repositories() {
		if set.BreakdownLabel(repo) == "" {
			continue
		}
		for _, n := range slices.Sorted(maps.Keys(s.notFeatures[strings.ToLower(repo)])) {
			out = append(out, NotFeature{Repo: repo, Number: n})
		}
	}
	return out
}

// BreakdownFeature reads the Feature that asked for a breakdown with the label.
// It is ErrNotAsked when the issue does not ask any more.
func (is *Issues) BreakdownFeature(ctx context.Context, item store.ItemRef, label string) (Feature, error) {
	i, err := is.client.issue(ctx, item.Repo, item.Number)
	switch {
	case errors.Is(err, ErrNotFound):
		return Feature{}, ErrNotAsked
	case err != nil:
		return Feature{}, err
	case i.PullRequest != nil || i.State != "open" || !i.isKind("feature") || !i.hasLabel(label):
		return Feature{}, ErrNotAsked
	}
	return is.Feature(ctx, item.Repo, item.Number)
}

// RemoveBreakdownLabel takes the breakdown label off a Feature. An issue or
// label that is gone is no error.
func (c *Client) RemoveBreakdownLabel(ctx context.Context, item store.ItemRef, label string) error {
	i, err := c.issue(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = c.removeLabels(ctx, item, i, []string{label})
	return err
}
