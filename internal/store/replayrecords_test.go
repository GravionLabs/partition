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

func TestTheConflictsOfReplaysAreLeftOut(t *testing.T) {
	e := newEnv(t)
	replayRun(e, 5)
	replayed, ordinary := ItemRef{Repo: "o/r", Number: 1}, ItemRef{Repo: "o/r", Number: 9}
	result := `{"result":{"conflict_files":["a.go"]}}`
	e.appendPayload(SourceDispatcher, "result/1", EventJobResult, &replayed, result)
	e.appendPayload(SourceDispatcher, "result/9", EventJobResult, &ordinary, result)
	from, to := e.clock.Now().Add(-time.Hour), e.clock.Now().Add(time.Hour)

	conflicts, err := e.store.ConflictResults(e.ctx, "O/R", from)
	if err != nil || len(conflicts) != 1 || conflicts[0].Item.Number != 9 {
		t.Errorf("the conflict results %+v, %v", conflicts, err)
	}
	left, err := e.store.Records(e.ctx, from, to, "", nil, SourceGitHub, nil, nil, ReviewQuery{})
	if err != nil || len(left.Conflicts) != 1 || left.Conflicts[0].Item.Number != 9 {
		t.Errorf("the conflicts of the period %+v, %v", left.Conflicts, err)
	}
	all, err := e.store.RecordsWithReplays(e.ctx, from, to, "", nil, SourceGitHub, nil, nil, ReviewQuery{})
	if err != nil || len(all.Conflicts) != 2 {
		t.Errorf("with replays %+v, %v", all.Conflicts, err)
	}
}
