package dispatcher

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (h *replayHost) FindReplayIssue(_ context.Context, _, mark string, _ time.Time) (int, error) {
	return h.numbers[mark], nil
}

func (h *replayHost) CloseReplayPulls(_ context.Context, _, head string) error {
	h.cleaned = append(h.cleaned, "pulls "+head)
	return nil
}

func (h *replayHost) CloseReplayIssue(_ context.Context, _ string, number int) error {
	if h.failClose != nil {
		return h.failClose
	}
	h.cleaned = append(h.cleaned, "issue "+ref(number).String())
	return nil
}

func (h *replayHost) DeleteReplayBranch(_ context.Context, _, branch, commit string) error {
	h.cleaned = append(h.cleaned, strings.TrimSpace("delete "+branch+" "+commit))
	return nil
}

// cleanedUp is what the clean-up writes for an issue with a session.
func cleanedUp(issue, n string) []string {
	return []string{
		"pulls agent/" + issue + "-delivery", "pulls agent/" + issue + "-report",
		"issue " + repo + "#" + issue,
		"delete agent/" + issue + "-delivery", "delete agent/" + issue + "-report",
		"delete partition/replay-first-" + n,
	}
}

func (e *reactEnv) uncleaned() []store.ReplayStatus {
	e.t.Helper()
	runs, err := e.store.UncleanedReplays(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return runs
}

func TestAStoppedReplayRunIsCleanedUpOnceItsSessionIsOver(t *testing.T) {
	e, host, _ := newReplayEnv(t)
	startRun(t, e, 2)
	e.react()
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	if err := e.store.StopReplayBy(e.ctx, "first", "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Heartbeat(e.ctx, e.worker, job.LeaseRef); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("heartbeat: %v", err)
	}
	// The worker may not have had its heartbeat yet, so it could still push.
	e.react()
	if len(host.cleaned) != 0 {
		t.Fatalf("cleaned at once: %v", host.cleaned)
	}
	e.clock.Advance(3 * time.Minute)
	e.react()
	// The second issue never had a session: there is no branch of one.
	want := append(cleanedUp("7", "1"), "issue "+repo+"#8", "delete partition/replay-first-2")
	if !slices.Equal(host.cleaned, want) {
		t.Fatalf("cleaned %q, want %q", host.cleaned, want)
	}
	e.react()
	if !slices.Equal(host.cleaned, want) || len(e.uncleaned()) != 0 {
		t.Errorf("cleaned again: %q", host.cleaned)
	}
	if next, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1}); err != nil || next != nil {
		t.Errorf("a session follows: %+v, %v", next, err)
	}
}

func TestAFailedCleanUpOfAReplayRunIsRecordedAndRepeated(t *testing.T) {
	e, host, _ := newReplayEnv(t)
	startRun(t, e, 2)
	e.react()
	// A stop cut off the record of the second issue.
	if _, err := e.pool.Exec(e.ctx, `UPDATE replay_items SET issue = NULL WHERE n = 2`); err != nil {
		t.Fatal(err)
	}
	if err := e.store.StopReplayBy(e.ctx, "first", "owner"); err != nil {
		t.Fatal(err)
	}
	host.failClose = errors.New("GitHub is away")
	if err := e.reactor.ProcessAll(e.ctx); err == nil {
		t.Fatal("the failure is not reported")
	}
	if runs := e.uncleaned(); len(runs) != 1 || !strings.Contains(runs[0].CleanupError, "GitHub is away") {
		t.Fatalf("runs %+v", runs)
	}
	host.failClose, host.cleaned = nil, nil
	e.react()
	want := []string{
		"issue " + repo + "#7", "delete partition/replay-first-1",
		"issue " + repo + "#8", "delete partition/replay-first-2",
	}
	if !slices.Equal(host.cleaned, want) || len(e.uncleaned()) != 0 {
		t.Errorf("cleaned %q, want %q", host.cleaned, want)
	}
}

func TestABranchWithoutARecordIsDeletedAtItsStartCommitOnly(t *testing.T) {
	e, host, _ := newReplayEnv(t)
	startRun(t, e, 1)
	if err := e.store.StopReplayBy(e.ctx, "first", "owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if want := []string{"delete partition/replay-first-1 " + headB}; !slices.Equal(host.cleaned, want) {
		t.Errorf("cleaned %q", host.cleaned)
	}
}

func TestAPauseHoldsTheCleanUpOfAReplayRunBack(t *testing.T) {
	e, host, _ := newReplayEnv(t)
	startRun(t, e, 1)
	if err := e.store.StopReplayBy(e.ctx, "first", "owner"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.Pause(e.ctx, "", "update", "admin"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if len(host.cleaned) != 0 || len(e.uncleaned()) != 1 {
		t.Errorf("cleaned %q", host.cleaned)
	}
}

func TestAHandedOverItemOfAReplayRunWaitsForNobody(t *testing.T) {
	e := replayed(t)
	scan := store.NotifyScan{Now: e.clock.Now(), Handover: "handover"}
	// The first call starts at the end of the log.
	if err := e.store.CollectNotifications(e.ctx, scan); err != nil {
		t.Fatal(err)
	}
	// Its pull request goes into main, so the merge is refused.
	review := e.take()
	e.finishCosting(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`, 0.5)
	e.react()
	e.checks(events.ConclusionSuccess)
	if e.step() != flow.StepHandover {
		t.Fatalf("step %s", e.step())
	}
	state, err := e.store.ReadState(e.ctx, store.Reader{All: true}, nil, InWork())
	if err != nil || len(state.Items) != 1 || state.Items[0].Inactive != protocol.InactiveReplay {
		t.Errorf("state %+v, %v", state.Items, err)
	}
	if err := e.store.CollectNotifications(e.ctx, scan); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM notify_cases`); n != 0 {
		t.Errorf("%d messages", n)
	}
	// The run ended with the handover; the outcome outlives the clean-up.
	e.react()
	run, err := e.store.Replay(e.ctx, "first")
	if err != nil || run.State != store.ReplayDone || run.Items[0].Outcome != flow.StepHandover || run.SpentUSD != 1 {
		t.Errorf("run %+v, %v", run, err)
	}
}

func TestAMergeDoesNotCloseTheIssueOfAReplayRunAsCompleted(t *testing.T) {
	e := replayed(t)
	merged := &store.Event{
		Source: events.SourceGitHub, Type: events.PullMerged, Position: 1 << 40,
		Payload: []byte(`{"pull":12,"base_ref":"partition/replay-first-1"}`),
	}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.reactor.closeMerged(ctx, tx, e.itemState(7), flow.DefaultPolicy("owner", "partition/replay-first-1"), merged)
	}); err != nil {
		t.Fatal(err)
	}
	// The clean-up closes it as not planned instead.
	if n := e.count(`SELECT count(*) FROM events WHERE key LIKE 'write/%/close'`); n != 0 {
		t.Errorf("%d writes that close the issue", n)
	}
}
