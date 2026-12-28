package store

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// atMost are the rules of the items in work with a limit for the repository.
func atMost(n int) InWork {
	rules := work
	rules.Merging = "merge"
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

func TestWhichBoundKeepsANewItemFromItsStart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		limit int
		steps []string
		red   bool
		want  string
	}{
		"nothing in work":              {limit: 1},
		"below the limit":              {limit: 2, steps: []string{"review"}},
		"at the limit":                 {limit: 2, steps: []string{"review", "fix"}, want: "places"},
		"merge takes no place":         {limit: 2, steps: []string{"merge", "merge", "fix"}},
		"back from merge at fix":       {limit: 2, steps: []string{"merge", "fix", "fix"}, want: "places"},
		"one below twice the limit":    {limit: 2, steps: []string{"merge", "merge", "merge"}},
		"twice the limit":              {limit: 2, steps: []string{"merge", "merge", "merge", "fix"}, want: "all"},
		"twice the limit, all merging": {limit: 1, steps: []string{"merge", "merge"}, want: "all"},
		"both bounds":                  {limit: 1, steps: []string{"merge", "fix"}, want: "places"},
		"red base":                     {limit: 2, steps: []string{"merge", "fix"}, red: true, want: "places"},
		"red base below the limit":     {limit: 2, steps: []string{"merge"}, red: true},
		"limit of 0":                   {limit: 0, want: "places"},
	} {
		if got := openItemsBound(c.limit, c.steps, "merge", c.red); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// bounds returns the bound that holds each waiting job back.
func (e *env) bounds(rules InWork) map[int]string {
	e.t.Helper()
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, rules)
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[int]string{}
	for _, j := range state.WaitingJobs {
		out[j.Item.Number] = j.OpenItemsBound
	}
	return out
}

func TestItemsAtMergeTakeAPlaceOnlyWhileTheBaseIsRed(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(9))
	busy(e, w, 1, "merge")
	readyToStart(e, 2, 0, 0)

	e.baseEvent(eventBaseRed, "a1")
	if got := e.bounds(atMost(1)); got[2] != protocol.OpenItemsPlaces {
		t.Errorf("on a red base the bounds are %v", got)
	}
	if got := taken(e, w, atMost(1)); len(got) != 0 {
		t.Errorf("taken on a red base: %v", got)
	}
	e.baseEvent(eventBaseGreen, "a2")
	if got := e.reasons(atMost(1)); got[2] != protocol.WaitQueued {
		t.Errorf("on a green base #2 waits for %q", got[2])
	}
	if got := taken(e, w, atMost(1)); !slices.Equal(got, []int{2}) {
		t.Errorf("taken on a green base: %v, want 2", got)
	}
}

func TestAtTwiceTheLimitNoNewItemStartsAndTheOthersGoOn(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(9))
	busy(e, w, 1, "merge")
	busy(e, w, 2, "merge")
	touching(e, 1, 0, 0)
	readyToStart(e, 3, 0, 0)

	if got := e.reasons(atMost(1)); got[3] != protocol.WaitOpenItemsLimit {
		t.Errorf("reasons %v", got)
	}
	if got := e.bounds(atMost(1)); got[3] != protocol.OpenItemsAll || got[1] != "" {
		t.Errorf("bounds %v", got)
	}
	if got := taken(e, w, atMost(1)); !slices.Equal(got, []int{1}) {
		t.Errorf("taken %v, want 1 alone", got)
	}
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

func (e *env) pauseNewItems(repo string) (Pause, bool) {
	e.t.Helper()
	held, changed, err := e.store.PauseNewItems(e.ctx, repo, "drain", "alice")
	if err != nil {
		e.t.Fatal(err)
	}
	return held, changed
}

