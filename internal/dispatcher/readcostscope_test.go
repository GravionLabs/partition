package dispatcher

import (
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheStateNamesTheScopeOfTheCostLimitOfAWaitingJob(t *testing.T) {
	t.Parallel()
	job := store.WaitingJob{Reason: protocol.WaitCostLimit, CostScope: protocol.CostScopeRepository}
	got := readState(store.State{
		WaitingJobs: []store.WaitingJob{job},
		Tasks:       []store.TaskState{{Waiting: &job}},
	}, time.Time{})
	if got.WaitingJobs[0].CostScope != "repository" || got.Tasks[0].Waiting.CostScope != "repository" {
		t.Errorf("jobs %+v, task %+v", got.WaitingJobs, got.Tasks[0].Waiting)
	}
}
