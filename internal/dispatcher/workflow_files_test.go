package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

const changesCI = "pull request #12 changes `.github/workflows/ci.yml`; a person has to merge it"

// leftToAPerson brings item 7 to the refusal of its merge for a workflow file.
func (e *reactEnv) leftToAPerson() {
	e.t.Helper()
	review := e.toReview()
	if err := e.host.NeedPerson(repo, 12, changesCI); err != nil {
		e.t.Fatal(err)
	}
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
		e.t.Fatalf("step %s, merges %+v, want a handover without a merge", e.step(), e.host.Merges())
	}
}

// mergeByHand merges pull request 12 as a person does.
func (e *reactEnv) mergeByHand() {
	e.t.Helper()
	if _, err := e.host.Merge(e.ctx, repo, 12, headA, "merge"); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

// Items run on every version, and none of them knows the reason: each hands
// over at once, without a session, a timer or another try.
func TestEveryVersionHandsOverAPullRequestThatChangesWorkflowFiles(t *testing.T) {
	t.Parallel()
	for _, f := range flow.Builtin().All() {
		if f.Name() != "default" {
			continue
		}
		t.Run(fmt.Sprintf("v%d", f.Version()), func(t *testing.T) {
			only, err := flow.NewRegistry(f)
			if err != nil {
				t.Fatal(err)
			}
			e := newReactEnv(t, ReactorOptions{Flows: only, CloseIssues: func(string) bool { return true }})
			e.leftToAPerson()
			if v := e.itemState(7).FlowVersion; v != f.Version() {
				t.Fatalf("the item runs on v%d", v)
			}
			if got := e.handovers(); !slices.Equal(got, []string{"the merge was refused: workflow_files: " + changesCI}) {
				t.Errorf("handovers %q", got)
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type IN ($1, $2)`, flow.EventRepairSession, flow.EventMergeFailed); n != 0 {
				t.Errorf("%d repair sessions or failed merges, want none", n)
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventMergeRequested); n != 1 {
				t.Errorf("%d merges asked for, want one", n)
			}
			e.none()

			e.mergeByHand()
			step, closes := flow.StepMerged, []string{ref(7).String() + " #12"}
			if f.Version() < 3 {
				// Their handover is final; the issue is closed all the same.
				step = flow.StepHandover
			}
			if e.step() != step || !slices.Equal(e.closes(), closes) {
				t.Errorf("after the merge: step %s, closes %q; want %s, %q", e.step(), e.closes(), step, closes)
			}
			e.react()
			if got := e.closes(); !slices.Equal(got, closes) {
				t.Errorf("closes %q", got)
			}
			e.none()
		})
	}
}

func TestFilesThatCannotBeReadMergeNothingAndAreReadAgain(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	e.host.FailFiles(errors.New("HTTP 502"))
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'error' = 'HTTP 502'`, flow.EventMergeFailed); n != 1 ||
		e.step() != flow.StepMerge || len(e.host.Merges()) != 0 {
		t.Fatalf("step %s, %d failures, merges %+v", e.step(), n, e.host.Merges())
	}
	e.host.FailFiles(nil)
	e.clock.Advance(flow.MergeRetryDelay)
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

func TestTheMergeAsksWhetherAPersonHasToDoIt(t *testing.T) {
	t.Parallel()
	host := &stubHost{reads: []events.PullState{open(headA, "success")}, person: changesCI}
	typ, o := (&Reactor{host: host}).merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedWorkflowFiles || o.Error != changesCI || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
	host = &stubHost{reads: []events.PullState{open(headA, "success")}, personErr: errors.New("HTTP 502")}
	typ, o = (&Reactor{host: host}).merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeFailed || o.Error != "HTTP 502" || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
}

// What the merge of a person closes after a pull request was left to them.
func TestTheCloseAfterAPersonInAHandover(t *testing.T) {
	t.Parallel()
	t.Run("the setting is off", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{})
		e.leftToAPerson()
		e.mergeByHand()
		if e.step() != flow.StepMerged || len(e.closes()) != 0 {
			t.Errorf("step %s, closes %q", e.step(), e.closes())
		}
	})
	t.Run("the issue was taken back", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		e.withdraw()
		e.react()
		e.mergeByHand()
		if e.step() != flow.StepMerged || len(e.closes()) != 0 {
			t.Errorf("step %s, closes %q", e.step(), e.closes())
		}
	})
	t.Run("the issue was taken back and accepted again", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		e.withdraw()
		e.react()
		if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.mergeByHand()
		if got := e.closes(); !slices.Equal(got, []string{ref(7).String() + " #12"}) {
			t.Errorf("step %s, closes %q", e.step(), got)
		}
	})
	t.Run("another pull request of the item was merged", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		if err := e.host.Push(e.ctx, ref(7), 13, headB, "by-hand"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.host.Merge(e.ctx, repo, 13, headB, "merge"); err != nil {
			t.Fatal(err)
		}
		e.react()
		if e.step() != flow.StepMerged || !slices.Equal(e.closes(), []string{ref(7).String() + " #13"}) {
			t.Errorf("step %s, closes %q", e.step(), e.closes())
		}
	})
	t.Run("the item was given back and its files are clean now", func(t *testing.T) {
		e, woken := closing(t)
		e.leftToAPerson()
		if err := e.host.NeedPerson(repo, 12, ""); err != nil {
			t.Fatal(err)
		}
		if err := e.resume("owner"); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.approve(e.take(), headA)
		if e.step() != flow.StepMerged || len(e.closes()) != 1 || len(*woken) != 1 {
			t.Errorf("step %s, closes %q, woken %q; want one close", e.step(), e.closes(), *woken)
		}
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND key LIKE '%/close'`, events.TrackerWrite); n != 1 {
			t.Errorf("%d closes asked for, want one", n)
		}
	})
	t.Run("a close that failed is tried again", func(t *testing.T) {
		e, _ := closing(t)
		e.leftToAPerson()
		e.tracker.Fail(errors.New("GitHub is down"))
		e.mergeByHand()
		e.tracker.Fail(nil)
		e.clock.Advance(closeRetry)
		e.react()
		if got := e.closes(); len(got) != 1 || !strings.HasSuffix(got[0], "#12") {
			t.Errorf("closes %q", got)
		}
	})
}
