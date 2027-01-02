package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// became puts the item on a version that is gone, as an earlier release of
// partition left it.
func (e *reactEnv) became(number, version int) {
	e.t.Helper()
	item := e.itemState(number)
	item.FlowVersion = version
	e.put(item)
}

// github appends an event of GitHub to the item.
func (e *reactEnv) github(number int, typ string, payload any) {
	e.t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatal(err)
	}
	item := ref(number)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: fmt.Sprintf("late/%d/%s", number, typ), Type: typ, Item: &item, Payload: data,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) version(number, version int, step string) {
	e.t.Helper()
	if item := e.itemState(number); item.FlowVersion != version || item.Step != step {
		e.t.Errorf("item %d on v%d in step %s, want v%d and %s", number, item.FlowVersion, item.Step, version, step)
	}
}

// taking claims a job as the server of this release does.
func (e *reactEnv) taking() *store.ClaimedJob {
	e.t.Helper()
	work := InWork()
	work.Oldest = flow.Builtin().Oldest()
	job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1, Work: work})
	if err != nil {
		e.t.Fatal(err)
	}
	return job
}

func TestALateEventOfAnItemThatEndedOnAGoneVersionChangesNothing(t *testing.T) {
	t.Parallel()
	opts := repairOff()
	opts.CloseIssues = func(string) bool { return true }
	for name, prepare := range map[string]func(e *reactEnv){
		flow.StepMerged: func(e *reactEnv) { e.accept(); e.deliver(7, 12) },
		flow.StepClosed: func(e *reactEnv) { e.handOver(flow.RoleReview); e.closeIssue(1); e.react() },
	} {
		for _, version := range []int{1, 16} {
			t.Run(fmt.Sprintf("%s on v%d", name, version), func(t *testing.T) {
				t.Parallel()
				e := newReactEnv(t, opts)
				prepare(e)
				e.became(7, version)
				before, writes := e.itemState(7), len(e.tracker.Writes())
				e.checks(events.ConclusionFailure)
				e.withdraw()
				e.closed(2)
				e.github(7, events.PullMerged, map[string]any{"pull": 13, "base_ref": "main"})
				count := e.count(`SELECT count(*) FROM events`)
				e.react()
				e.react()
				after := e.itemState(7)
				if after.ProcessedPosition <= before.ProcessedPosition {
					t.Errorf("the events are not processed: %d", after.ProcessedPosition)
				}
				after.ProcessedPosition = before.ProcessedPosition
				if !reflect.DeepEqual(after, before) || after.Step != name || after.FlowVersion != version {
					t.Errorf("item %+v, want %+v", after, before)
				}
				if n := e.count(`SELECT count(*) FROM events`); n != count || len(e.tracker.Writes()) != writes {
					t.Errorf("%d new events, %d new writes", n-count, len(e.tracker.Writes())-writes)
				}
				e.none()
			})
		}
	}
}

// As cartouche #41, #45, #77, #82 and #110: merged on v1, with a pull request
// in the state.
func TestAnItemThatEndedOnAGoneVersionStartsAsANewOne(t *testing.T) {
	t.Parallel()
	for _, step := range []string{flow.StepMerged, flow.StepClosed} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			e := newReactEnv(t, repairOff())
			old, err := json.Marshal(flow.DefaultPolicy("owner", "old-base"))
			if err != nil {
				t.Fatal(err)
			}
			e.put(store.Item{
				Ref: ref(7), Owner: "owner", FlowName: "default", FlowVersion: 1, Step: step, SessionsUsed: 4,
				State:  json.RawMessage(`{"pull":45,"head":"` + headB + `","checks":"success","merged":"` + headB + `","findings":[{"severity":"blocking","text":"an old finding"}]}`),
				Policy: old,
			})
			e.acceptAgain(7)
			e.react()
			item := e.itemState(7)
			if item.FlowVersion != latestDefault || item.Step != flow.StepImplement || item.SessionsUsed != 1 {
				t.Errorf("item %+v, want a new one on v%d", item, latestDefault)
			}
			for _, taken := range []string{"45", headB, "an old finding"} {
				if strings.Contains(string(item.State), taken) {
					t.Errorf("the state holds %s: %s", taken, item.State)
				}
			}
			job := e.take()
			if job.Session.Role != flow.RoleImplement || job.Session.Base != "main" ||
				strings.Contains(job.Session.Prompt, "an old finding") || strings.Contains(job.Session.Prompt, headB) {
				t.Errorf("session %s into %s, want the first of a new item", job.Session.Role, job.Session.Base)
			}
			e.none()
		})
	}
}

