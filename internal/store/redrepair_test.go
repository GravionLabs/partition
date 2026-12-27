package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"
)

// baseEvent appends base.red or base.green of the repository and returns its key.
func (e *env) baseEvent(typ, commit string) string {
	e.t.Helper()
	key := repo + "#0/" + typ + "/" + commit
	payload, err := json.Marshal(map[string]string{"repo": repo, "branch": "main", "commit": commit})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceGitHub, Key: key, Type: typ, Payload: payload}); err != nil {
		e.t.Fatal(err)
	}
	return key
}

func (e *env) sessionNames(number int, phase, key string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		return e.store.NameRepairTx(ctx, tx, BaseRepairSpec{
			Repo: repo, Number: number, Phase: phase, Via: "repair", By: "x", Key: key,
		})
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestTheRepairOfARedBaseIsAheadOfAllButTheCandidate(t *testing.T) {
	setup := func(t *testing.T) (*env, Identity, string) {
		e := newEnv(t)
		w := e.worker("owner", "mac", []string{repo}, claude(20))
		queued(e, 1, 2, 0, 3*time.Hour) // a review of another item
		queued(e, 2, 1, 0, 2*time.Hour) // a fix
		queued(e, 3, 3, 0, time.Minute) // the repair
		e.taskSession(4, candidateRole, 0)
		return e, w, e.baseEvent(eventBaseRed, "a1")
	}
	for _, tt := range []struct {
		name string
		act  func(e *env, phase string)
		want []int
	}{
		{"not named", func(*env, string) {}, []int{4, 2, 1, 3}},
		{"named", func(e *env, phase string) { e.sessionNames(3, phase, "1") }, []int{4, 3, 2, 1}},
		{"green", func(e *env, phase string) {
			e.sessionNames(3, phase, "1")
			e.baseEvent(eventBaseGreen, "a2")
		}, []int{4, 2, 1, 3}},
		{"another red phase", func(e *env, phase string) {
			e.sessionNames(3, phase, "1")
			e.baseEvent(eventBaseGreen, "a2")
			e.baseEvent(eventBaseRed, "a3")
		}, []int{4, 2, 1, 3}},
		{"the last session counts", func(e *env, phase string) {
			e.sessionNames(1, phase, "1")
			e.sessionNames(3, phase, "2")
		}, []int{4, 3, 2, 1}},
		{"a person counts before a later session", func(e *env, _ string) {
			if err := e.store.NameRepair(e.ctx, issueRef(3), "alice"); err != nil {
				e.t.Fatal(err)
			}
			phase := repo + "#0/" + eventBaseRed + "/a1"
			e.sessionNames(1, phase, "1")
		}, []int{4, 3, 2, 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, w, phase := setup(t)
			tt.act(e, phase)

			at, _ := e.places(Reader{All: true}, nil)
			waiting := map[int]bool{}
			for _, item := range e.state().WaitingJobs {
				waiting[item.Item.Number] = item.RepairsRedBase
			}
			got := e.claimed(w)

			if !slices.Equal(got, tt.want) {
				t.Errorf("order %v, want %v", got, tt.want)
			}
			ahead := tt.want[1] == 3
			if waiting[3] != ahead || waiting[1] || waiting[2] {
				t.Errorf("jobs that say they repair a red base: %v, want of 3: %v", waiting, ahead)
			}
			for i, n := range tt.want {
				if place, ok := at[issueRef(n).Name()]; ok && place != i+1 {
					t.Errorf("the place of %s is %d, want %d", strconv.Itoa(n), place, i+1)
				}
			}
		})
	}
}

func TestAPersonCannotNameTheRepairOfABaseThatIsNotRed(t *testing.T) {
	e := newEnv(t)
	if err := e.store.NameRepair(e.ctx, issueRef(3), "alice"); !errors.Is(err, ErrBaseNotRed) {
		t.Errorf("without a base event: %v", err)
	}
	e.baseEvent(eventBaseRed, "a1")
	e.baseEvent(eventBaseGreen, "a2")
	if err := e.store.NameRepair(e.ctx, issueRef(3), "alice"); !errors.Is(err, ErrBaseNotRed) {
		t.Errorf("of a green base: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'base.repair'`); n != 0 {
		t.Errorf("%d events of a repair", n)
	}
}