func TestAPauseOfNewItemsLetsStartedOnesGoOn(t *testing.T) {
	for _, scope := range []string{"", strings.ToUpper(repo)} {
		// The pause holds with a limit, without one and without any rules.
		for name, rules := range map[string]InWork{"limit": atMost(9), "no limit": work, "no rules": {}} {
			t.Run(scope+"/"+name, func(t *testing.T) {
				e := newEnv(t)
				w := e.worker("owner", "mac", []string{repo, "o/other"}, claude(9))
				busy(e, w, 1, "review")
				touching(e, 1, 0, 0)
				readyToStart(e, 2, 0, 0)
				e.enqueueFor("owner", "o/other", 3)
				e.enqueueRef(ItemRef{Repo: repo, Number: 4, Kind: KindTask})
				if _, changed := e.pauseNewItems(scope); !changed {
					t.Fatal("the pause changed nothing")
				}

				if got := e.reasons(rules); got[2] != protocol.WaitPaused || got[1] == protocol.WaitPaused || (got[3] == protocol.WaitPaused) != (scope == "") {
					t.Errorf("reasons %v", got)
				}
				want := []int{1, 4}
				if scope != "" {
					want = []int{1, 3, 4}
				}
				got := taken(e, w, rules)
				slices.Sort(got)
				if !slices.Equal(got, want) {
					t.Errorf("taken %v, want %v", got, want)
				}
				e.unpause(scope)
				if got := taken(e, w, rules); !slices.Contains(got, 2) {
					t.Errorf("taken after the pause %v, want 2 too", got)
				}
			})
		}
	}
}

func TestTheLimitHoldsAgainAfterAPauseOfNewItems(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(9))
	busy(e, w, 1, "review")
	readyToStart(e, 2, 0, 0)
	rules := atMost(1)
	e.pauseNewItems(repo)
	if got := e.reasons(rules); got[2] != protocol.WaitPaused {
		t.Errorf("reasons under the pause %v", got)
	}
	e.unpause(repo)
	if got := e.reasons(rules); got[2] != protocol.WaitOpenItemsLimit {
		t.Errorf("reasons after the pause %v", got)
	}
	if got := taken(e, w, rules); slices.Contains(got, 2) {
		t.Errorf("taken after the pause %v, want not 2", got)
	}
}

func TestAPauseOfEverythingReplacesOneOfNewItems(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	e.pauseNewItems("")
	pauses, err := e.store.Pauses(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, full := pauses.Covering(repo); full {
		t.Error("a pause of new items stops everything")
	}
	e.clock.Advance(time.Hour)
	held, changed, err := e.store.Pause(e.ctx, "", "update", "bob")
	if err != nil || !changed || !held.Replaced || held.Kind != "" {
		t.Errorf("pause of everything: %+v, changed %v, %v", held, changed, err)
	}
	if held, changed := e.pauseNewItems(""); changed || held.Reason != "update" {
		t.Errorf("a pause of new items weakened that of everything: %+v", held)
	}
	e.clock.Advance(time.Minute)
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		paused, err := e.store.PausedTx(ctx, tx, repo, e.clock.Now())
		if paused != time.Minute {
			t.Errorf("paused for %s, want the minute under the pause of everything", paused)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !e.unpause("") || e.unpause("") {
		t.Error("one unpause does not end it")
	}
}

func TestClaimsAtTheSameMomentPassNeitherBound(t *testing.T) {
	for name, c := range map[string]struct{ merging, want int }{
		"the limit":       {merging: 0, want: 2},
		"twice the limit": {merging: 3, want: 1},
	} {
		t.Run(name, func(t *testing.T) { claimTogether(t, c.merging, c.want) })
	}
}

// claimTogether lets four workers claim new items at the same moment under a
// limit of 2, with so many items at merge, and checks how many start.
func claimTogether(t *testing.T, merging, want int) {
	t.Helper()
	e := newEnv(t)
	busyWorker := e.worker("owner", "before", []string{repo}, claude(9))
	for n := range merging {
		busy(e, busyWorker, 101+n, "merge")
	}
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
	if given != want {
		t.Errorf("%d items were started, want %d", given, want)
	}
}
