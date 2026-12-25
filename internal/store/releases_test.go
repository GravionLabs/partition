package store

import (
	"errors"
	"testing"
	"time"
)

func newRelease(repo string) NewRelease {
	return NewRelease{Repo: repo, Flow: "release", Version: 1, Requested: "release.requested", StepNew: "new",
		Ended: []string{"released", "failed", "stopped", "empty"}}
}

func (e *env) startRelease(repo string) (ItemRef, bool) {
	e.t.Helper()
	ref, started, err := e.store.StartRelease(e.ctx, newRelease(repo))
	if err != nil {
		e.t.Fatal(err)
	}
	return ref, started
}

func TestOneReleasePerRepositoryIsOpen(t *testing.T) {
	e := newEnv(t)
	first, started := e.startRelease(repo)
	if !started || first.Kind != KindRelease || first.String() != repo+"#release-1" {
		t.Fatalf("first %v %v", first, started)
	}
	again, started := e.startRelease("gravionlabs/PARTITION")
	if started || again != first {
		t.Errorf("a second start gave %v, started %v; want %v", again, started, first)
	}
	if other, started := e.startRelease("GravionLabs/other"); !started || other.Number == first.Number {
		t.Errorf("another repository: %v %v", other, started)
	}
	item, err := e.store.LatestRelease(e.ctx, repo)
	if err != nil || item.Ref != first || item.Step != "new" {
		t.Fatalf("latest %+v, %v", item, err)
	}
	item.Step = "stopped"
	e.put(item)
	if next, started := e.startRelease(repo); !started || next.Number <= first.Number {
		t.Errorf("after the end: %v %v", next, started)
	}
	if _, err := e.store.LatestRelease(e.ctx, "GravionLabs/none"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no release: %v", err)
	}
}

func TestAReleaseATaskAndAnIssueOfOneNumberDoNotMix(t *testing.T) {
	e := newEnv(t)
	issue, task := pair()
	release := ItemRef{Repo: repo, Number: 7, Kind: KindRelease}
	if got, err := ParseItemRef(repo + "#release-7"); err != nil || got != release {
		t.Fatalf("parsed %+v, %v", got, err)
	}
	steps := map[ItemRef]string{issue: "implement", task: "running", release: "choosing"}
	for ref, step := range steps {
		e.put(Item{Ref: ref, FlowName: "f", FlowVersion: 1, Step: step})
		e.event("mix/"+ref.String(), ref)
	}
	for ref, step := range steps {
		item, err := e.store.GetItem(e.ctx, ref)
		if err != nil || item.Step != step {
			t.Errorf("%s is in %q, %v; want %q", ref, item.Step, err, step)
		}
		events, err := e.store.EventsAfter(e.ctx, ref, 0)
		if err != nil || len(events) != 1 || *events[0].Item != ref {
			t.Errorf("%s has the events %+v, %v", ref, events, err)
		}
	}
	// What reads the events of issues sees none of a release.
	all, err := e.store.IssueEvents(e.ctx, repo, "test.event")
	if err != nil || len(all) != 1 || *all[0].Item != issue {
		t.Errorf("events of issues: %+v, %v", all, err)
	}
	if got := (UncostedSession{Repo: repo, Number: 7, Kind: KindRelease}).Name(); got != release.String() {
		t.Errorf("name %q", got)
	}
}

func TestTheLastMergedReleaseAndTheReleaseSectionsAreReadFromTheLog(t *testing.T) {
	e := newEnv(t)
	if got, err := e.store.LastReleaseMerge(e.ctx, repo, "release.merged"); err != nil || got != nil {
		t.Errorf("merge %s, %v", got, err)
	}
	if ok, err := e.store.HasReleaseSection(e.ctx, repo); err != nil || ok {
		t.Errorf("section %v, %v", ok, err)
	}
	ref, _ := e.startRelease(repo)
	for i, commit := range []string{"a", "b"} {
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceDispatcher, Key: "merged" + commit, Type: "release.merged",
			Item: &ref, Payload: []byte(`{"commit":"` + commit + `"}`)}); err != nil {
			t.Fatal(i, err)
		}
	}
	got, err := e.store.LastReleaseMerge(e.ctx, repo, "release.merged")
	if err != nil || string(got) != `{"commit": "b"}` {
		t.Errorf("merge %s, %v", got, err)
	}
	// The last start of the dispatcher counts.
	for i, payload := range []string{`{"release_repos":["` + repo + `"]}`, `{"version":"2"}`} {
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceDispatcher, Key: "start" + payload,
			Type: EventDispatcherStarted, Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		ok, err := e.store.HasReleaseSection(e.ctx, "gravionlabs/partition")
		if err != nil || ok != (i == 0) {
			t.Errorf("start %d: section %v, %v", i, ok, err)
		}
	}
}

// An ended release says when its step changed last, by the dispatcher alone.
func TestTheStateHasTheTimeAReleaseChangedItsStep(t *testing.T) {
	e := newEnv(t)
	ref, _ := e.startRelease(repo)
	read := func() *time.Time {
		t.Helper()
		state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
		if err != nil || len(state.Releases) != 1 {
			t.Fatalf("releases %+v, %v", state.Releases, err)
		}
		return state.Releases[0].StepChangedAt
	}
	if at := read(); at != nil {
		t.Errorf("before any change: %v", at)
	}
	add := func(key, source, typ string) {
		t.Helper()
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: source, Key: key, Type: typ, Item: &ref}); err != nil {
			t.Fatal(err)
		}
	}
	add("first", SourceDispatcher, "item.step_changed")
	first := read()
	e.clock.Advance(time.Minute)
	add("other", SourceDispatcher, "release.other")
	add("forged", WorkerSource("owner", "w"), "item.step_changed")
	if at := read(); first == nil || at == nil || !at.Equal(*first) {
		t.Errorf("after events that change no step: %v, was %v", at, first)
	}
	add("second", SourceDispatcher, "item.step_changed")
	if at := read(); at == nil || !at.After(*first) {
		t.Errorf("after the second change: %v, was %v", at, first)
	}
}
