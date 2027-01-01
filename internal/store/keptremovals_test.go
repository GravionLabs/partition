package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestARemovalOfKeptWorktreesIsAskedForAndAnsweredOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	mac := e.worker("owner", "mac", []string{repo}, claude(20))
	leased := func(number int, step string) KeptLease {
		t.Helper()
		e.enqueueFor("owner", repo, number)
		job := e.claim(mac, free(20))
		if job == nil {
			t.Fatal("no job")
		}
		e.put(Item{Ref: ItemRef{Repo: repo, Number: number}, Owner: "owner", FlowName: "default", FlowVersion: 1, Step: step})
		return KeptLease{JobID: job.JobID, LeaseID: job.LeaseRef.LeaseID}
	}
	merged, open := leased(1, "merged"), leased(2, "implement")
	n, size := 2, int64(2)
	if err := e.store.RegisterWorker(e.ctx, mac.WorkerID, Registration{
		Slots: 1, KeptWorktrees: &n, KeptBytes: &size, Kept: []KeptLease{merged, open},
	}); err != nil {
		t.Fatal(err)
	}
	orders := func() (requested, safe []KeptLease) {
		t.Helper()
		requested, safe, err := e.store.KeptOrders(e.ctx, mac.WorkerID)
		if err != nil {
			t.Fatal(err)
		}
		return requested, safe
	}
	ask := func(one *KeptLease, want int) {
		t.Helper()
		if got, err := e.store.RequestKeptRemoval(e.ctx, "owner", "mac", "boss", one); err != nil || got != want {
			t.Errorf("asked %d, %v, want %d", got, err, want)
		}
	}
	events := func(typ string) (out []keptPayload) {
		t.Helper()
		rows, err := e.pool.Query(e.ctx, `SELECT payload FROM events WHERE type = $1 ORDER BY position`, typ)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var p keptPayload
			if err := rows.Scan(&raw); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
		return out
	}

	// Only what is safe goes without a person, and with all safe.
	if requested, safe := orders(); len(requested) != 0 || !slices.Equal(safe, []KeptLease{merged}) {
		t.Errorf("orders %v, %v", requested, safe)
	}
	ask(nil, 1)
	ask(nil, 0)
	if requested, _ := orders(); !slices.Equal(requested, []KeptLease{merged}) {
		t.Errorf("all safe asked for %v", requested)
	}
	// One that is not safe goes when a person names it.
	ask(&open, 1)
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range state.Workers[0].Kept {
		if !k.Waiting {
			t.Errorf("%+v does not wait", k)
		}
	}
	for name, call := range map[string]func() (int, error){
		"an unknown worker": func() (int, error) { return e.store.RequestKeptRemoval(e.ctx, "owner", "none", "boss", nil) },
		"a lease it does not keep": func() (int, error) {
			return e.store.RequestKeptRemoval(e.ctx, "owner", "mac", "boss", &KeptLease{JobID: 99, LeaseID: 99})
		},
	} {
		if _, err := call(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}

	results := []KeptResult{{KeptLease: merged, Removed: true}, {KeptLease: open, Reason: "It runs."}}
	if err := e.store.ReportKeptRemovals(e.ctx, mac.WorkerID, "owner", "mac", results); err != nil {
		t.Fatal(err)
	}
	if requested, _ := orders(); len(requested) != 0 {
		t.Errorf("answered requests wait: %v", requested)
	}
	if got := events(EventKeptRemoved); len(got) != 1 || got[0].By != "boss" {
		t.Errorf("removed: %+v", got)
	}
	if got := events(EventKeptRefused); len(got) != 1 || got[0].Reason != "It runs." {
		t.Errorf("refused: %+v", got)
	}
	// A removal by the worker itself names nobody, and is one event however
	// often it is reported.
	for range 2 {
		if err := e.store.ReportKeptRemovals(e.ctx, mac.WorkerID, "owner", "mac", results[:1]); err != nil {
			t.Fatal(err)
		}
	}
	if got := events(EventKeptRemoved); len(got) != 2 || got[1].By != "" {
		t.Errorf("by itself: %+v", got)
	}
}
