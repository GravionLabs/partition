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
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// replayHost keeps what a replay run wrote; issues are numbered from 7 on.
type replayHost struct {
	fail            error
	branches        []string
	issues          []string
	numbers         map[string]int
	body, lastTitle string
	// cleaned is what a clean-up wrote, in order.
	cleaned   []string
	failClose error
}

func (h *replayHost) CreateReplayBranch(_ context.Context, repo, branch, commit string) error {
	h.branches = append(h.branches, repo+" "+branch+" "+commit)
	return nil
}

func (h *replayHost) CreateReplayIssue(_ context.Context, _, mark, title, body string, _ time.Time) (int, error) {
	if h.fail != nil {
		return 0, h.fail
	}
	if h.numbers == nil {
		h.numbers = map[string]int{}
	}
	if _, ok := h.numbers[mark]; !ok {
		h.numbers[mark] = 7 + len(h.numbers)
		h.issues = append(h.issues, mark)
	}
	h.body, h.lastTitle = body, title
	return h.numbers[mark], nil
}

func (e *reactEnv) sandbox(on bool) {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, "admin"); err != nil && !errors.Is(err, store.ErrExists) {
		e.t.Fatal(err)
	}
	value := json.RawMessage(fmt.Sprintf(`{"on": true, "base": "main", "user": "owner", "sandbox": %t}`, on))
	if _, err := e.store.SetSetting(e.ctx, store.SettingScope{Repo: repo}, SettingRepository, value, "admin", nil); err != nil {
		e.t.Fatal(err)
	}
}

func startRun(t *testing.T, e *reactEnv, issues int) {
	t.Helper()
	var items []store.ReplayItem
	for n := 1; n <= issues; n++ {
		item := store.ReplayItem{Run: "first", N: n, Source: n, Commit: headB, Title: "old", Body: "text", FlowName: "default"}
		f, _ := flow.Builtin().Latest("default")
		item.FlowVersion = f.Version()
		policy := flow.DefaultPolicy("owner", item.Branch())
		policy.Prompts = map[string]string{"implement": "prompt of the file"}
		data, err := json.Marshal(policy)
		if err != nil {
			t.Fatal(err)
		}
		item.Policy = data
		items = append(items, item)
	}
	run := store.ReplayRun{Name: "first", Set: "set", Repo: repo, ConfigSHA256: "hash", LimitUSD: 2, StartedBy: "alice"}
	if err := e.store.StartReplay(e.ctx, run, items); err != nil {
		t.Fatal(err)
	}
}

func newReplayEnv(t *testing.T) (*reactEnv, *replayHost, *marks) {
	t.Helper()
	host, m := &replayHost{}, &marks{}
	e := newRoutineEnv(t, ReactorOptions{Marks: m}, RoutineOptions{Replays: host})
	m.store = e.store
	e.sandbox(true)
	return e, host, m
}

func TestAReplayRunWritesEachBranchIssueAndReleaseOnce(t *testing.T) {
	t.Parallel()
	e, host, m := newReplayEnv(t)
	startRun(t, e, 2)
	host.fail = errors.New("GitHub is down")
	if err := e.reactor.ProcessAll(e.ctx); err == nil {
		t.Fatal("no error")
	}
	host.fail = nil
	e.react()
	e.react()
	wantBranches := []string{
		repo + " partition/replay-first-1 " + headB, repo + " partition/replay-first-2 " + headB,
	}
	if !slices.Equal(host.branches, wantBranches) || len(host.issues) != 2 || len(m.calls) != 2 {
		t.Fatalf("branches %q, issues %q, marks %q", host.branches, host.issues, m.calls)
	}
	if host.lastTitle != "old" || host.body != "text\n\n<!-- partition:replay run=first n=2 -->" {
		t.Errorf("issue %q %q", host.lastTitle, host.body)
	}
	records, err := e.store.RepoEventsSince(e.ctx, store.SourceDispatcher, events.IssueReleased, start.AddDate(-20, 0, 0))
	if err != nil || len(records) != 2 {
		t.Fatalf("records %v, %v", records, err)
	}
	if p := string(records[0].Payload); !strings.Contains(p, `"by": "alice"`) || !strings.Contains(p, `"reason": "replay run first"`) {
		t.Errorf("release %s", p)
	}
}

