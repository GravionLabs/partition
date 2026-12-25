package store

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheWeightOfAnOverlap(t *testing.T) {
	for _, c := range []struct {
		a, b []string
		want int
	}{
		{[]string{"packages/uml/src/class/"}, []string{"packages/uml/src/class/layout.ts"}, 4},
		{[]string{"packages/er/"}, []string{"packages/er/"}, 2},
		{[]string{"packages/er/src/model.ts"}, []string{"packages/er/"}, 2},
		{[]string{"AGENTS.md"}, []string{"AGENTS.md"}, 1},
		{[]string{"docs/guide/"}, []string{"docs/adr/"}, 0},
		{[]string{"packages/er"}, []string{"packages/erd/a.ts"}, 0},
		{[]string{"AGENTS.md", "a/b/c.go"}, []string{"a/b/", "AGENTS.md"}, 2},
		{[]string{"./"}, []string{"a.go"}, 0},
		{nil, []string{"a.go"}, 0},
	} {
		if got := overlapOf(c.a, c.b); got != c.want {
			t.Errorf("overlap of %v and %v = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

var work = InWork{Accepted: "item.accepted", Withdrawn: "item.withdrawn", Ended: []string{"merged", "handover"}}

// touching enqueues a new item's job with paths, put into the queue some time
// ago.
func touching(e *env, number, waiting int, ago time.Duration, paths ...string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		id, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: number}, Priority: 3, Waiting: waiting, Paths: paths,
			Session: protocol.Session{Role: "writer", Harness: "claude"},
		})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE river_job SET scheduled_at = now() - $2::interval WHERE id = $1`, id, ago)
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// busy makes an item one in work: accepted with the paths, in the step, and
// with a session that has ended.
func busy(e *env, w Identity, number int, step string, paths ...string) {
	e.t.Helper()
	ref := ItemRef{Repo: repo, Number: number}
	payload, err := json.Marshal(map[string]any{"number": number, "paths": paths})
	if err != nil {
		e.t.Fatal(err)
	}
	accepted(e, ref, work.Accepted, "a", payload)
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		return e.store.PutItem(ctx, tx, Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: step})
	})
	if err != nil {
		e.t.Fatal(err)
	}
	e.enqueue(repo, number)
	job := e.claim(w, free(20))
	if job == nil || job.Item != ref {
		e.t.Fatalf("claim of the item in work = %+v", job)
	}
	if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
		e.t.Fatal(err)
	}
}

func accepted(e *env, ref ItemRef, typ, key string, payload []byte) {
	e.t.Helper()
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{
		Source: "github", Key: ref.String() + "/" + key, Type: typ, Item: &ref, Payload: payload,
	}); err != nil {
		e.t.Fatal(err)
	}
}

// taken claims until no job is left, with the items in work of rules.
func taken(e *env, w Identity, rules InWork) []int {
	e.t.Helper()
	var got []int
	caps := Capabilities{FreeSlots: 20, Work: rules}
	for job := e.claim(w, caps); job != nil; job = e.claim(w, caps) {
		got = append(got, job.Item.Number)
		// The session ends at once and the item leaves the work, so only
		// the items set up as busy count.
		if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
			e.t.Fatal(err)
		}
	}
	return got
}

func TestAnItemWithoutOverlapGoesBeforeOneThatMoreWaitFor(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	busy(e, w, 100, "review", "internal/store/")
	touching(e, 1, 10, 2*time.Minute, "internal/store/jobs.go")
	touching(e, 2, 0, time.Minute, "docs/flow.md")
	// Without paths there is no overlap.
	touching(e, 3, 1, time.Minute)
	if got, want := taken(e, w, work), []int{3, 2, 1}; !slices.Equal(got, want) {
		t.Errorf("items in the order %v, want %v", got, want)
	}
}

func TestTheLeastOverlapIsTakenAndNoSlotStaysEmpty(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	busy(e, w, 100, "implement", "a/b/c.go", "d/")
	touching(e, 1, 5, 3*time.Minute, "a/b/c.go") // 3
	touching(e, 2, 0, time.Minute, "d/e.go")     // 1
	touching(e, 3, 0, 2*time.Minute, "a/b/")     // 2
	// Among equal overlap the most waited for goes first.
	touching(e, 4, 2, time.Minute, "a/b/") // 2
	if got, want := taken(e, w, work), []int{2, 4, 3, 1}; !slices.Equal(got, want) {
		t.Errorf("items in the order %v, want %v", got, want)
	}
}

func TestTheOverlapCountsAlsoAfterAnHour(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	busy(e, w, 100, "fix", "a.go")
	touching(e, 1, 0, 5*time.Hour, "a.go")
	touching(e, 2, 0, 2*time.Hour, "b.go")
	// With equal overlap the ones that waited for an hour go first, by age.
	touching(e, 3, 0, 3*time.Hour, "c.go")
	touching(e, 4, 9, time.Minute, "d.go")
	if got, want := taken(e, w, work), []int{3, 2, 4, 1}; !slices.Equal(got, want) {
		t.Errorf("items in the order %v, want %v", got, want)
	}
}

func TestAfterSixHoursTheAgeCountsAndNotTheOverlap(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	busy(e, w, 100, "fix", "a.go")
	touching(e, 1, 0, 361*time.Minute, "a.go")
	touching(e, 2, 0, 370*time.Minute, "a.go")
	touching(e, 3, 9, time.Minute, "b.go")
	// A review or a fix keeps its place before every new item.
	queued(e, 4, 2, 0, 0)
	if got, want := taken(e, w, work), []int{4, 2, 1, 3}; !slices.Equal(got, want) {
		t.Errorf("items in the order %v, want %v", got, want)
	}
}

func TestWhichItemsAreInWork(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(e *env, w Identity)
		// held says that item 1, which touches a.go, is held back.
		held bool
	}{
		{"in a step of work", func(e *env, w Identity) { busy(e, w, 100, "merge", "a.go") }, true},
		{"merged", func(e *env, w Identity) { busy(e, w, 100, "merged", "a.go") }, false},
		{"handed over", func(e *env, w Identity) { busy(e, w, 100, "handover", "a.go") }, false},
		{"withdrawn", func(e *env, w Identity) {
			busy(e, w, 100, "review", "a.go")
			accepted(e, ItemRef{Repo: repo, Number: 100}, work.Withdrawn, "w", []byte(`{}`))
		}, false},
		{"accepted by an event without paths", func(e *env, w Identity) { busy(e, w, 100, "review") }, false},
		{"in another repository", func(e *env, w Identity) {
			busy(e, w, 100, "review", "a.go")
			if _, err := e.pool.Exec(e.ctx, `UPDATE items SET repo = 'o/other'`); err != nil {
				e.t.Fatal(err)
			}
		}, false},
		{"without a session", func(e *env, w Identity) {
			ref := ItemRef{Repo: repo, Number: 100}
			accepted(e, ref, work.Accepted, "a", []byte(`{"paths":["a.go"]}`))
			if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
				return e.store.PutItem(ctx, tx, Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: "implement"})
			}); err != nil {
				e.t.Fatal(err)
			}
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "mac", []string{repo}, claude(20))
			c.set(e, w)
			touching(e, 1, 1, 2*time.Minute, "a.go")
			touching(e, 2, 0, time.Minute)
			want := []int{1, 2}
			if c.held {
				want = []int{2, 1}
			}
			if got := taken(e, w, work); !slices.Equal(got, want) {
				t.Errorf("items in the order %v, want %v", got, want)
			}
		})
	}
}

// Two claims at the same moment give different items, and the second sees what
// the first took: of two that change the same file only one starts.
func TestClaimsAtTheSameMomentSeeEachOther(t *testing.T) {
	for range 10 {
		e := newEnv(t)
		first := e.worker("owner", "mac", []string{repo}, claude(1))
		second := e.worker("owner", "server", []string{repo}, claude(1))
		for number, path := range map[int]string{1: "a.go", 2: "a.go", 3: "b.go"} {
			touching(e, number, 3-number, time.Minute, path)
			accepted(e, ItemRef{Repo: repo, Number: number}, work.Accepted, "a", []byte(`{"paths":["`+path+`"]}`))
			if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
				return e.store.PutItem(ctx, tx, Item{
					Ref: ItemRef{Repo: repo, Number: number}, FlowName: "default", FlowVersion: 1, Step: "implement",
				})
			}); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		var numbers [2]int
		for i, id := range []Identity{first, second} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				job, err := e.store.ClaimJob(e.ctx, id.WorkerID, Capabilities{FreeSlots: 1, Work: work})
				if err != nil || job == nil {
					t.Errorf("claim: %+v, %v", job, err)
					return
				}
				numbers[i] = job.Item.Number
			}()
		}
		wg.Wait()
		slices.Sort(numbers[:])
		if numbers != [2]int{1, 3} {
			t.Fatalf("items %v, want 1 and 3", numbers)
		}
	}
}
