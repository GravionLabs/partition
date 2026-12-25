package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func issueRef(n int) ItemRef { return ItemRef{Repo: repo, Number: n} }

func (e *env) priority(ref ItemRef, to Priority) PriorityChange {
	e.t.Helper()
	change, err := e.store.SetPriority(e.ctx, ref, to, "alice")
	if err != nil {
		e.t.Fatal(err)
	}
	return change
}

// claimed are the items in the order one worker takes them, one at a time.
func (e *env) claimed(w Identity) []int {
	e.t.Helper()
	var got []int
	for job := e.claim(w, free(1)); job != nil; job = e.claim(w, free(1)) {
		got = append(got, job.Item.Number)
	}
	return got
}

func (e *env) blockers(ref ItemRef, released bool, of ...string) {
	e.t.Helper()
	if err := e.store.SaveBlockers(e.ctx, ref, of, &released); err != nil {
		e.t.Fatal(err)
	}
}

// listed writes the priorities as "number priority raiser".
func (e *env) listed() []string {
	e.t.Helper()
	all, err := e.store.Priorities(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, p := range all {
		line := p.Ref.String() + " " + string(p.Priority)
		if p.RaisedBy != nil {
			line += " " + p.RaisedBy.String()
		}
		out = append(out, line)
	}
	return out
}

func TestPrioritiesOrderTheImplementJobs(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	queued(e, 1, 3, 0, 2*time.Hour) // normal, waited for long
	queued(e, 2, 3, 5, time.Minute) // normal
	queued(e, 3, 3, 0, time.Minute) // high
	queued(e, 4, 3, 9, 3*time.Hour) // low, waited longest
	queued(e, 5, 2, 0, 0)           // a review of a low issue
	queued(e, 6, 1, 0, 0)           // a fix
	queued(e, 7, 3, 0, 4*time.Hour) // low too
	task := func(n int, ago time.Duration) {
		t.Helper()
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			id, err := e.store.EnqueueJob(ctx, tx, JobSpec{
				User: "owner", Item: ItemRef{Repo: repo, Number: n, Kind: KindTask}, Priority: 4,
				Session: protocol.Session{Role: "observe", Harness: "claude"},
			})
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE river_job SET scheduled_at = now() - $2::interval WHERE id = $1`, id, ago)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	task(8, time.Minute)
	task(9, 2*time.Hour) // ordered as an implement job, but never as a high or low one
	e.priority(issueRef(3), PriorityHigh)
	e.priority(issueRef(4), PriorityLow)
	e.priority(issueRef(5), PriorityLow)
	e.priority(issueRef(7), PriorityLow)
	// The number of a task is not that of an issue.
	e.priority(issueRef(8), PriorityHigh)

	want := []int{6, 5, 3, 1, 9, 2, 8, 7, 4}
	if got := e.claimed(w); !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func TestWithinOnePriorityTheOrderOfTodayHolds(t *testing.T) {
	for _, priority := range []Priority{PriorityHigh, PriorityLow} {
		t.Run(string(priority), func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "mac", []string{repo}, claude(20))
			queued(e, 1, 3, 0, 50*time.Minute)
			queued(e, 2, 3, 2, 40*time.Minute)
			queued(e, 3, 3, 10, time.Minute)
			queued(e, 4, 3, 0, 61*time.Minute)
			queued(e, 5, 3, 5, 70*time.Minute)
			for n := 1; n <= 5; n++ {
				e.priority(issueRef(n), priority)
			}
			if got, want := e.claimed(w), []int{5, 4, 3, 2, 1}; !slices.Equal(got, want) {
				t.Errorf("order %v, want %v", got, want)
			}
		})
	}
}

func TestAHighIssueRaisesItsOpenBlockers(t *testing.T) {
	e := newEnv(t)
	const lib, foreign = "GravionLabs/lib", "someone/else"
	w := e.worker("owner", "mac", []string{repo, lib}, claude(20))
	e.worker("other", "mac", []string{foreign}, claude(1))
	// 1 waits for 2, which waits for lib#3, which waits for 1 again: a circle.
	// 1 also names an issue of another user.
	e.blockers(issueRef(1), true, repo+"#2", foreign+"#9")
	e.blockers(issueRef(2), true, lib+"#3")
	e.blockers(ItemRef{Repo: lib, Number: 3}, false, repo+"#1", repo+"#4")
	e.blockers(ItemRef{Repo: foreign, Number: 9}, false, repo+"#5")
	e.priority(issueRef(2), PriorityLow)
	if got, want := e.listed(), []string{repo + "#2 low"}; !slices.Equal(got, want) {
		t.Fatalf("a circle without a high issue: %v", got)
	}

	change := e.priority(issueRef(1), PriorityHigh)
	want := []string{lib + "#3 high " + repo + "#1", repo + "#1 high", repo + "#2 high " + repo + "#1", repo + "#4 high " + repo + "#1"}
	slices.Sort(want)
	got := e.listed()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("priorities %v, want %v", got, want)
	}
	// Those nobody released: 1 itself is none of its blockers, 2 is released.
	var unreleased []string
	for _, r := range change.Unreleased {
		unreleased = append(unreleased, r.String())
	}
	if want := []string{lib + "#3", repo + "#4"}; !slices.Equal(unreleased, want) {
		t.Errorf("unreleased %v, want %v", unreleased, want)
	}
	if change.State != PriorityOfBlocked {
		t.Errorf("state %s", change.State)
	}

	// A raised blocker goes before an older job.
	queued(e, 6, 3, 0, 2*time.Hour)
	queued(e, 4, 3, 0, time.Minute)
	if got := e.claimed(w); !slices.Equal(got, []int{4, 6}) {
		t.Errorf("order %v", got)
	}

	// Without the high issue nothing is raised any more.
	e.priority(issueRef(1), PriorityNormal)
	if got, want := e.listed(), []string{repo + "#2 low"}; !slices.Equal(got, want) {
		t.Errorf("after normal: %v", got)
	}
}

func TestAPriorityNamesWhereTheIssueStands(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	if c := e.priority(issueRef(1), PriorityHigh); c.State != PriorityOfNotAccepted || !c.Changed || c.Old != PriorityNormal {
		t.Errorf("not accepted: %+v", c)
	}
	accept := func(key, typ string) {
		ref := issueRef(2)
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceGitHub, Key: key, Type: typ, Item: &ref}); err != nil {
			t.Fatal(err)
		}
	}
	accept("a", EventItemAccepted)
	// The repository is compared without case and keeps its spelling.
	c := e.priority(ItemRef{Repo: strings.ToUpper(repo), Number: 2}, PriorityLow)
	if c.State != PriorityOfAccepted || c.Ref.Repo != repo {
		t.Errorf("accepted: %+v", c)
	}
	accept("w", EventItemWithdrawn)
	if c := e.priority(issueRef(2), PriorityHigh); c.State != PriorityOfNotAccepted || c.Old != PriorityLow {
		t.Errorf("withdrawn: %+v", c)
	}
	if _, err := e.store.SetPriority(e.ctx, ItemRef{Repo: "no/where", Number: 1}, PriorityHigh, "alice"); !errors.Is(err, ErrNotGranted) {
		t.Errorf("unknown repository: %v", err)
	}
	if _, err := e.store.SetPriority(e.ctx, issueRef(1), "urgent", "alice"); err == nil {
		t.Error("an unknown priority was taken")
	}
}

// changes writes the events of priorities as "number old new by reason".
func (e *env) changes() []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT payload FROM events WHERE type = 'priority.changed' ORDER BY position`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var raw []byte
		var p priorityPayload
		if err := rows.Scan(&raw); err != nil {
			e.t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, strings.TrimSpace(strconv.Itoa(p.Number)+" "+string(p.Old)+" "+string(p.New)+" "+p.By+" "+p.Reason))
	}
	return out
}

func TestEachChangeIsAnEventAndAPriorityEndsWithTheIssue(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	put := func(n int, step string) {
		t.Helper()
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
			return e.store.PutItem(ctx, tx, Item{Ref: issueRef(n), FlowName: "default", FlowVersion: 1, Step: step})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	put(1, "implement")
	e.priority(issueRef(1), PriorityHigh)
	if c := e.priority(issueRef(1), PriorityHigh); c.Changed {
		t.Error("the same value changed something")
	}
	e.priority(issueRef(1), PriorityLow)
	put(1, "review")
	put(1, "merged")
	// Reopened and set again, a later write of the same step keeps it.
	e.priority(issueRef(1), PriorityHigh)
	put(1, "merged")
	e.priority(issueRef(2), PriorityLow)
	put(2, "closed")
	// An issue that is no item ends by its close.
	e.priority(issueRef(3), PriorityHigh)
	for range 2 {
		if err := e.store.EndPriority(e.ctx, issueRef(3), EndClosed); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"1 normal high alice", "1 high low alice", "1 low normal partition merged", "1 normal high alice",
		"2 normal low alice", "2 low normal partition closed",
		"3 normal high alice", "3 high normal partition closed",
	}
	if got := e.changes(); !slices.Equal(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
	if got := e.listed(); !slices.Equal(got, []string{repo + "#1 high"}) {
		t.Errorf("priorities %v", got)
	}
	// No item of its own follows from a change.
	behind, err := e.store.ItemsBehind(e.ctx)
	if err != nil || len(behind) != 0 {
		t.Errorf("behind %v, %v", behind, err)
	}
}

func TestAPriorityStartsNothingAndStopsNothing(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	queued(e, 1, 3, 0, time.Minute)
	running := e.claim(w, free(1))
	queued(e, 2, 3, 0, time.Minute)
	e.priority(issueRef(2), PriorityHigh)
	// The one slot is taken: the running session goes on.
	if job := e.claim(w, free(1)); job != nil {
		t.Errorf("claimed %v beyond the slots", job.Item)
	}
	if _, err := e.store.Heartbeat(e.ctx, w.WorkerID, running.LeaseRef); err != nil {
		t.Errorf("the running session: %v", err)
	}
	if err := e.store.Complete(e.ctx, w.WorkerID, running.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
		t.Fatal(err)
	}
	e.pause(repo, "")
	if job := e.claim(w, free(1)); job != nil {
		t.Errorf("claimed %v under a pause", job.Item)
	}
	e.unpause(repo)
	// Neither a limit of slots nor that of the cost of the day gives way.
	if _, err := e.store.LimitSlots(e.ctx, "owner", "mac", 0, time.Time{}, "alice"); err != nil {
		t.Fatal(err)
	}
	if job := e.claim(w, free(1)); job != nil {
		t.Errorf("claimed %v beyond the limit of slots", job.Item)
	}
	if _, _, err := e.store.UnlimitSlots(e.ctx, "owner", "mac", "alice"); err != nil {
		t.Fatal(err)
	}
	queued(e, 4, 3, 0, time.Minute)
	e.priority(issueRef(4), PriorityHigh)
	cost := 2.0
	spent := e.claim(w, free(1))
	if err := e.store.Complete(e.ctx, w.WorkerID, spent.LeaseRef, Completion{
		Outcome: protocol.OutcomeSucceeded, Usage: &protocol.Usage{CostUSD: &cost},
	}); err != nil {
		t.Fatal(err)
	}
	e.limited(1, nil)
	if job := e.claim(w, free(1)); job != nil {
		t.Errorf("claimed %v beyond the cost limit", job.Item)
	}
	e.setLimit(json.RawMessage("null"))
	prioritized(e, repo, 3, 3, "gpu")
	e.priority(issueRef(3), PriorityHigh)
	if got := e.claimed(w); !slices.Equal(got, []int{4}) {
		t.Errorf("claimed %v, want only the job without a tag", got)
	}
}

func TestTheStateShowsThePrioritiesOfTheReader(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	e.worker("other", "mac", []string{"someone/else"}, claude(1))
	e.priority(issueRef(1), PriorityHigh)
	e.priority(ItemRef{Repo: "someone/else", Number: 2}, PriorityLow)
	users := map[string]string{repo: "owner", "someone/else": "other"}
	state, err := e.store.ReadState(e.ctx, Reader{User: "owner"}, users, InWork{})
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Priorities) != 1 || state.Priorities[0].Ref != issueRef(1) {
		t.Errorf("priorities %+v", state.Priorities)
	}
}
