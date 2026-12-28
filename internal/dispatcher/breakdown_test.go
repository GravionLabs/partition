package dispatcher

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const proposals = `{"issues":[{"title":"[PBI] feat: one","body":"## Acceptance criteria\n\n- a\n\nTouches: a\nTests: a\nLevel: low\nSize: S","blockers":[]},` +
	`{"title":"[PBI] feat: two","body":"## Acceptance criteria\n\n- b\n\nTouches: b\nTests: b\nLevel: low\nSize: M","blockers":["part 1","#3"]}]}`

func TestABreakdownRunsAndIsShown(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	input := BreakdownInput(github.Feature{Number: 5, Title: "[Feature] big", Body: "Text\n/release",
		SubIssues: []github.SubIssue{{Number: 8, Title: "Done\npart", State: "closed"}}})
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindBreakdown, Repo: repo, Input: input})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	for _, part := range []string{"<<<data feature ", `Feature #5 "[Feature] big"`, "Text\n/release", `- #8 (closed) "Done part"`} {
		if !strings.Contains(job.Session.Prompt, part) {
			t.Errorf("no %q in\n%s", part, job.Session.Prompt)
		}
	}
	e.finish(job, proposals)
	// The next decision starts the check once, however often the loop runs.
	e.react()
	e.react()
	check := e.take()
	e.noJob()
	if check.Session.Role != flow.RoleBreakdownCheck || !strings.Contains(check.Session.Prompt, `- #8 (closed)`) {
		t.Fatalf("session %+v", check.Session)
	}
	e.finish(check, `{"verdict":"approve","commit":"`+headA+`","findings":[]}`)
	e.react()
	e.noJob()
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Fatalf("step %s, %q", got.Step, e.reason(ref))
	}
	var out bytes.Buffer
	if err := ShowTask(e.ctx, e.store, ref, &out); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"of kind breakdown: done", "part 1: [PBI] feat: one\n", "part 2: [PBI] feat: two\n",
		"blocked by: part 1, #3\n", "    Size: M\n"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("no %q in\n%s", part, out.String())
		}
	}
	if writes := e.writes(); len(writes) != 0 {
		t.Errorf("writes %q", writes)
	}
}

func TestASwitchedOffRepositoryGetsNoFurtherSessionOfABreakdown(t *testing.T) {
	t.Parallel()
	const faults = `{"verdict":"changes","commit":"` + headA + `","findings":[{"text":"a gap"}]}`
	for name, results := range map[string][]string{
		"before the check":  {proposals},
		"before going back": {proposals, faults},
	} {
		t.Run(name, func(t *testing.T) {
			off := false
			e := newReactEnv(t, ReactorOptions{TaskPolicy: func(r, kind string) (flow.Policy, error) {
				if off {
					return flow.Policy{}, flow.ErrRepoNotConfigured
				}
				return configured(r, kind)
			}})
			ref, err := e.breakdown(false, start)
			if err != nil {
				t.Fatal(err)
			}
			e.react()
			for _, result := range results[:len(results)-1] {
				e.finish(e.take(), result)
				e.react()
			}
			job := e.take()
			off = true
			e.finish(job, results[len(results)-1])
			e.react()
			e.noJob()
			if got := e.task(ref); got.Step != flow.StepFailed || !strings.Contains(e.reason(ref), "not configured") {
				t.Errorf("step %s, %q", got.Step, e.reason(ref))
			}
		})
	}
}

func TestTheProposalsOfAFailedBreakdownAreShownAsSuch(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	issues := protocol.Breakdown{Issues: []protocol.BreakdownIssue{}}
	showBreakdown(&b, issues, false, nil)
	showBreakdown(&b, issues, true, []protocol.Finding{{Text: "a gap"}})
	for _, part := range []string{"not checked", "found faults", "a gap", "No issue is proposed."} {
		if !strings.Contains(b.String(), part) {
			t.Errorf("no %q in\n%s", part, b.String())
		}
	}
}

func TestADecisionOfABreakdownThatWouldWriteIsRefused(t *testing.T) {
	t.Parallel()
	merge := flow.Decision{Actions: []flow.Action{{Kind: flow.ActionMerge}}}
	if err := refuseWrites(store.KindTask, flow.Breakdown{}, merge); err == nil {
		t.Error("a merge is taken")
	}
}

func (e *reactEnv) breakdown(allowCost bool, now time.Time) (store.ItemRef, error) {
	e.t.Helper()
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindBreakdown, Repo: repo, AllowCost: allowCost, Now: func() time.Time { return now },
	})
	return ref, err
}

func TestTheCostLimitsOfABreakdownHoldAndASettingChangesThem(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	first, err := e.breakdown(false, start)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.breakdown(true, start); err == nil || !strings.Contains(err.Error(), first.String()+" still breaks down") {
		t.Errorf("while one runs: %v", err)
	}
	e.react()
	e.spend(e.take(), proposals, 30)
	e.react()
	e.spend(e.take(), `{"verdict":"approve","commit":"`+headA+`","findings":[]}`, 0)
	e.react()
	if _, err := e.breakdown(false, start); !refusedForCost(err, "a run") {
		t.Errorf("after a costly run: %v", err)
	}
	e.noJob()
	if err := setCostLimits(e.ctx, e.store, flow.KindBreakdown, CostLimits{RunCostUSD: 40, WeekCostUSD: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.breakdown(false, start); !refusedForCost(err, "the last 7 days") {
		t.Errorf("past the week: %v", err)
	}
	if _, err := e.breakdown(true, start); err != nil {
		t.Errorf("allowed: %v", err)
	}
}
