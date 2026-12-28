package github

import (
	"context"
	"fmt"
)

// stepState is counted beside the checks of a commit that a merge train made
// before its last one (docs/flow.md#merge-train). CI may spare such a commit its
// gate, so its other checks do not make it green; one that failed still makes it
// red.
const stepState = "TRAIN_STEP"

// UseTrainSteps makes the client ask of for the commits of a repository that
// were merged inside a merge train and never tested by themselves. It is called
// before the first read of a base.
func (c *Client) UseTrainSteps(of func(ctx context.Context, repo string) (map[string]bool, error)) {
	c.trainSteps = of
}

// untested returns the commits of UseTrainSteps, none without it.
func (c *Client) untested(ctx context.Context, repo string) (map[string]bool, error) {
	if c.trainSteps == nil {
		return nil, nil
	}
	steps, err := c.trainSteps(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("the merge trains of %s: %w", repo, err)
	}
	return steps, nil
}

// noteStep adds stepState to the states of a commit that is one of the steps.
func noteStep(states map[string]int, steps map[string]bool, oid string) {
	if steps[oid] {
		states[stepState]++
	}
}
