package store

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheStateNamesTheItemOfEachKeptWorktreeAndWhetherItEnded(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	mac := e.worker("owner", "mac", []string{repo}, claude(20))
	box := e.worker("owner", "box", nil, claude(1))
	bob := e.worker("bob", "laptop", []string{"bob/tools"}, claude(20))

	seen := 0
	happened := func(ref ItemRef, typ string) {
		t.Helper()
		seen++
		source := SourceGitHub
		if typ == eventItemReverted {
			source = SourceDispatcher
		}
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{
			Source: source, Key: fmt.Sprintf("kept/%d", seen), Type: typ, Item: &ref,
			Payload: json.RawMessage(fmt.Sprintf(`{"title":"Issue %d"}`, ref.Number)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// leased is the lease a worker got for the item, left in the step.
	leased := func(w Identity, user string, ref ItemRef, step string) KeptLease {
		t.Helper()
		if ref.Kind == KindTask {
			e.enqueueRef(ref)
		} else {
			e.enqueueFor(user, ref.Repo, ref.Number)
		}
		job := e.claim(w, free(20))
		if job == nil {
			t.Fatalf("no job for %s", ref)
		}
		e.put(Item{Ref: ref, Owner: user, FlowName: "default", FlowVersion: 1, Step: step})
		return KeptLease{JobID: job.JobID, LeaseID: job.LeaseRef.LeaseID}
	}
	issue := func(number int) ItemRef { return ItemRef{Repo: repo, Number: number} }
	of := func(number int, step string, events ...string) KeptLease {
		t.Helper()
		ref := issue(number)
		happened(ref, EventItemAccepted)
		for _, typ := range events {
			happened(ref, typ)
		}
		return leased(mac, "owner", ref, step)
	}

	merged := of(1, "merged")
	closed := of(2, "closed", EventItemClosed)
	handedOver := of(3, "handover", EventItemClosed)
	again := of(4, "handover", EventItemClosed, EventItemAccepted)
	takenBack := of(5, "new", "item.withdrawn", EventItemClosed)
	open := of(6, "implement")
	handover := of(7, "handover")
	report := of(8, "done", EventItemClosed)
	// A merge taken back opens the issue again: only a later close counts.
	reverted := of(9, "new", "item.withdrawn", EventItemClosed, eventItemReverted)
	closedAfter := of(10, "new", EventItemClosed, eventItemReverted, EventItemClosed)
	task := leased(mac, "owner", ItemRef{Repo: repo, Number: 1, Kind: KindTask}, "done")
	theirs := leased(bob, "bob", ItemRef{Repo: "bob/tools", Number: 9}, "merged")
	// A lease that is none, and a lease with the job of another.
	unknown := KeptLease{JobID: 9999, LeaseID: 9999}
	mixed := KeptLease{JobID: merged.JobID, LeaseID: closed.LeaseID}

	register := func(w Identity, kept ...KeptLease) {
		t.Helper()
		n, size := len(kept), int64(len(kept))
		if err := e.store.RegisterWorker(e.ctx, w.WorkerID,
			Registration{Slots: 1, KeptWorktrees: &n, KeptBytes: &size, Kept: kept}); err != nil {
			t.Fatal(err)
		}
	}
	register(mac, merged, closed, handedOver, again, takenBack, open, handover, report, reverted, closedAfter, task, theirs, unknown, mixed)
	// Another worker of the user may share the clones of the first.
	register(box, merged)

	kept := func(reader Reader, worker string) []KeptWorktree {
		t.Helper()
		state, err := e.store.ReadState(e.ctx, reader, nil, InWork{})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range state.Workers {
			if w.Name == worker {
				return w.Kept
			}
		}
		t.Fatalf("no worker %s", worker)
		return nil
	}
	named := func(l KeptLease, ref ItemRef, ended string) KeptWorktree {
		if ref.Kind == "" {
			ref.Kind = KindIssue
		}
		k := KeptWorktree{KeptLease: l, Item: &ref, Ended: ended}
		if ref.Kind == KindIssue {
			k.Title = fmt.Sprintf("Issue %d", ref.Number)
		}
		return k
	}
	want := []KeptWorktree{
		named(merged, issue(1), protocol.EndedMerged),
		named(closed, issue(2), protocol.EndedClosed),
		named(handedOver, issue(3), protocol.EndedClosed),
		named(again, issue(4), ""),
		named(takenBack, issue(5), protocol.EndedClosed),
		named(open, issue(6), ""),
		named(handover, issue(7), ""),
		named(report, issue(8), protocol.EndedClosed),
		named(reverted, issue(9), ""),
		named(closedAfter, issue(10), protocol.EndedClosed),
		named(task, ItemRef{Repo: repo, Number: 1, Kind: KindTask}, ""),
		// Of another user: not even for a reader who sees all.
		{KeptLease: theirs},
		{KeptLease: unknown},
		{KeptLease: mixed},
	}
	if got := kept(Reader{All: true}, "mac"); !reflect.DeepEqual(got, want) {
		for i := range got {
			t.Logf("%+v %+v", got[i], got[i].Item)
		}
		t.Fatal("not the kept worktrees wanted")
	}
	if got := kept(Reader{All: true}, "box"); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("box: %+v", got)
	}

	// The item moves to another user: its owner no longer sees it.
	e.put(Item{Ref: issue(1), Owner: "bob", FlowName: "default", FlowVersion: 1, Step: "merged"})
	reader := Reader{User: "owner", UserID: mac.UserID}
	if got := kept(reader, "box"); !reflect.DeepEqual(got, []KeptWorktree{{KeptLease: merged}}) {
		t.Errorf("an item the reader may not see is named: %+v", got)
	}

	register(box)
	if got := kept(Reader{All: true}, "box"); got != nil {
		t.Errorf("after a registration without: %+v", got)
	}
}
