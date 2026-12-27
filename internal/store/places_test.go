package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// readyToStart makes an item that is accepted with the paths and has no session
// yet, with a job put into the queue some time ago.
func readyToStart(e *env, number, waiting int, ago time.Duration, paths ...string) {
	e.t.Helper()
	ref := ItemRef{Repo: repo, Number: number}
	payload, err := json.Marshal(map[string]any{"number": number, "paths": paths})
	if err != nil {
		e.t.Fatal(err)
	}
	accepted(e, ref, work.Accepted, "a", payload)
	e.put(Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: "implement"})
	touching(e, number, waiting, ago, paths...)
}

// places returns the waiting jobs of the state: the place of each item by its
// name, and what it overlaps.
func (e *env) places(reader Reader, users map[string]string) (at map[string]int, overlaps map[string]string) {
	e.t.Helper()
	state, err := e.store.ReadState(e.ctx, reader, users, work)
	if err != nil {
		e.t.Fatal(err)
	}
	at, overlaps = map[string]int{}, map[string]string{}
	add := func(j WaitingJob) {
		at[j.Item.Name()] = j.Place
		if j.Overlaps != nil {
			overlaps[j.Item.Name()] = j.Overlaps.Name()
		}
	}
	for _, j := range state.WaitingJobs {
		add(j)
	}
	for _, task := range state.Tasks {
		if task.Waiting != nil {
			add(*task.Waiting)
		}
	}
	return at, overlaps
}

func TestThePlacesAreTheOrderOfSuccessiveClaims(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	busy(e, w, 100, "review", "internal/store/")
	// An item that is done holds nothing back.
	busy(e, w, 101, "merged", "web/")

	readyToStart(e, 1, 9, time.Minute, "internal/store/jobs.go")
	readyToStart(e, 2, 5, 2*time.Minute, "docs/a.md")
	// Behind 2 as soon as that one starts.
	readyToStart(e, 3, 4, time.Minute, "docs/a.md")
	readyToStart(e, 4, 3, time.Minute, "web/x.ts")
	readyToStart(e, 5, 0, time.Minute)
	// Jobs that waited for six hours go by age, whatever they overlap.
	readyToStart(e, 6, 0, 7*time.Hour, "internal/store/jobs.go")
	readyToStart(e, 7, 0, 8*time.Hour, "docs/a.md")
	readyToStart(e, 8, 0, time.Minute, "schema/")
	e.priority(issueRef(8), PriorityHigh)
	readyToStart(e, 9, 20, 4*time.Hour, "deploy/")
	e.priority(issueRef(9), PriorityLow)
	for number, age := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Hour} {
		task := ItemRef{Repo: repo, Number: number, Kind: KindTask}
		e.put(Item{Ref: task, FlowName: "answer", FlowVersion: 1, Step: "running"})
		id := e.enqueueRef(task)
		e.exec(`UPDATE river_job SET priority = 4, scheduled_at = now() - $2::interval WHERE id = $1`, id, age)
	}

	at, overlaps := e.places(Reader{All: true}, nil)

	var got []string
	for job := e.claim(w, Capabilities{FreeSlots: 20, Work: work}); job != nil; job = e.claim(w, Capabilities{FreeSlots: 20, Work: work}) {
		got = append(got, job.Item.Name())
	}
	if len(got) != 11 || len(at) != 11 {
		t.Fatalf("claimed %v, placed %v", got, at)
	}
	for i, name := range got {
		if at[name] != i+1 {
			t.Errorf("item %s was taken as %d and had the place %d; claims %v, places %v", name, i+1, at[name], got, at)
		}
	}
	// Later jobs pass 1, 2 and 3 for their overlap. 1 shares more with 6, at an
	// earlier place, than with the item in work; 2 and 3 share a file with 7.
	// The old ones are behind nothing.
	if want := map[string]string{"1": "6", "2": "7", "3": "7"}; fmt.Sprint(overlaps) != fmt.Sprint(want) {
		t.Errorf("overlaps %v, want %v; order %v", overlaps, want, got)
	}
}

func TestAnOverlapThatMovesNoJobIsNotNamed(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	busy(e, w, 100, "review", "a/")
	readyToStart(e, 1, 0, 2*time.Minute, "b/")
	readyToStart(e, 2, 0, time.Minute, "a/")

	at, overlaps := e.places(Reader{All: true}, nil)

	if at["1"] != 1 || at["2"] != 2 || len(overlaps) != 0 {
		t.Errorf("places %v, overlaps %v", at, overlaps)
	}
}

func TestAnOverlappedItemTheReaderMayNotSeeIsNotNamed(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	if err := e.store.CreateUser(e.ctx, "other", OnServer("")); err != nil {
		t.Fatal(err)
	}
	busy(e, w, 100, "review", "a/")
	readyToStart(e, 1, 9, time.Minute, "a/")
	readyToStart(e, 2, 0, time.Minute, "b/")
	e.exec(`UPDATE items SET owner_user_id = (SELECT id FROM users WHERE name = 'other') WHERE number = 100`)
	users := map[string]string{repo: "owner"}

	for _, tt := range []struct {
		reader Reader
		want   string
	}{{Reader{All: true}, "100"}, {Reader{User: "owner"}, ""}} {
		at, overlaps := e.places(tt.reader, users)
		if at["1"] != 2 || overlaps["1"] != tt.want {
			t.Errorf("%+v: places %v, overlaps %v, want %q", tt.reader, at, overlaps, tt.want)
		}
	}
}

func TestThePlacesAreCountedPerUser(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(20))
	e.worker("bob", "linux", []string{repo}, claude(20))
	e.enqueueFor("owner", repo, 1)
	e.enqueueFor("bob", repo, 2)
	e.enqueueFor("owner", repo, 3)

	at, _ := e.places(Reader{All: true}, nil)

	if want := map[string]int{"1": 1, "2": 1, "3": 2}; fmt.Sprint(at) != fmt.Sprint(want) {
		t.Errorf("places %v, want %v", at, want)
	}
}

// A job behind the session of its own item, a paused one and one over the cost
// of the day wait for more than a slot: they have no place, and the others
// count without them.
func TestAJobThatWaitsForMoreThanASlotHasNoPlace(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo, "o/other"}, claude(20))
	e.enqueue(repo, 1)
	if e.claim(w, free(20)) == nil {
		t.Fatal("no job")
	}
	e.enqueue(repo, 1)
	e.enqueue("o/other", 2)
	e.enqueue(repo, 3)
	check := func(want ...int) {
		t.Helper()
		state := e.state()
		var got []int
		for _, j := range state.WaitingJobs {
			got = append(got, j.Place)
		}
		if !slices.Equal(got, want) {
			t.Errorf("places %v, want %v", got, want)
		}
	}
	check(0, 1, 2)
	e.pause("o/other", "update")
	check(0, 0, 1)
	e.unpause("o/other")
	e.limited(1, time.UTC)
	cost := 2.0
	e.session(w.WorkerID, &cost)
	if got := e.state(); got.CostDay == nil || !got.CostDay.Reached() {
		t.Fatalf("cost of the day %+v", got.CostDay)
	}
	for _, j := range e.state().WaitingJobs {
		if j.Place != 0 || j.Reason != protocol.WaitCostLimit {
			t.Errorf("job %+v", j)
		}
	}
}
