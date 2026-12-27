// The limits of the known cost of the kinds of task that have some: observe,
// learn, project-review, breakdown and onboard. All are of one repository.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// costWeek is the span of the limit of the cost of several runs.
const costWeek = 7 * 24 * time.Hour

// CostLimits are the limits of the known cost of one kind of task in one
// repository.
type CostLimits struct {
	RunCostUSD  float64 `json:"run_cost_usd"`
	WeekCostUSD float64 `json:"week_cost_usd"`
}

// costKind is what tells the limits of one kind from those of another.
type costKind struct {
	// event records the limits, key is the start of its key.
	event, key string
	defaults   CostLimits
}

var costKinds = map[string]costKind{
	flow.KindObserve: {EventObserveLimits, "observe-limits/", CostLimits{
		RunCostUSD: flow.DefaultObserveRunCostUSD, WeekCostUSD: flow.DefaultObserveWeekCostUSD}},
	flow.KindLearn: {EventLearnLimits, "learn-limits/", CostLimits{
		RunCostUSD: flow.DefaultLearnRunCostUSD, WeekCostUSD: flow.DefaultLearnWeekCostUSD}},
	flow.KindProjectReview: {EventProjectReviewLimits, "project-review-limits/", CostLimits{
		RunCostUSD: flow.DefaultProjectReviewRunCostUSD, WeekCostUSD: flow.DefaultProjectReviewWeekCostUSD}},
	flow.KindBreakdown: {EventBreakdownLimits, "breakdown-limits/", CostLimits{
		RunCostUSD: flow.DefaultBreakdownRunCostUSD, WeekCostUSD: flow.DefaultBreakdownWeekCostUSD}},
	flow.KindOnboard: {EventOnboardLimits, "onboard-limits/", CostLimits{
		RunCostUSD: flow.DefaultOnboardRunCostUSD, WeekCostUSD: flow.DefaultOnboardWeekCostUSD}},
}

// DefaultCostLimits are the limits of a kind without a setting.
func DefaultCostLimits(kind string) CostLimits {
	return costKinds[kind].defaults
}

// lastCostLimits returns the last recorded limits of a kind and the position of
// their event, the defaults and zero without one.
func lastCostLimits(ctx context.Context, s *store.Store, kind string) (CostLimits, int64, error) {
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, costKinds[kind].event, time.Time{})
	if err != nil || len(all) == 0 {
		return DefaultCostLimits(kind), 0, err
	}
	last := all[len(all)-1]
	var limits CostLimits
	if err := json.Unmarshal(last.Payload, &limits); err != nil {
		return CostLimits{}, 0, fmt.Errorf("event %d: %w", last.Position, err)
	}
	return limits, last.Position, nil
}

// RecordCostLimits writes the limits of a kind to the log when they differ from
// the ones that hold.
func RecordCostLimits(ctx context.Context, s *store.Store, kind string, limits CostLimits) error {
	of, ok := costKinds[kind]
	if !ok {
		return fmt.Errorf("the kind %s has no cost limits", kind)
	}
	held, position, err := lastCostLimits(ctx, s, kind)
	if err != nil || held == limits {
		return err
	}
	payload, err := json.Marshal(limits)
	if err != nil {
		return err
	}
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: of.key + strconv.FormatInt(position, 10),
		Type: of.event, Payload: payload,
	})
	return err
}

// taskRuns returns the runs of a kind in a repository that started within the
// last 7 days or before, the newest first, and the known cost of the last 7
// days. A dropped task is no run; what its sessions cost before it was dropped
// was spent and counts for the 7 days.
func taskRuns(ctx context.Context, s *store.Store, tx store.Tx, repo, kind string, now time.Time) ([]store.TaskRun, float64, error) {
	runs, err := s.TaskRunsTx(ctx, tx, repo, kind, flow.EventTaskRequested, now.Add(-costWeek))
	if err != nil {
		return nil, 0, err
	}
	var week float64
	for _, run := range runs {
		week += run.RecentUSD
	}
	return slices.DeleteFunc(runs, func(r store.TaskRun) bool { return r.Step == flow.StepDropped }), week, nil
}

// costPassed refuses a start after the last run cost more than the limit of one
// run, or while the runs of 7 days cost more than theirs. runs are those of
// taskRuns.
func costPassed(ctx context.Context, s *store.Store, kind string, runs []store.TaskRun, week float64) error {
	passed, err := costsPassed(ctx, s, kind, runs, week)
	if err == nil && passed != "" {
		err = errors.New(passed + ": a person allows the next one with --allow-cost")
	}
	return err
}

// costsPassed says which limits of a kind are passed, empty when none is.
func costsPassed(ctx context.Context, s *store.Store, kind string, runs []store.TaskRun, week float64) (string, error) {
	// Read outside the transaction: the limits change only when the dispatcher
	// starts.
	limits, _, err := lastCostLimits(ctx, s, kind)
	if err != nil {
		return "", err
	}
	var passed []string
	if len(runs) > 0 && runs[0].CostUSD > limits.RunCostUSD {
		passed = append(passed, fmt.Sprintf("%s cost $%.2f, more than $%.2f a run", runs[0].Ref, runs[0].CostUSD, limits.RunCostUSD))
	}
	if week > limits.WeekCostUSD {
		passed = append(passed, fmt.Sprintf("the runs of the last 7 days cost $%.2f, more than $%.2f", week, limits.WeekCostUSD))
	}
	return strings.Join(passed, "; "), nil
}
