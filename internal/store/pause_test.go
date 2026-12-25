package store

import (
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func (e *env) pause(repo, reason string) bool {
	e.t.Helper()
	_, changed, err := e.store.Pause(e.ctx, repo, reason, "alice")
	if err != nil {
		e.t.Fatal(err)
	}
	return changed
}

func (e *env) unpause(repo string) bool {
	e.t.Helper()
	_, changed, err := e.store.Unpause(e.ctx, repo, "alice")
	if err != nil {
		e.t.Fatal(err)
	}
	return changed
}

func TestAPauseIsWrittenOnceAndLastsUntilItsUnpause(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{"o/r"}, claude(1))

	if e.unpause("") {
		t.Error("an unpause without a pause changed something")
	}
	if !e.pause("", "update") {
		t.Error("the first pause changed nothing")
	}
	e.clock.Advance(time.Minute)
	held, changed, err := e.store.Pause(e.ctx, "", "another reason", "bob")
	if err != nil || changed || held.Reason != "update" || held.By != "alice" || !held.Since.Equal(start) {
		t.Errorf("second pause: %+v, changed %v, %v", held, changed, err)
	}
	// Case does not make another scope.
	if !e.pause("o/r", "") || e.pause("O/R", "") {
		t.Error("the pause of a repository is not written once")
	}
	if !e.unpause("") || e.unpause("") {
		t.Error("the unpause is not written once")
	}
	pauses, err := e.store.Pauses(e.ctx)
	if err != nil || len(pauses) != 1 || pauses[0].Repo != "o/r" {
		t.Errorf("pauses %+v, %v; want only the repository's", pauses, err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type IN ($1, $2)`, EventPaused, EventUnpaused); n != 3 {
		t.Errorf("%d events of pauses, want 3", n)
	}
	if !e.pause("", "again") {
		t.Error("a pause after an unpause changed nothing")
	}

	// A new store on the same database is a restart.
	again, err := New(e.pool, Options{Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	pauses, err = again.Pauses(e.ctx)
	if err != nil || len(pauses) != 2 || pauses[0].Repo != "" || pauses[0].Reason != "again" {
		t.Errorf("after a restart: %+v, %v", pauses, err)
	}

	for _, repo := range []string{"o/typo", "not-a-repo"} {
		if _, _, err := e.store.Pause(e.ctx, repo, "", "alice"); err == nil {
			t.Errorf("a pause of %q was taken", repo)
		}
	}
}

func TestNoJobIsGivenOutWhilePaused(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r", "o/other"}, claude(3))
	e.enqueue("o/r", 1)
	running := e.claim(id, free(1))
	waiting := e.enqueue("o/r", 2)

	e.pause("", "update")
	if job := e.claim(id, free(2)); job != nil {
		t.Fatalf("a paused instance gave out %+v", job)
	}
	state := e.state()
	if len(state.Pauses) != 1 || state.Pauses[0].Reason != "update" || !state.Pauses[0].Since.Equal(start) {
		t.Errorf("pauses of the state %+v", state.Pauses)
	}
	if len(state.WaitingJobs) != 1 || state.WaitingJobs[0].Reason != protocol.WaitPaused {
		t.Errorf("waiting %+v, want the reason paused", state.WaitingJobs)
	}
	// The running session goes on.
	if _, err := e.store.Heartbeat(e.ctx, id.WorkerID, running.LeaseRef); err != nil {
		t.Error(err)
	}
	if err := e.store.Complete(e.ctx, id.WorkerID, running.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
		t.Error(err)
	}
	e.unpause("")

	// The pause of one repository leaves the others.
	e.pause("O/R", "")
	other := e.enqueue("o/other", 3)
	if job := e.claim(id, free(2)); job == nil || job.JobID != other {
		t.Fatalf("claim %+v, want the job of the other repository", job)
	}
	if job := e.claim(id, free(1)); job != nil {
		t.Fatalf("a paused repository gave out %+v", job)
	}
	e.unpause("o/r")
	if job := e.claim(id, free(1)); job == nil || job.JobID != waiting {
		t.Fatalf("claim %+v after the unpause, want job %d", job, waiting)
	}
}

func TestAReaderSeesThePausesOfTheirRepositories(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{"o/r", "o/other"}, claude(1))
	e.pause("o/r", "")
	e.pause("o/other", "")
	e.pause("", "")
	state, err := e.store.ReadState(e.ctx, Reader{User: "bob"}, map[string]string{"o/r": "bob", "o/other": "carol"}, InWork{})
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Pauses) != 2 || state.Pauses[0].Repo != "" || state.Pauses[1].Repo != "o/r" {
		t.Errorf("pauses %+v, want the instance and o/r", state.Pauses)
	}
}
