package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

type revertEnv struct {
	*reactEnv
	hosts    *fake.RevertHost
	notifier *Notifier
	sent     *revertMessages
}

type revertMessages []string

func (m *revertMessages) Send(_ context.Context, msg notify.Message) error {
	*m = append(*m, fmt.Sprintf("%s %s#%d", msg.Reason, msg.Repo, msg.Number))
	return nil
}

func (e *revertEnv) notified() []string {
	e.t.Helper()
	if err := e.notifier.Once(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	return *e.sent
}

var redCheck = events.FailedCheck{Name: "ci", URL: "https://example.test/run/1"}

func green(names ...string) events.CommitChecks {
	return events.CommitChecks{Conclusion: events.ConclusionSuccess, Passed: names}
}

func failing(checks ...events.FailedCheck) events.CommitChecks {
	return events.CommitChecks{Conclusion: events.ConclusionFailure, Failed: checks}
}

// newRevertEnv has item 7 merged with pull request 12, and a base that was
// green before that merge and fails since.
func newRevertEnv(t *testing.T) *revertEnv {
	t.Helper()
	hosts := fake.NewRevertHost()
	opts := repairOff()
	opts.RedReverts, opts.RedRevertHost = map[string]time.Duration{repo: time.Hour}, hosts
	e := &revertEnv{reactEnv: newReactEnv(t, opts), hosts: hosts}
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.deliver(7, 12)
	hosts.Commits["green"] = green("ci")
	hosts.Commits["merge"] = failing(redCheck)
	hosts.Sources[12] = events.RevertSource{Merged: true, Commit: "merge", Files: []string{"docs/a.md"}}
	hosts.Files = []string{"docs/a.md"}
	e.sent = &revertMessages{}
	n, err := NewNotifier(NotifierOptions{Store: e.store, Sender: e.sent, Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	e.notifier = n
	// The first look starts at the end of the log.
	e.notified()
	return e
}

func (e *revertEnv) turnRed(merges ...events.BaseMerge) int64 {
	e.t.Helper()
	if merges == nil {
		merges = []events.BaseMerge{{Commit: "merge", Pull: 12, Item: 7}}
	}
	data, err := json.Marshal(events.RedBase{Repo: repo, Branch: "main", Commit: merges[len(merges)-1].Commit,
		LastGreen: "green", Failed: []events.FailedCheck{redCheck}, Merges: merges})
	if err != nil {
		e.t.Fatal(err)
	}
	position, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: events.SourceGitHub,
		Key: events.BaseKey(repo, events.BaseRed, "merge", 0), Type: events.BaseRed, Payload: data})
	if err != nil {
		e.t.Fatal(err)
	}
	return position
}

func (e *revertEnv) later(d time.Duration) {
	e.t.Helper()
	e.clock.Advance(d)
	e.react()
}

func (e *revertEnv) recorded(typ string) []events.RedRevert {
	e.t.Helper()
	all, err := e.store.RepoEventsSince(e.ctx, store.SourceDispatcher, typ, time.Time{})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []events.RedRevert
	for _, ev := range all {
		var p events.RedRevert
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// asked checks that a person was asked once, for a reason that says want, and
// that nothing was merged.
func (e *revertEnv) asked(want string) {
	e.t.Helper()
	asked := e.recorded(events.RedRevertAsked)
	if len(asked) != 1 || !strings.Contains(asked[0].Reason, want) || e.hosts.Merged != 0 {
		e.t.Errorf("asked %+v (want %q), %d merged", asked, want, e.hosts.Merged)
	}
}

func TestTheRevertWaitsForTheTimeLimit(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	e.turnRed()
	e.later(59 * time.Minute)
	if e.hosts.Opened != 0 {
		t.Fatal("a revert before the limit")
	}
	e.later(time.Minute)
	if e.hosts.Opened != 1 {
		t.Fatalf("%d reverts at the limit", e.hosts.Opened)
	}
}

func TestARepairThatWaitsForItsChecksHasThirtyMinutesMore(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	red := e.turnRed()
	// The repair 8 has its pull request open and waits for the checks.
	if err := e.tracker.Accept(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	if err := e.host.Push(e.ctx, ref(8), 13, headB, "agent/8-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(job, `{"number":13,"head_commit":"`+headB+`"}`)
	e.react()
	// The review approves while the checks of the head still run.
	e.finish(e.take(), `{"verdict":"approve","commit":"`+headB+`","findings":[],`+evidence+`}`)
	e.react()
	if step := e.itemState(8).Step; step != flow.StepMerge && step != flow.StepChecks {
		t.Fatalf("step %s", step)
	}
	phase, err := e.store.RepoEventsSince(e.ctx, events.SourceGitHub, events.BaseRed, time.Time{})
	if err != nil || len(phase) != 1 || phase[0].Position != red {
		t.Fatalf("phase %v, %v", phase, err)
	}
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.NameRepairTx(ctx, tx, store.BaseRepairSpec{Repo: repo, Number: 8, Phase: phase[0].Key,
			Via: store.RepairByPerson, By: "alice", Key: "1"})
	})
	if err != nil {
		t.Fatal(err)
	}
	e.later(89 * time.Minute)
	if e.hosts.Opened != 0 {
		t.Fatal("a revert while the repair waits for its checks")
	}
	e.later(time.Minute)
	if e.hosts.Opened != 1 {
		t.Fatalf("%d reverts after 90 minutes", e.hosts.Opened)
	}
}

func TestAGreenRevertIsMergedAndItsIssueIsHandedOver(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	e.turnRed()
	e.later(time.Hour)
	// The first pass only opens the revert; the next one reads its checks.
	e.react()
	if e.hosts.Merged != 0 {
		t.Fatal("merged before the required checks passed")
	}
	e.hosts.Change(func() { e.hosts.Required = events.ConclusionSuccess })
	e.react()
	// A restart and further sweeps repeat nothing.
	e.react()
	again := newReactOn(t, e.env, ReactorOptions{Route: repairOff().Route, Tracker: e.tracker, CodeHost: e.host,
		RedReverts: map[string]time.Duration{repo: time.Hour}, RedRevertHost: e.hosts})
	again.react()
	if e.hosts.Opened != 1 || e.hosts.Merged != 1 || e.hosts.PutBack != 1 {
		t.Fatalf("%d opened, %d merged, %d put back", e.hosts.Opened, e.hosts.Merged, e.hosts.PutBack)
	}
	if !slices.Contains(e.hosts.Labels, ReadyLabel) {
		t.Errorf("labels taken off %v", e.hosts.Labels)
	}
	var handovers []string
	for _, w := range e.tracker.Writes() {
		if w.Kind == fake.WriteHandover {
			handovers = append(handovers, w.Text)
		}
	}
	if len(handovers) != 1 || !strings.Contains(handovers[0], events.Code("ci")) || !strings.Contains(handovers[0], redCheck.URL) {
		t.Errorf("handovers %q", handovers)
	}
	merged, err := LastMerge(e.ctx, e.store, ref(7))
	if err != nil || merged.Reverted == nil || merged.Reverted.Revert != 50 || merged.Reverted.By != store.ByDispatcher {
		t.Errorf("merge %+v, %v", merged, err)
	}
	done := e.recorded(events.RedRevertDone)
	if len(done) != 1 || done[0].Number != 7 || len(e.recorded(events.RedRevertAsked)) != 0 {
		t.Errorf("done %+v", done)
	}
	// The owner is told.
	sent := e.notified()
	if !slices.Contains(sent, "merge_taken_back "+repo+"#7") {
		t.Errorf("messages %v", sent)
	}
	got, err := report.Read(e.ctx, e.store, start.Add(-time.Hour), e.clock.Now().Add(time.Hour), repo)
	if err != nil || got.Totals.Reverted != 1 {
		t.Errorf("report counts %d taken back, %v", got.Totals.Reverted, err)
	}

	// The base stays red after the one revert: a person is asked, once.
	e.hosts.Change(func() { e.hosts.Commits["merge-of-revert"] = failing(redCheck) })
	e.react()
	e.react()
	asked := e.recorded(events.RedRevertAsked)
	if e.hosts.Opened != 1 || len(asked) != 1 || !strings.Contains(asked[0].Reason, "still red") {
		t.Errorf("%d reverts, asked %+v", e.hosts.Opened, asked)
	}
}

func TestOnlyAProvenCauseIsTakenBack(t *testing.T) {
	t.Parallel()
	two := []events.BaseMerge{{Commit: "other", Pull: 11, Item: 6}, {Commit: "merge", Pull: 12, Item: 7}}
	for name, c := range map[string]struct {
		merges []events.BaseMerge
		change func(h *fake.RevertHost)
	}{
		"no finished run between green and red": {two, func(*fake.RevertHost) {}},
		"the merge has no finished run":         {nil, func(h *fake.RevertHost) { delete(h.Commits, "merge") }},
		"the check did not pass before":         {nil, func(h *fake.RevertHost) { h.Commits["green"] = green("lint") }},
		"the last green one is not green":       {nil, func(h *fake.RevertHost) { delete(h.Commits, "green") }},
		"the merge fails another check": {nil, func(h *fake.RevertHost) {
			h.Commits["merge"] = failing(events.FailedCheck{Name: "lint"})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRevertEnv(t)
			c.change(e.hosts)
			e.turnRed(c.merges...)
			e.later(3 * time.Hour)
			if e.hosts.Opened != 0 || len(e.recorded(events.RedRevertAsked)) != 0 {
				t.Errorf("%d reverts, asked %+v", e.hosts.Opened, e.recorded(events.RedRevertAsked))
			}
		})
	}
}

func TestAKnownFlakyCheckProvesNothing(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	data, err := json.Marshal(events.FlakyCheck{Repo: repo, Check: "ci", Commit: headB})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: events.SourceGitHub,
		Key: events.FlakyKey(repo, headB, "ci"), Type: events.CheckFlaky, Payload: data}); err != nil {
		t.Fatal(err)
	}
	e.turnRed()
	e.later(2 * time.Hour)
	if e.hosts.Opened != 0 {
		t.Error("a flaky check led to a revert")
	}
}

func TestAPersonIsAskedInsteadOfAMerge(t *testing.T) {
	t.Parallel()
	success := func(h *fake.RevertHost) { h.Required = events.ConclusionSuccess }
	for name, c := range map[string]struct {
		change func(h *fake.RevertHost)
		want   string
	}{
		"a migration": {func(h *fake.RevertHost) {
			h.Sources[12] = events.RevertSource{Merged: true, Files: []string{"internal/store/migrations/0001_a.sql"}}
		}, "the merge brought a migration"},
		"a workflow file": {func(h *fake.RevertHost) {
			h.Sources[12] = events.RevertSource{Merged: true, Files: []string{".github/workflows/ci.yml"}}
		}, "changes the workflow file"},
		"a protected path": {func(h *fake.RevertHost) {
			h.Sources[12] = events.RevertSource{Merged: true, Files: []string{"scripts/verify.sh"}}
		}, "protected"},
		"a revert": {func(h *fake.RevertHost) {
			h.Sources[12] = events.RevertSource{Merged: true, IsRevert: true, Files: []string{"docs/a.md"}}
		}, "is a revert"},
		"a conflict": {func(h *fake.RevertHost) {
			h.OpenError = fmt.Errorf("%w: conflict", events.ErrRevertImpossible)
		}, "cannot be opened"},
		"a conflict found later": {func(h *fake.RevertHost) { success(h); h.Mergeable = "CONFLICTING" }, "conflicts"},
		"red checks":             {func(h *fake.RevertHost) { h.Required = events.ConclusionFailure }, "checks of the revert are red"},
		"a protected path in the revert": {func(h *fake.RevertHost) {
			success(h)
			h.Files = []string{"scripts/verify.sh"}
		}, "protected"},
		"a closed revert": {func(h *fake.RevertHost) { h.State = "CLOSED" }, "closed"},
		"a refused merge": {func(h *fake.RevertHost) {
			success(h)
			h.MergeError = fmt.Errorf("%w: review required", events.ErrRevertImpossible)
		}, "cannot be merged"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRevertEnv(t)
			c.change(e.hosts)
			e.turnRed()
			e.later(time.Hour)
			e.react()
			e.react()
			e.asked(c.want)
		})
	}
}

