package store

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// atMost are the rules of the items in work with a limit for the repository.
func atMost(n int) InWork {
	rules := work
	rules.Limits = map[string]int{strings.ToLower(repo): n}
	return rules
}

func (e *env) reasons(rules InWork) map[int]string {
	e.t.Helper()
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, rules)
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[int]string{}
	for _, j := range state.WaitingJobs {
		out[j.Item.Number] = j.Reason
		if held := j.Reason == protocol.WaitOpenItemsLimit; held && j.Place != 0 {
			e.t.Errorf("#%d is held and has place %d", j.Item.Number, j.Place)
		}
	}
	return out
}

func TestAtTheLimitNoNewItemStartsAndTheOthersGoOn(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo, "o/other"}, claude(9))
	busy(e, w, 1, "review")
	busy(e, w, 2, "fix")
	// Neither of these is in work.
	busy(e, w, 3, "merged")
	busy(e, w, 4, "handover")
	readyToStart(e, 5, 0, 0)
	touching(e, 1, 0, 0)
	e.enqueueFor("owner", "o/other", 6)
	task := e.enqueueRef(ItemRef{Repo: repo, Number: 7, Kind: KindTask})

	if got := e.reasons(atMost(2)); got[5] != protocol.WaitOpenItemsLimit || got[1] == protocol.WaitOpenItemsLimit || got[6] == protocol.WaitOpenItemsLimit {
		t.Errorf("reasons %v", got)
	}
	if got := e.reasons(atMost(3)); got[5] != protocol.WaitQueued {
		t.Errorf("below the limit #5 waits for %q", got[5])
	}
	if got := e.reasons(work); got[5] != protocol.WaitQueued {
		t.Errorf("without a limit #5 waits for %q", got[5])
	}

	got := taken(e, w, atMost(2))
	slices.Sort(got)
	if !slices.Equal(got, []int{1, 6, 7}) {
		t.Errorf("taken at the limit: %v, want 1, 6 and the task 7 (%d)", got, task)
	}
	if got := taken(e, w, atMost(3)); !slices.Equal(got, []int{5}) {
		t.Errorf("taken below the limit: %v, want 5", got)
	}
}

func TestAnItemThatWasStartedGoesOnAboveALimitOfZero(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(9))
	// Its first session was lost: it is at its first step again.
	busy(e, w, 1, "implement")
	touching(e, 1, 0, 0)
	readyToStart(e, 2, 0, 0)

	if got := taken(e, w, atMost(0)); !slices.Equal(got, []int{1}) {
		t.Errorf("taken %v, want 1 alone", got)
	}
	if got := e.reasons(atMost(0)); got[2] != protocol.WaitOpenItemsLimit {
		t.Errorf("reasons %v", got)
	}
}

func TestAPauseIsTheReasonBeforeTheLimit(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	readyToStart(e, 1, 0, 0)
	e.pause(repo, "")
	if got := e.reasons(atMost(0)); got[1] != protocol.WaitPaused {
		t.Errorf("reasons %v", got)
	}
}

func TestClaimsAtTheSameMomentDoNotPassTheLimit(t *testing.T) {
	e := newEnv(t)
	var workers []Identity
	for _, name := range []string{"a", "b", "c", "d"} {
		workers = append(workers, e.worker("owner", name, []string{repo}, claude(1)))
	}
	for n := 1; n <= 8; n++ {
		readyToStart(e, n, 0, 0)
	}
	rules := free(1)
	rules.Work = atMost(2)
	var wg sync.WaitGroup
	jobs := make([]*ClaimedJob, len(workers))
	for i, w := range workers {
		wg.Go(func() {
			var err error
			if jobs[i], err = e.store.ClaimJob(e.ctx, w.WorkerID, rules); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	given := 0
	for _, job := range jobs {
		if job != nil {
			given++
		}
	}
	if given != 2 {
		t.Errorf("%d items were started, the limit is 2", given)
	}
}
