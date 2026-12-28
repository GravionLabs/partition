package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// taskIn writes a task that stands in the step, with what its request says.
func (e *env) taskIn(repository, kind, step, cause, input string) store.ItemRef {
	e.t.Helper()
	ref, _, err := e.store.StartTask(e.ctx, store.NewTask{
		Repo: repository, Flow: kind, Version: 1, Cause: cause, Input: input,
		Requested: flow.EventTaskRequested, StepNew: step,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return ref
}

// readTaskOf returns the task of the state.
func readTaskOf(t *testing.T, state protocol.ReadState, ref store.ItemRef) protocol.ReadTask {
	t.Helper()
	i := slices.IndexFunc(state.Tasks, func(task protocol.ReadTask) bool { return task.Number == ref.Number })
	if i < 0 {
		t.Fatalf("the state has no %s", ref)
	}
	return state.Tasks[i]
}

func TestAFailedTaskIsOvertakenByANewerOneForTheSameWork(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.worker("owner", "mac", 2, repo)
	const other = "owner/other"
	e.token("owner", "pc", other)

	type pair struct {
		kind, cause, input string
	}
	for _, tc := range []struct {
		name         string
		older, newer pair
		step, repo   string
		want         bool
	}{
		{"sync of the same pull request", pair{flow.KindSync, "4/a/b", ""}, pair{flow.KindSync, "4/c/d", ""}, "running", repo, true},
		{"sync of another pull request", pair{flow.KindSync, "5/a/b", ""}, pair{flow.KindSync, "51/a/b", ""}, "running", repo, false},
		{"plan of the same issue", pair{flow.KindPlan, "p1", "#7"}, pair{flow.KindPlan, "p2", "#7"}, flow.StepDone, repo, true},
		{"plan of another issue", pair{flow.KindPlan, "p3", "#8"}, pair{flow.KindPlan, "p4", "#9"}, flow.StepDone, repo, false},
		{"refine of the same issue", pair{flow.KindRefine, "r1", "#7"}, pair{flow.KindRefine, "r2", "#7"}, "new", repo, true},
		{"refine of another issue", pair{flow.KindRefine, "r3", "#8"}, pair{flow.KindRefine, "r4", "#9"}, "new", repo, false},
		{"a kind without an object", pair{flow.KindObserve, "o1", "since Monday"}, pair{flow.KindObserve, "o2", "since Friday"}, "running", repo, true},
		{"a newer one that failed", pair{flow.KindAcceptance, "a1", ""}, pair{flow.KindAcceptance, "a2", ""}, flow.StepFailed, repo, true},
		{"a newer one that was dropped", pair{flow.KindLearn, "l1", ""}, pair{flow.KindLearn, "l2", ""}, flow.StepDropped, repo, false},
		{"a newer one of another repository", pair{flow.KindRedBase, "b1", ""}, pair{flow.KindRedBase, "b2", ""}, "running", other, false},
	} {
		older := e.taskIn(repo, tc.older.kind, flow.StepFailed, tc.older.cause, tc.older.input)
		newer := e.taskIn(tc.repo, tc.newer.kind, tc.step, tc.newer.cause, tc.newer.input)
		want := 0
		if tc.want {
			want = newer.Number
		}
		state := e.state(e.readToken("owner", false))
		if got := readTaskOf(t, state, older); got.OvertakenBy != want {
			t.Errorf("%s: overtaken by %d, want %d", tc.name, got.OvertakenBy, want)
		}
		// Only a failed task is marked.
		if tc.repo == repo && readTaskOf(t, state, newer).OvertakenBy != 0 {
			t.Errorf("%s: the newer one is overtaken", tc.name)
		}
	}
	// Another kind is other work, and an older task overtakes none.
	done := e.taskIn(repo, flow.KindCandidate, flow.StepDone, "c1", "")
	failed := e.taskIn(repo, flow.KindCandidate, flow.StepFailed, "c2", "")
	e.taskIn(repo, flow.KindAcceptance, "running", "x", "")
	state := e.state(e.readToken("owner", false))
	if got := readTaskOf(t, state, failed); got.OvertakenBy != 0 {
		t.Errorf("%s is overtaken by %d; %s is older", failed, got.OvertakenBy, done)
	}
}

func TestAFailedSyncIsSettledWithItsReleasePullRequest(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.worker("owner", "mac", 2, repo)
	record := func(typ, key string) {
		t.Helper()
		if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: events.SourceGitHub, Key: key, Type: typ}); err != nil {
			t.Fatal(err)
		}
	}
	// What was recorded before the task does not settle it.
	record(events.ReleaseClean, events.ReleaseCleanKey(repo, 1, 1))
	sync := func(pull int) store.ItemRef {
		return e.taskIn(repo, flow.KindSync, flow.StepFailed, strconv.Itoa(pull)+"/a/b", "")
	}
	open, merged, closed, clean := sync(1), sync(2), sync(3), sync(4)
	record(events.PullMerged, events.MergedKey(repo, 2))
	record(events.PullClosed, events.ClosedKey(repo, 3, "a"))
	record(events.ReleaseClean, events.ReleaseCleanKey(repo, 4, 2))
	// Another pull request, and a merged one that also was clean.
	record(events.PullMerged, events.MergedKey(repo, 11))
	record(events.ReleaseClean, events.ReleaseCleanKey(repo, 2, 3))
	other := e.taskIn(repo, flow.KindAcceptance, flow.StepFailed, "1/a/b", "")

	state := e.state(e.readToken("owner", false))
	for ref, want := range map[store.ItemRef]string{
		open: "", merged: protocol.SettledPullMerged, closed: protocol.SettledPullClosed,
		clean: protocol.SettledPullClean, other: "",
	} {
		got := readTaskOf(t, state, ref)
		if got.Settled != want {
			t.Errorf("%s: settled %q, want %q", ref, got.Settled, want)
		}
	}
}

