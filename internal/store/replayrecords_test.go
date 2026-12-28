package store

import (
	"testing"
	"time"
)

func TestOnlyTheDailyCostLimitCountsTheSessionsOfReplays(t *testing.T) {
	e := newEnv(t)
	id := replayRun(e, 5).WorkerID
	e.limited(1, nil)
	e.session(id, usd(1.5))

	day, err := e.store.CostDay(e.ctx)
	if err != nil || day == nil || day.SpentUSD != 1.5 || !day.Reached() {
		t.Errorf("the day %+v, %v", day, err)
	}
	from, to := e.clock.Now().Add(-time.Hour), e.clock.Now().Add(time.Hour)
	left, err := e.store.Records(e.ctx, from, to, "", nil, SourceGitHub, nil, nil, ReviewQuery{})
	if err != nil || len(left.Sessions) != 0 || len(left.Waits) != 0 {
		t.Errorf("the period has %+v, %v", left.Sessions, err)
	}
	all, err := e.store.RecordsWithReplays(e.ctx, from, to, "", nil, SourceGitHub, nil, nil, ReviewQuery{})
	if err != nil || len(all.Sessions) != 1 {
		t.Errorf("with replays %+v, %v", all.Sessions, err)
	}
}