func TestAReleaseThatEndsOnARetryStopsTheReplayRun(t *testing.T) {
	t.Parallel()
	e, _, m := newReplayEnv(t)
	startRun(t, e, 1)
	m.fail = errors.New("GitHub is down")
	if err := e.reactor.ProcessAll(e.ctx); err == nil {
		t.Fatal("no error")
	}
	// The retry finds the issue closed or its text edited.
	m.fail = fmt.Errorf("%w: the issue is closed", events.ErrReleaseEnded)
	e.clock.Advance(closeRetry)
	e.react()
	e.react()
	if run, _, err := e.store.RunningReplay(e.ctx); err != nil || run != nil {
		t.Fatalf("run %+v, %v", run, err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'replay.stopped'
		AND payload->>'reason' = 'issue #7 cannot be released'`); n != 1 || len(m.calls) != 2 {
		t.Errorf("%d events, marks %q", n, m.calls)
	}
}

func TestAReplayRunThatStopsWritesNothingOfTheItemsBehind(t *testing.T) {
	t.Parallel()
	ended := fmt.Errorf("%w: the issue is closed", events.ErrReleaseEnded)
	for name, retried := range map[string]bool{"at the first write": false, "on a retry": true} {
		t.Run(name, func(t *testing.T) {
			e, host, m := newReplayEnv(t)
			startRun(t, e, 3)
			if retried {
				m.fail = errors.New("GitHub is down")
				if err := e.reactor.ProcessAll(e.ctx); err == nil {
					t.Fatal("no error")
				}
				// The release is open until its retry is due.
				e.react()
				e.clock.Advance(closeRetry)
			}
			m.fail = ended
			e.react()
			e.react()
			if n := e.count(`SELECT count(*) FROM events WHERE type = 'replay.stopped'
				AND payload->>'reason' = 'issue #7 cannot be released'`); n != 1 {
				t.Errorf("%d events", n)
			}
			if len(host.branches) != 1 || len(host.issues) != 1 {
				t.Errorf("branches %q, issues %q", host.branches, host.issues)
			}
			for _, call := range m.calls {
				if !strings.HasPrefix(call, ref(7).String()+" ") {
					t.Errorf("mark %q", call)
				}
			}
		})
	}
}

func TestAReplayRunGoesOnOnceAnOpenReleaseIsWritten(t *testing.T) {
	t.Parallel()
	e, host, m := newReplayEnv(t)
	startRun(t, e, 2)
	m.fail = errors.New("GitHub is down")
	if err := e.reactor.ProcessAll(e.ctx); err == nil {
		t.Fatal("no error")
	}
	m.fail = nil
	e.clock.Advance(closeRetry)
	e.react()
	e.react()
	if run, _, err := e.store.RunningReplay(e.ctx); err != nil || run == nil {
		t.Fatalf("run %+v, %v", run, err)
	}
	if len(host.branches) != 2 || len(host.issues) != 2 || len(m.calls) != 3 {
		t.Errorf("branches %q, issues %q, marks %q", host.branches, host.issues, m.calls)
	}
}

func TestAPauseHoldsAReplayRunBack(t *testing.T) {
	t.Parallel()
	e, host, _ := newReplayEnv(t)
	startRun(t, e, 1)
	if _, _, err := e.store.Pause(e.ctx, "", "update", "admin"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if run, _, err := e.store.RunningReplay(e.ctx); err != nil || run == nil || len(host.branches) != 0 {
		t.Fatalf("run %+v, %v, %q", run, err, host.branches)
	}
}

func TestAReplayRunStopsWithoutTheSandboxMark(t *testing.T) {
	t.Parallel()
	e, host, _ := newReplayEnv(t)
	startRun(t, e, 1)
	e.sandbox(false)
	e.react()
	if run, _, err := e.store.RunningReplay(e.ctx); err != nil || run != nil || len(host.branches) != 0 {
		t.Fatalf("run %+v, %v, %q", run, err, host.branches)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'replay.stopped' AND payload->>'reason' = $1
		AND payload->>'run' = 'first' AND payload->>'set' = 'set' AND payload->>'config_sha256' = 'hash'
		AND payload->>'limit_usd' = '2' AND payload->>'started_by' = 'alice'`, store.ReplayNoSandbox); n != 1 {
		t.Errorf("%d events", n)
	}
}

// replayed takes item 7 of a run to the review of a pull request into main.
func replayed(t *testing.T) *reactEnv {
	t.Helper()
	e, _, _ := newReplayEnv(t)
	e.sandbox(true)
	if _, err := e.store.SetSetting(e.ctx, store.SettingScope{}, store.PromptSetting("implement"),
		json.RawMessage(`"prompt of the web app"`), "admin", nil); err != nil {
		t.Fatal(err)
	}
	startRun(t, e, 1)
	e.react()
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	if job.Session.Base != "partition/replay-first-1" || !strings.Contains(job.Session.Prompt, "prompt of the file") ||
		strings.Contains(job.Session.Prompt, "web app") {
		t.Fatalf("session %+v", job.Session)
	}
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finishCosting(job, `{"number":12,"head_commit":"`+headA+`"}`, 0.5)
	e.react()
	return e
}

func TestAPullRequestOfAReplayRunIsNotMergedIntoAnotherBranch(t *testing.T) {
	t.Parallel()
	e := replayed(t)
	review := e.take()
	e.finishCosting(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`, 0.5)
	e.react()
	e.checks(events.ConclusionSuccess)
	if len(e.host.Merges()) != 0 || e.step() != flow.StepHandover {
		t.Fatalf("merges %+v, step %s", e.host.Merges(), e.step())
	}
}

func TestAPullRequestOfAReplayRunIsMergedIntoItsBranchAndEndsTheRun(t *testing.T) {
	t.Parallel()
	e := replayed(t)
	e.host.Retarget(repo, 12, "partition/replay-first-1")
	review := e.take()
	e.finishCosting(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`, 0.5)
	e.react()
	e.checks(events.ConclusionSuccess)
	e.react()
	if len(e.host.Merges()) != 1 || e.step() != flow.StepMerged {
		t.Fatalf("merges %+v, step %s", e.host.Merges(), e.step())
	}
	if n := e.count(`SELECT count(*) FROM replay_runs WHERE state = 'done'`); n != 1 {
		t.Errorf("the run is not done")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'replay.finished'`); n != 1 {
		t.Errorf("%d events of the end", n)
	}
	// A run that is done is cleaned up as a stopped one.
	e.react()
	if runs := e.uncleaned(); len(runs) != 0 {
		t.Errorf("not cleaned up: %+v", runs)
	}
}

func TestNoMergeOfAReplayRunOnceTheSandboxMarkIsGone(t *testing.T) {
	t.Parallel()
	e := replayed(t)
	e.host.Retarget(repo, 12, "partition/replay-first-1")
	review := e.take()
	e.sandbox(false)
	e.finishCosting(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`, 0.5)
	e.react()
	e.checks(events.ConclusionSuccess)
	if len(e.host.Merges()) != 0 || e.step() != flow.StepHandover {
		t.Fatalf("merges %+v, step %s", e.host.Merges(), e.step())
	}
}