func TestAPersonDismissesAFailedTask(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.worker("owner", "mac", 2, repo)
	e.token("someone", "pc", "someone/else")
	failed := e.taskIn(repo, flow.KindAcceptance, flow.StepFailed, "a", "")
	running := e.taskIn(repo, flow.KindObserve, "running", "b", "")

	for name, tc := range map[string]struct {
		ref        store.ItemRef
		user, want string
	}{
		"without the grant": {failed, "someone", "is not granted"},
		"not failed":        {running, "owner", "is not failed"},
		"no such task":      {store.ItemRef{Repo: repo, Number: 999, Kind: store.KindTask}, "owner", "there is no task"},
		"an issue":          {store.ItemRef{Repo: repo, Number: 7}, "owner", "is not a task"},
	} {
		before := e.count(`SELECT count(*) FROM events`)
		changed, err := DismissTask(e.ctx, e.store, tc.ref, tc.user)
		if changed || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v %v, want %q", name, changed, err, tc.want)
		}
		if e.count(`SELECT count(*) FROM events`) != before {
			t.Errorf("%s wrote an event", name)
		}
	}

	if changed, err := DismissTask(e.ctx, e.store, failed, "owner"); err != nil || !changed {
		t.Fatalf("first: %v %v", changed, err)
	}
	before := e.count(`SELECT count(*) FROM events`)
	if changed, err := DismissTask(e.ctx, e.store, failed, "owner"); err != nil || changed {
		t.Errorf("second: %v %v", changed, err)
	}
	if e.count(`SELECT count(*) FROM events`) != before {
		t.Error("a second dismissal wrote an event")
	}
	all, err := e.store.EventsAfter(e.ctx, failed, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := all[len(all)-1]
	var p flow.Dismissed
	if err := json.Unmarshal(ev.Payload, &p); err != nil || ev.Type != flow.EventTaskDismissed || p.By != "owner" || p.Via != "" {
		t.Errorf("event %s %+v %v", ev.Type, p, err)
	}
	if got := readTaskOf(t, e.state(e.readToken("owner", false)), failed); got.DismissedBy != "owner" || got.Step != flow.StepFailed {
		t.Errorf("the state says %+v", got)
	}
}

func TestADismissalOfTheWebAppHasTheRightsOfAGiveBack(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	owner := e.access("owner", "hand")
	failed := e.taskIn(repo, flow.KindAcceptance, flow.StepFailed, "a", "")
	running := e.taskIn(repo, flow.KindObserve, "running", "b", "")
	body := func(ref store.ItemRef) string { return takeOverBody(ref.Repo, ref.Number) }

	for name, tc := range map[string]struct {
		token, body string
		status      int
		code        string
	}{
		"without the role operator": {e.access("owner"), body(failed), 403, protocol.RefusedNoRight},
		"of another user":           {e.access("guest", "hand"), body(failed), 404, "no_task"},
		"not failed":                {owner, body(running), 409, protocol.RefusedNotFailed},
		"no such task":              {owner, takeOverBody(repo, 999), 404, "no_task"},
	} {
		before := e.events()
		status, out := e.write(tc.token, protocol.PathDismissTask, tc.body)
		e.outcome(name, status, out, tc.status, tc.code, before)
	}

	for _, want := range []bool{true, false} {
		status, out := e.write(owner, protocol.PathDismissTask, body(failed))
		var got protocol.DismissTaskResponse
		if status != http.StatusOK || json.Unmarshal([]byte(out), &got) != nil || got.Changed != want ||
			protocol.ValidateDismissTaskResponse([]byte(out)) != nil {
			t.Fatalf("%d %s, want changed %v", status, out, want)
		}
	}
	all, err := e.store.EventsAfter(e.ctx, failed, 0)
	if err != nil {
		t.Fatal(err)
	}
	var p flow.Dismissed
	if err := json.Unmarshal(all[len(all)-1].Payload, &p); err != nil || p.By != "owner" || p.Via != flow.ViaWeb {
		t.Errorf("%+v %v", p, err)
	}
}
