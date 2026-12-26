package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// releases leaves the shop with a released release and one that waits for the
// approval of its candidate, and the mobile app with one that failed; each has
// an older one of the week before, released and stopped.
//
// Unlike the rest of the demo they are written as they stand, not decided by
// the flow: the flow would set timers, and without GitHub the dispatcher of the
// demo would take the waiting release out of its step when they fire.
func (d *loader) releases(ctx context.Context) error {
	candidate := func(repo, version, commit string) *flow.Candidate {
		return &flow.Candidate{Commit: strings.Repeat(commit, 10), Version: version,
			URL: "https://github.com/" + repo + "/releases/tag/candidate%2F" + version}
	}
	shipped := candidate(Shop, "1.3.0", "3f9c")
	failed := "https://github.com/" + Mobile + "/actions/runs/4071"
	waiting := candidate(Shop, "1.4.0", "8d21")
	pull := "https://github.com/" + Shop + "/pull/231"
	// The oldest first, as the numbers grow with each start. The first two are
	// of the period before the last 7 days.
	for _, r := range []struct {
		repo, step, reason string
		before, took       time.Duration
		state              flow.ReleaseState
	}{
		{Shop, flow.StepReleased, "merged into the default branch", 10 * 24 * time.Hour, 3 * time.Hour,
			flow.ReleaseState{Items: []int{90}, Version: "v1.1.0",
				ReleaseURL: "https://github.com/" + Shop + "/releases/tag/v1.1.0",
				Reason:     "merged into the default branch"}},
		{Mobile, flow.StepStopped, "stopped by a person", 9 * 24 * time.Hour, 5 * time.Hour,
			flow.ReleaseState{Items: []int{37}, Reason: "stopped by a person"}},
		{Shop, flow.StepReleased, "merged into the default branch", 26 * time.Hour, 2 * time.Hour,
			flow.ReleaseState{Commit: shipped.Commit, Items: []int{96, 98}, Candidate: shipped, Version: "v1.3.0",
				ReleaseURL: "https://github.com/" + Shop + "/releases/tag/v1.3.0",
				Reason:     "merged into the default branch"}},
		{Mobile, flow.StepFailed, "the run of candidate.yml ended with failure", 3 * time.Hour, 25 * time.Minute,
			flow.ReleaseState{Commit: strings.Repeat("b07e", 10), Items: []int{41},
				Run:    &flow.ReleaseRun{ID: 4071, URL: failed},
				Reason: "the run of candidate.yml ended with failure: " + failed}},
		{Shop, flow.StepApproval, "", 20 * time.Minute, 40 * time.Minute,
			flow.ReleaseState{Commit: waiting.Commit, Items: []int{101, 102, 104}, Candidate: waiting,
				Run:     &flow.ReleaseRun{ID: 4102, URL: "https://github.com/" + Shop + "/actions/runs/4102"},
				PullURL: pull, Pull: 231,
				Waiting: fmt.Sprintf("a person: approve with partition release approve %s %s %s, or merge %s. "+
					"Items: #101, #102, #104.", User, Shop, waiting.Version, pull)}},
	} {
		d.ago(r.before)
		if err := d.release(ctx, r.repo, r.step, r.reason, r.took, r.state); err != nil {
			return err
		}
	}
	return nil
}

// release writes one release with the events of its request, took before, and
// of its last step, which count as processed.
func (d *loader) release(ctx context.Context, repo, step, reason string, took time.Duration, state flow.ReleaseState) error {
	ref := store.ItemRef{Repo: repo, Kind: store.KindRelease}
	if err := d.pool.QueryRow(ctx, `SELECT nextval('release_numbers')`).Scan(&ref.Number); err != nil {
		return fmt.Errorf("demo: number of a release: %w", err)
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	change := map[string]any{"from": flow.StepNew, "to": step, "at": d.clock.UTC().Format(time.RFC3339Nano)}
	if reason != "" {
		change["reason"] = reason
	}
	payload, err := json.Marshal(change)
	if err != nil {
		return err
	}
	item := store.Item{Ref: ref, Owner: User, FlowName: flow.NameRelease, FlowVersion: flow.Release{}.Version(),
		Step: step, State: data}
	if err := d.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		return d.store.PutItem(ctx, tx, item)
	}); err != nil {
		return err
	}
	end := d.clock
	d.clock = end.Add(-took)
	_, _, err = d.store.AppendEvent(ctx, store.NewEvent{Source: store.SourceDispatcher, Type: flow.EventReleaseRequested,
		Key: "demo-release-requested/" + ref.String(), Item: &ref, Payload: []byte(`{}`)})
	d.clock = end
	if err != nil {
		return err
	}
	position, _, err := d.store.AppendEvent(ctx, store.NewEvent{Source: store.SourceDispatcher, Type: flow.EventStepChanged,
		Key: "demo-release/" + ref.String(), Item: &ref, Payload: payload})
	if err != nil {
		return err
	}
	return d.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		return d.store.MarkProcessed(ctx, tx, ref, position)
	})
}