// An item in the step new was never accepted: only an acceptance changes it.
func TestAnItemThatNeverStartedOnAGoneVersion(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.put(store.Item{Ref: ref(7), FlowName: "default", FlowVersion: 4, Step: flow.StepNew})
	e.github(7, events.PullOpened, map[string]any{"pull": 12})
	e.react()
	e.version(7, 4, flow.StepNew)
	if log := e.started(repo); log != "" {
		t.Errorf("logged at the start: %s", log)
	}
	e.accept()
	e.react()
	e.version(7, latestDefault, flow.StepImplement)
}

// started runs the reaction loop with these repositories in the settings and
// returns its warnings of the start.
func (e *reactEnv) started(repos ...string) string {
	e.t.Helper()
	var log bytes.Buffer
	opts := repairOff()
	opts.Store, opts.LearnRepos, opts.Tracker, opts.CodeHost, opts.Now = e.store, repos, e.tracker, e.host, e.clock.Now
	opts.Logger = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn}))
	r, err := NewReactor(opts, RoutineOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := r.logHeldBack(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	return log.String()
}

func TestAnOpenItemOnAGoneVersionIsNamedAtTheStartAndLeftAlone(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	// Its first session waits in the queue.
	e.accept()
	e.react()
	e.became(7, 3)
	before := e.itemState(7)
	const elsewhere = "GravionLabs/compare-partition-2"
	for number, step := range map[int]string{20: flow.StepMerged, 21: flow.StepClosed, 22: flow.StepNew, 23: flow.StepHandover} {
		e.put(store.Item{Ref: ref(number), FlowName: "default", FlowVersion: 1, Step: step})
	}
	e.put(store.Item{Ref: store.ItemRef{Repo: elsewhere, Number: 1}, FlowName: "default", FlowVersion: 1, Step: flow.StepReview})
	e.put(store.Item{Ref: ref(24), FlowName: "default", FlowVersion: 20, Step: flow.StepReview})

	log := e.started(strings.ToUpper(repo))
	lines := strings.Split(strings.TrimSpace(log), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], heldBackText(flow.Builtin(), ref(7), "default", 3)) ||
		!strings.Contains(lines[1], heldBackText(flow.Builtin(), ref(23), "default", 1)) {
		t.Errorf("log %q, want items 7 and 23", log)
	}
	if strings.Contains(log, elsewhere) {
		t.Errorf("a repository that is not in the settings is named: %s", log)
	}

	// Its job is not given out and its events stay for the release before,
	// while another item is delivered.
	e.github(7, events.PullOpened, map[string]any{"pull": 12})
	if err := e.tracker.Accept(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.taking()
	if job == nil || job.Item != ref(8) {
		t.Fatalf("job %+v, want that of item 8", job)
	}
	if again := e.taking(); again != nil {
		t.Errorf("job %+v of an item on a version that is gone", again)
	}
	if err := e.host.Push(e.ctx, ref(8), 13, headA, "agent/8-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(job, `{"number":13,"head_commit":"`+headA+`"}`)
	e.react()
	e.version(8, latestDefault, flow.StepReview)
	if after := e.itemState(7); !reflect.DeepEqual(after, before) {
		t.Errorf("item %+v, want %+v", after, before)
	}
}

func TestTheLoopNamesTheHeldBackItemsWhenItStarts(t *testing.T) {
	t.Parallel()
	log := &logBuffer{}
	opts := repairOff()
	opts.LearnRepos, opts.Logger, opts.Sweep = []string{repo}, slog.New(slog.NewTextHandler(log, nil)), time.Hour
	e := newReactEnv(t, opts)
	e.put(store.Item{Ref: ref(7), FlowName: "default", FlowVersion: 1, Step: flow.StepReview})
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() { defer close(done); e.reactor.Run(ctx) }()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(log.String(), "is on flow default v1"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Errorf("log %q", log.String())
			break
		}
	}
	cancel()
	<-done
}

// A limit of open items and a merge that lets an item with a conflict go first
// do not count what nobody works on.
func TestAHeldBackItemKeepsNoOtherFromItsWork(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.implementing()
	e.became(7, 2)
	if err := e.tracker.Accept(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.moreSlots()
	claim := func(oldest map[string]int) *store.ClaimedJob {
		t.Helper()
		work := InWork()
		work.Oldest, work.Limits = oldest, map[string]int{strings.ToLower(repo): 1}
		job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1, Work: work})
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	if job := claim(nil); job != nil {
		t.Fatalf("job %+v, want the limit to hold it", job)
	}
	if job := claim(flow.Builtin().Oldest()); job == nil || job.Item != ref(8) {
		t.Errorf("job %+v, want that of item 8", job)
	}
}

func TestAHeldBackItemIsNeitherGivenBackNorTakenOver(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.handOver(flow.RoleReview)
	e.became(7, 5)
	want := heldBackText(flow.Builtin(), ref(7), "default", 5)
	for _, part := range []string{ref(7).String(), "default v5", "close its issue", "v21", "the release before"} {
		if !strings.Contains(want, part) {
			t.Errorf("%q does not say %q", want, part)
		}
	}
	e.refused("owner", want)
	item := e.itemState(7)
	item.Step = flow.StepReview
	e.put(item)
	e.refused("owner", want)
	e.takeRefused("owner", want)
}

// The way out: the issue is closed, which ends the item, and its next
// acceptance starts it on the latest version.
func TestAHeldBackItemEndsWithItsIssueAndStartsAnew(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.handOver(flow.RoleReview)
	e.became(7, 3)
	// Taken back and released again without a close: nothing.
	e.withdraw()
	e.react()
	e.version(7, 3, flow.StepHandover)
	e.closed(1)
	e.react()
	e.version(7, 3, flow.StepClosed)
	if e.labeled() {
		t.Error("the label of the handover stays")
	}
	e.acceptAgain(7)
	e.react()
	e.version(7, latestDefault, flow.StepImplement)
	if job := e.take(); job.Session.Role != flow.RoleImplement {
		t.Errorf("session %s", job.Session.Role)
	}
}

func TestAHeldBackItemWaitsForItsSessionBeforeItCloses(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	review := e.toReview()
	e.became(7, 3)
	e.closeIssue(1)
	e.acceptAgain(7)
	e.react()
	e.version(7, 3, flow.StepReview)
	e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
	e.react()
	e.version(7, latestDefault, flow.StepImplement)
	if len(e.host.Merges()) != 0 {
		t.Errorf("merges %+v", e.host.Merges())
	}
}

// A merge the release before asked for is not done, neither while the item is
// open nor after its issue was closed.
func TestAMergeOfAHeldBackItemIsNotDone(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	review := e.toReview()
	e.checks(events.ConclusionSuccess)
	e.react()
	e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
	e.decideOnly()
	if e.events(EventMergeRequested) != 1 {
		t.Fatal("no merge is asked for")
	}
	e.became(7, 3)
	e.react()
	if len(e.host.Merges()) != 0 || e.events(flow.EventMergeRefused) != 0 {
		t.Errorf("merges %+v, %d refused", e.host.Merges(), e.events(flow.EventMergeRefused))
	}
	e.closeIssue(1)
	e.react()
	e.react()
	e.version(7, 3, flow.StepClosed)
	if len(e.host.Merges()) != 0 || e.events(flow.EventMergeRefused) != 1 {
		t.Errorf("after the close: merges %+v, %d refused", e.host.Merges(), e.events(flow.EventMergeRefused))
	}
}

// A replay run of an earlier release may name a version that is gone.
func TestAReplayRunOnAGoneVersionRunsOnTheLatest(t *testing.T) {
	t.Parallel()
	e, _, _ := newReplayEnv(t)
	startRun(t, e, 1)
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE replay_items SET flow_version = 9`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.accept()
	e.react()
	e.version(7, latestDefault, flow.StepImplement)
}

// The pages and the item log read the version an item had, and offer nothing
// for one that is held back.
func TestThePagesShowTheGoneVersionOfAnItem(t *testing.T) {
	t.Parallel()
	e := newReactOn(t, newEnv(t, readOptions()), repairOff())
	e.accept()
	e.deliver(7, 12)
	e.became(7, 1)
	e.put(store.Item{Ref: ref(8), Owner: "owner", FlowName: "default", FlowVersion: 3, Step: flow.StepHandover})
	log := e.itemEvents(itemEventsPath(repo, 7, ""), e.readToken("owner", false))
	e.react()
	state := e.state(e.readToken("owner", false))
	for number, version := range map[int]int{7: 1, 8: 3} {
		i := slices.IndexFunc(state.Items, func(i protocol.ReadItem) bool { return i.Number == number })
		if i < 0 || state.Items[i].Flow != (protocol.ReadFlow{Name: "default", Version: version}) {
			t.Errorf("item %d is not on v%d: %+v", number, version, state.Items)
			continue
		}
		if item := state.Items[i]; number == 8 && (item.CanTakeOver || item.CanGiveBack) {
			t.Errorf("a held-back item offers %+v", item)
		}
	}
	if again := e.itemEvents(itemEventsPath(repo, 7, ""), e.readToken("owner", false)); !reflect.DeepEqual(positions(again.Events), positions(log.Events)) {
		t.Errorf("events %v, want %v", positions(again.Events), positions(log.Events))
	}
}