func TestAChangedRevertBranchIsNotMerged(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	e.turnRed()
	e.later(time.Hour)
	e.hosts.Change(func() { e.hosts.Head, e.hosts.Required = "another", events.ConclusionSuccess })
	e.react()
	e.asked("was changed")

	// A person merges it: the issue is put back then.
	e.hosts.Change(func() { e.hosts.State = "MERGED" })
	e.react()
	e.react()
	if e.hosts.PutBack != 1 || len(e.recorded(events.RedRevertDone)) != 1 {
		t.Errorf("%d put back", e.hosts.PutBack)
	}
}

func TestACauseOfNoItemAsksAPerson(t *testing.T) {
	t.Parallel()
	for name, merge := range map[string]events.BaseMerge{
		"without a pull request": {Commit: "merge"},
		"of no item":             {Commit: "merge", Pull: 12},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRevertEnv(t)
			e.turnRed(merge)
			e.later(time.Hour)
			e.react()
			if n := len(e.recorded(events.RedRevertAsked)); n != 1 || e.hosts.Opened != 0 {
				t.Errorf("asked %d times, %d opened", n, e.hosts.Opened)
			}
			// The message links nothing that is not there.
			want := fmt.Sprintf("revert_asks %s#%d", repo, merge.Pull)
			if sent := e.notified(); !slices.Contains(sent, want) {
				t.Errorf("messages %v, want %s", sent, want)
			}
		})
	}
}

