package store

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func (e *env) state() State {
	e.t.Helper()
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil {
		e.t.Fatal(err)
	}
	return state
}

func (e *env) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, query, args...); err != nil {
		e.t.Fatal(err)
	}
}

func TestAWaitingJobNamesWhyNoWorkerTakesIt(t *testing.T) {
	e := newEnv(t)
	repos := []string{"o/r"}
	seenAgo := func(id Identity, age time.Duration) {
		e.exec(`UPDATE workers SET last_seen = $2 WHERE id = $1`, id.WorkerID, e.clock.Now().Add(-age))
	}
	atLimit := func(id Identity, resets time.Time) {
		if _, err := e.store.ClaimJob(e.ctx, id.WorkerID, Capabilities{Accounts: []protocol.Account{
			{Harness: "claude", Account: "personal", AtLimit: true, ResetsAt: &resets},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	// busy takes another job of the user with the only slot.
	busy := func(user string, id Identity) {
		e.enqueueFor(user, "o/r", 1000+int(id.WorkerID))
		if e.claim(id, free(1)) == nil {
			e.t.Fatal("no job to be busy with")
		}
	}
	for number, tt := range []struct {
		name  string
		setup func(user string) []Identity
		needs []string
		want  string
	}{
		{"no worker", func(user string) []Identity {
			if err := e.store.GrantRepo(e.ctx, user, "o/r", OnServer("")); err != nil {
				e.t.Fatal(err)
			}
			return nil
		}, nil, protocol.WaitNoWorker},
		{"repository not granted", func(user string) []Identity {
			return []Identity{e.worker(user, "w", []string{"o/other"}, claude(1))}
		}, nil, protocol.WaitNotGranted},
		{"revoked", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1))
			e.exec(`UPDATE workers SET revoked_at = now() WHERE id = $1`, id.WorkerID)
			return nil
		}, nil, protocol.WaitNoWorker},
		{"silent, without the tags", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1))
			seenAgo(id, 2*time.Minute+time.Second)
			return []Identity{id}
		}, []string{"macos"}, protocol.WaitNoWorkerSeen},
		{"never seen", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1))
			e.exec(`UPDATE workers SET last_seen = NULL WHERE id = $1`, id.WorkerID)
			return []Identity{id}
		}, nil, protocol.WaitNoWorkerSeen},
		{"seen two minutes ago", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1))
			seenAgo(id, 2*time.Minute)
			return []Identity{id}
		}, nil, protocol.WaitQueued},
		{"no tags, no slot", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1, "linux"))
			busy(user, id)
			return []Identity{id}
		}, []string{"linux", "macos"}, protocol.WaitNoWorkerWithTags},
		{"the worker with the tags is silent", func(user string) []Identity {
			mac := e.worker(user, "mac", repos, claude(1, "macos"))
			seenAgo(mac, time.Hour)
			return []Identity{e.worker(user, "server", repos, claude(1))}
		}, []string{"macos"}, protocol.WaitNoWorkerWithTags},
		{"no free slot, at its limit", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1))
			busy(user, id)
			atLimit(id, e.clock.Now().Add(time.Hour))
			return []Identity{id}
		}, nil, protocol.WaitNoFreeSlot},
		{"accounts at their limit", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1))
			atLimit(id, e.clock.Now().Add(time.Hour))
			return nil
		}, nil, protocol.WaitAccountsAtLimit},
		{"the limit is over", func(user string) []Identity {
			id := e.worker(user, "w", repos, claude(1))
			atLimit(id, e.clock.Now().Add(-time.Second))
			return []Identity{id}
		}, nil, protocol.WaitQueued},
		{"another harness", func(user string) []Identity {
			return []Identity{e.worker(user, "w", repos, Registration{Harnesses: []protocol.Harness{{Harness: "codex"}}, Slots: 1})}
		}, nil, protocol.WaitAccountsAtLimit},
		{"one of two can take it", func(user string) []Identity {
			full := e.worker(user, "full", repos, claude(1))
			busy(user, full)
			return []Identity{e.worker(user, "free", repos, claude(1, "macos"))}
		}, []string{"macos"}, protocol.WaitQueued},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e.t = t
			user := "user" + string(rune('a'+number))
			if err := e.store.CreateUser(e.ctx, user, OnServer("")); err != nil {
				t.Fatal(err)
			}
			workers := tt.setup(user)
			job := e.enqueueFor(user, "o/r", number+1, tt.needs...)
			i := slices.IndexFunc(e.state().WaitingJobs, func(j WaitingJob) bool { return j.JobID == job })
			if i < 0 {
				t.Fatal("the job does not wait")
			}
			got := e.state().WaitingJobs[i]
			if got.Reason != tt.want || !slices.Equal(got.Needs, tt.needs) {
				t.Errorf("reason %q needs %v, want %q %v", got.Reason, got.Needs, tt.want, tt.needs)
			}
			// A job has a place exactly when a free slot is all it waits for. The
			// worker of "no free slot, at its limit" could not take it then either.
			placed := tt.name != "no free slot, at its limit" &&
				(tt.want == protocol.WaitQueued || tt.want == protocol.WaitNoFreeSlot)
			if (got.Place == 1) != placed || !placed && got.Place != 0 {
				t.Errorf("place %d, placed %t", got.Place, placed)
			}
			// The claim agrees: it gives the job to one of them when it is only
			// queued.
			if tt.want != protocol.WaitQueued {
				return
			}
			taken := false
			for _, id := range workers {
				claimed := e.claim(id, free(1))
				taken = taken || claimed != nil && claimed.JobID == job
			}
			if !taken {
				t.Error("no worker takes the queued job")
			}
		})
	}
}

func TestTheStateHasTheTitleOfTheLastAcceptance(t *testing.T) {
	e := newEnv(t)
	put := func(number int) ItemRef {
		ref := ItemRef{Repo: "o/r", Number: number}
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			return e.store.PutItem(ctx, tx, Item{Ref: ref, FlowName: "default", FlowVersion: 1, Step: "new"})
		}); err != nil {
			t.Fatal(err)
		}
		return ref
	}
	first, second := put(1), put(2)
	for _, ev := range []struct {
		source, key, payload string
		item                 ItemRef
	}{
		{SourceGitHub, "a", `{"title":"old"}`, first},
		{SourceGitHub, "b", `{"title":"new"}`, first},
		// A session may name its events as it likes.
		{WorkerSource("owner", "w"), "c", `{"title":"forged"}`, first},
		// An acceptance of before the title.
		{SourceGitHub, "d", `{"number":2}`, second},
	} {
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{
			Source: ev.source, Key: ev.key, Type: EventItemAccepted, Item: &ev.item, Payload: json.RawMessage(ev.payload),
		}); err != nil {
			t.Fatal(err)
		}
	}
	items := e.state().Items
	if len(items) != 2 || items[0].Title != "new" || items[1].Title != "" {
		t.Errorf("items %+v", items)
	}
}
