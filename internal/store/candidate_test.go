package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// taskSession leaves a waiting session of the task n with the role, waiting
// since ago.
func (e *env) taskSession(n int, role string, ago time.Duration, needs ...string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		id, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: n, Kind: KindTask}, Needs: needs, Priority: taskPriority,
			Session: protocol.Session{Role: role, Harness: "claude"},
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

// otherSessions leaves a fix, a repair, a review, a high issue, two normal ones,
// one of them old, and two tasks.
func (e *env) otherSessions() {
	e.t.Helper()
	queued(e, 1, 1, 0, 3*time.Hour) // a fix
	queued(e, 2, 1, 0, 2*time.Hour) // a repair
	queued(e, 3, 2, 0, time.Hour)   // a review
	queued(e, 4, 3, 0, time.Minute) // high
	queued(e, 5, 3, 9, 7*time.Hour) // normal, older than every other
	queued(e, 6, 3, 0, time.Minute)
	e.priority(issueRef(4), PriorityHigh)
	e.taskSession(7, "observe", 8*time.Hour)
	e.taskSession(8, "release-check", time.Minute)
}

func TestTheSessionThatTriesACandidateGoesAheadOfAllOthers(t *testing.T) {
	for _, tt := range []struct {
		name      string
		candidate bool
		want      []int
	}{
		{"without it", false, []int{1, 2, 3, 4, 7, 5, 6, 8}},
		{"with it", true, []int{9, 1, 2, 3, 4, 7, 5, 6, 8}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "mac", []string{repo}, claude(20))
			e.otherSessions()
			if tt.candidate {
				e.taskSession(9, candidateRole, 0)
			}

			at, _ := e.places(Reader{All: true}, nil)
			got := e.claimed(w)

			if !slices.Equal(got, tt.want) {
				t.Errorf("order %v, want %v", got, tt.want)
			}
			// The places of the read side are the order of the claims; those of
			// the tasks are read with the tasks, which are no items here.
			for i, n := range tt.want {
				if place, ok := at[issueRef(n).Name()]; ok && place != i+1 {
					t.Errorf("the place of %d is %d, want %d; places %v", n, place, i+1, at)
				}
			}
		})
	}
}

// The role alone does not put a session ahead: it has to be that of a task.
func TestASessionOfAnIssueWithTheRoleCandidateKeepsItsPlace(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	queued(e, 1, 1, 0, time.Hour)
	queued(e, 2, 3, 0, time.Minute)
	e.exec(`UPDATE river_job SET args = jsonb_set(args, '{session,role}', '"candidate"') WHERE (args->>'number')::integer = 2`)

	if got, want := e.claimed(w), []int{1, 2}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func TestTheSessionOfACandidateIsHeldByTheRulesOfTheClaim(t *testing.T) {
	setup := func(t *testing.T, needs ...string) (*env, Identity) {
		e := newEnv(t)
		w := e.worker("owner", "mac", []string{repo}, claude(20))
		queued(e, 1, 3, 0, time.Minute)
		task := ItemRef{Repo: repo, Number: 2, Kind: KindTask}
		e.put(Item{Ref: task, FlowName: "candidate", FlowVersion: 1, Step: "running"})
		e.taskSession(2, candidateRole, 0, needs...)
		return e, w
	}
	reason := func(e *env) (string, int) {
		e.t.Helper()
		for _, task := range e.state().Tasks {
			if task.Ref.Number == 2 && task.Waiting != nil {
				return task.Waiting.Reason, task.Waiting.Place
			}
		}
		e.t.Fatal("the task has no waiting session")
		return "", 0
	}

	t.Run("tags", func(t *testing.T) {
		e, w := setup(t, "macos")
		if r, place := reason(e); r != protocol.WaitNoWorkerWithTags || place != 0 {
			t.Errorf("reason %q, place %d", r, place)
		}
		if got, want := e.claimed(w), []int{1}; !slices.Equal(got, want) {
			t.Errorf("a worker without the tag took %v, want %v", got, want)
		}
	})
	t.Run("first place", func(t *testing.T) {
		e, _ := setup(t)
		if r, place := reason(e); r != protocol.WaitQueued && r != protocol.WaitNoFreeSlot || place != 1 {
			t.Errorf("reason %q, place %d", r, place)
		}
	})
	t.Run("slots", func(t *testing.T) {
		e, w := setup(t)
		if job := e.claim(w, free(0)); job != nil {
			t.Errorf("a worker without a free slot took %s", job.Item.Name())
		}
	})
	t.Run("limit of the slots", func(t *testing.T) {
		e, w := setup(t)
		e.limit(0, time.Time{})
		if job := e.claim(w, free(20)); job != nil {
			t.Errorf("a worker limited to 0 took %s", job.Item.Name())
		}
	})
	t.Run("pause", func(t *testing.T) {
		e, w := setup(t)
		e.pause("", "update")
		if job := e.claim(w, free(20)); job != nil {
			t.Errorf("a paused claim took %s", job.Item.Name())
		}
	})
	t.Run("cost limit", func(t *testing.T) {
		e := newEnv(t)
		w := e.worker("owner", "mac", []string{repo}, claude(20))
		e.enqueue(repo, 1)
		e.limited(1, nil)
		cost := 2.0
		e.session(w.WorkerID, &cost)
		e.taskSession(2, candidateRole, 0)
		if job := e.claim(w, free(20)); job != nil {
			t.Errorf("a claim at the cost limit took %s", job.Item.Name())
		}
	})
	t.Run("grant", func(t *testing.T) {
		e, w := setup(t)
		e.exec(`DELETE FROM user_repos`)
		if job := e.claim(w, free(20)); job != nil {
			t.Errorf("a claim without a grant took %s", job.Item.Name())
		}
	})
}
