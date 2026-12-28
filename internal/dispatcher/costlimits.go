// The limits of the known cost of the kinds of task that have some: observe,
// learn, project-review, breakdown and onboard. All are of one repository.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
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

// DefaultCostLimits are the limits of a kind without a setting.
func DefaultCostLimits(kind string) CostLimits {
	run, week := config.DefaultTaskCostLimits(kind)
	return CostLimits{RunCostUSD: run, WeekCostUSD: week}
}

// costLimitsOf are the limits of a kind: those of its setting, and the defaults
// for what the setting leaves out.
func costLimitsOf(ctx context.Context, s *store.Store, kind string) (CostLimits, error) {
	limits := DefaultCostLimits(kind)
	value, err := instanceSetting(ctx, s, protocol.TaskSetting(kind))
	if err != nil || value == nil {
		return limits, err
	}
	stored, err := config.ParseTaskLimits(value)
	if err != nil {
		return CostLimits{}, fmt.Errorf("setting %s: %w", protocol.TaskSetting(kind), err)
	}
	if stored != nil && stored.RunCostUSD != nil {
		limits.RunCostUSD = *stored.RunCostUSD
	}
	if stored != nil && stored.WeekCostUSD != nil {
		limits.WeekCostUSD = *stored.WeekCostUSD
	}
	return limits, nil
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
	// Read outside the transaction: a change that is made meanwhile holds for
	// the next start.
	limits, err := costLimitsOf(ctx, s, kind)
	if err != nil {
		return "", err
	}
	return limits.passed(runs, week), nil
}

// passed says which of the limits the runs pass, empty when none is. runs, the
// newest first, and week are those of taskRuns.
func (limits CostLimits) passed(runs []store.TaskRun, week float64) string {
	var passed []string
	if len(runs) > 0 && runs[0].CostUSD > limits.RunCostUSD {
		passed = append(passed, fmt.Sprintf("%s cost $%.2f, more than $%.2f a run", runs[0].Ref, runs[0].CostUSD, limits.RunCostUSD))
	}
	if week > limits.WeekCostUSD {
		passed = append(passed, fmt.Sprintf("the runs of the last 7 days cost $%.2f, more than $%.2f", week, limits.WeekCostUSD))
	}
	return strings.Join(passed, "; ")
}