func TestAFailedWriteIsTriedAgainAndAGreenBaseStopsTheRevert(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	e.hosts.OpenError = errors.New("no network")
	red := e.turnRed()
	e.clock.Advance(time.Hour)
	if err := e.reactor.ProcessAll(e.ctx); err == nil {
		t.Fatal("no error")
	}
	e.hosts.Change(func() { e.hosts.OpenError = nil })
	e.react()
	if e.hosts.Opened != 1 {
		t.Fatalf("%d opened", e.hosts.Opened)
	}
	e.base(events.BaseGreen, headB, red)
	e.hosts.Change(func() { e.hosts.Required = events.ConclusionSuccess })
	e.react()
	e.asked("green again")
}

func TestAPauseAndASettingThatIsOffHoldTheRevertBack(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	e.turnRed()
	if _, _, err := e.store.Pause(e.ctx, repo, "update", "alice"); err != nil {
		t.Fatal(err)
	}
	e.later(2 * time.Hour)
	if e.hosts.Opened != 0 {
		t.Error("a revert during a pause")
	}
	off := newReactOn(t, e.env, ReactorOptions{Route: repairOff().Route, RedRevertHost: e.hosts})
	if _, _, err := e.store.Unpause(e.ctx, repo, "alice"); err != nil {
		t.Fatal(err)
	}
	off.react()
	if e.hosts.Opened != 0 {
		t.Error("a revert without the setting")
	}
}

func TestAMergedRepairIsWaitedForAsOneThatWaitsForItsChecks(t *testing.T) {
	t.Parallel()
	e := newRevertEnv(t)
	e.turnRed()
	phase, err := e.store.RepoEventsSince(e.ctx, events.SourceGitHub, events.BaseRed, time.Time{})
	if err != nil || len(phase) != 1 {
		t.Fatalf("phase %v, %v", phase, err)
	}
	// Item 7 is merged: named as the repair, the base has 30 minutes to turn green.
	err = e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.NameRepairTx(ctx, tx, store.BaseRepairSpec{Repo: repo, Number: 7, Phase: phase[0].Key,
			Via: store.RepairByPerson, By: "alice", Key: "1"})
	})
	if err != nil {
		t.Fatal(err)
	}
	e.later(75 * time.Minute)
	if e.hosts.Opened != 0 {
		t.Fatal("a revert right after the repair was merged")
	}
}
