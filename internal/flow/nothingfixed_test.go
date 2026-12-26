package flow_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// changesAt is a verdict changes about a commit.
func changesAt(commit string) string {
	return `{"verdict":"changes","commit":"` + commit + `","findings":[{"text":"the owner has to decide"}]}`
}

// reviewing is an item of a flow whose first review runs, at commitA.
func reviewing(t *testing.T, f flow.Flow) *run {
	t.Helper()
	r, _ := newRunOf(t, f, flow.DefaultPolicy("owner", "main"))
	r.policy.Budget = 20
	r.implemented("")
	r.reviewed()
	return r
}

// round is a review that asks for changes at a commit and the fix that follows,
// which ends with head.
func (r *run) round(commit, head string) flow.Decision {
	r.t.Helper()
	job(r.t, r.result(changesAt(commit)), flow.RoleFix)
	return r.fixEnds(head)
}

func (r *run) fixEnds(head string) flow.Decision {
	r.t.Helper()
	return r.result(`{"head_commit":"` + head + `"}`)
}

// goesOn expects the review of head to follow.
func (r *run) goesOn(d flow.Decision, head string) {
	r.t.Helper()
	if h := d.Handover(); h != nil || d.Step != flow.StepReview {
		r.t.Fatalf("decision %+v, want a review", d)
	}
	r.reviewedAt(head)
}

func handsOverForNothingFixed(t *testing.T, d flow.Decision) string {
	t.Helper()
	h := d.Handover()
	if h == nil || h.Code != flow.CodeNothingFixed || d.Step != flow.StepHandover || len(d.Jobs) != 0 ||
		slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionReadPull }) {
		t.Fatalf("decision %+v, want the handover %s without a session or a read", d, flow.CodeNothingFixed)
	}
	return h.Reason
}

func TestTheSecondFixThatChangesNothingHandsOver(t *testing.T) {
	r := reviewing(t, flow.DefaultV15{})
	r.goesOn(r.round(commitA, commitA), commitA)
	reason := handsOverForNothingFixed(t, r.round(commitA, commitA))
	for _, want := range []string{"#12", commitA, "read the last finding, decide it, and change the issue or the branch before you give the item back"} {
		if !strings.Contains(reason, want) {
			t.Errorf("the reason lacks %q: %s", want, reason)
		}
	}
}

// The review of a disturbance does not start a repair session either: the
// repair step stays untouched.
func TestNothingFixedStartsNoRepair(t *testing.T) {
	r := reviewing(t, flow.DefaultV15{})
	r.goesOn(r.round(commitA, commitA), commitA)
	d := r.round(commitA, commitA)
	if slices.ContainsFunc(d.Events, func(e flow.NewEvent) bool { return e.Type == flow.EventRepairSession }) {
		t.Errorf("events %+v", d.Events)
	}
	handsOverForNothingFixed(t, d)
}

func TestAnApprovalAfterTheFirstGoesOnToTheMerge(t *testing.T) {
	r := reviewing(t, flow.DefaultV15{})
	r.goesOn(r.round(commitA, commitA), commitA)
	if d := r.result(approves(commitA)); d.Step != flow.StepMerge || !merges(d) {
		t.Fatalf("decision %+v, want the merge", d)
	}
}

func TestWhatStartsTheCountAnew(t *testing.T) {
	t.Run("a fix with a new head", func(t *testing.T) {
		r := reviewing(t, flow.DefaultV15{})
		r.goesOn(r.round(commitA, commitA), commitA)
		r.goesOn(r.round(commitA, commitB), commitB)
		r.goesOn(r.round(commitB, commitB), commitB)
		handsOverForNothingFixed(t, r.round(commitB, commitB))
	})
	t.Run("a new head that GitHub reports before the result", func(t *testing.T) {
		r := reviewing(t, flow.DefaultV15{})
		r.goesOn(r.round(commitA, commitA), commitA)
		job(t, r.result(changesAt(commitA)), flow.RoleFix)
		r.event(flow.EventPullHeadChanged, `{"pull":12,"head":"`+commitB+`","head_ref":"agent/7-delivery"}`)
		r.goesOn(r.fixEnds(commitB), commitB)
		r.goesOn(r.round(commitB, commitB), commitB)
	})
	t.Run("an approval", func(t *testing.T) {
		r := reviewing(t, flow.DefaultV15{})
		r.goesOn(r.round(commitA, commitA), commitA)
		r.refused(r.result(approves(commitA)), flow.RefusedChecksFailed)
		// The fix for the red check changes nothing either.
		r.goesOn(r.fixEnds(commitA), commitA)
		r.goesOn(r.round(commitA, commitA), commitA)
		handsOverForNothingFixed(t, r.round(commitA, commitA))
	})
	handedOver := func(t *testing.T) *run {
		r := reviewing(t, flow.DefaultV15{})
		r.goesOn(r.round(commitA, commitA), commitA)
		handsOverForNothingFixed(t, r.round(commitA, commitA))
		return r
	}
	afterwards := func(t *testing.T, r *run, d flow.Decision) {
		t.Helper()
		r.goesOn(d, commitA)
		r.goesOn(r.round(commitA, commitA), commitA)
		handsOverForNothingFixed(t, r.round(commitA, commitA))
	}
	t.Run("giving the item back", func(t *testing.T) {
		r := handedOver(t)
		afterwards(t, r, r.event(flow.EventItemResumed, `{"by":"owner"}`))
	})
	t.Run("accepting it again", func(t *testing.T) {
		r := handedOver(t)
		r.event(flow.EventItemWithdrawn, `{}`)
		afterwards(t, r, r.event(flow.EventItemAccepted, `{}`))
	})
	t.Run("giving it back after one", func(t *testing.T) {
		r := reviewing(t, flow.DefaultV15{})
		r.goesOn(r.round(commitA, commitA), commitA)
		r.event(flow.EventItemTakenOver, `{"by":"owner"}`)
		r.event(flow.EventJobResult, `{"outcome":"cancelled"}`)
		r.goesOn(r.event(flow.EventItemResumed, `{"by":"owner"}`), commitA)
		r.goesOn(r.round(commitA, commitA), commitA)
	})
}

func TestASessionWithoutAResultNeitherCountsNorStartsAnew(t *testing.T) {
	for name, disturb := range map[string]func(r *run) flow.Decision{
		"cancelled": func(r *run) flow.Decision { return r.event(flow.EventJobResult, `{"outcome":"cancelled"}`) },
		"failed":    func(r *run) flow.Decision { return r.event(flow.EventJobResult, `{"outcome":"failed"}`) },
		"lost":      func(r *run) flow.Decision { return r.event(flow.EventJobLeaseLost, `{}`) },
	} {
		t.Run(name, func(t *testing.T) {
			// Before the first: it does not count.
			r := reviewing(t, flow.DefaultV15{})
			job(t, r.result(changesAt(commitA)), flow.RoleFix)
			job(t, disturb(r), flow.RoleFix)
			r.goesOn(r.fixEnds(commitA), commitA)
			// Between the two: the count is kept.
			job(t, r.result(changesAt(commitA)), flow.RoleFix)
			job(t, disturb(r), flow.RoleFix)
			handsOverForNothingFixed(t, r.fixEnds(commitA))
		})
	}
}

// A fix that no verdict changes asked for does not count.
func TestAFixForSomethingElseDoesNotCount(t *testing.T) {
	// refused brings an item to a merge and ends the fix its refusal starts
	// without a new commit.
	refused := func(reason string) func(t *testing.T, r *run) {
		return func(t *testing.T, r *run) {
			job(t, r.refused(r.result(approves(commitA)), reason), flow.RoleFix)
			r.goesOn(r.fixEnds(commitA), commitA)
		}
	}
	for name, fix := range map[string]func(t *testing.T, r *run){
		"a red check":      refused(flow.RefusedChecksFailed),
		"missing pictures": refused(flow.RefusedNoPictures),
		"a conflict": func(t *testing.T, r *run) {
			d := r.refused(r.result(approves(commitA)), flow.RefusedConflict)
			job(t, d, flow.RoleFix)
			r.goesOn(r.fixEnds(commitA), commitA)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := reviewing(t, flow.DefaultV15{})
			fix(t, r)
			r.goesOn(r.round(commitA, commitA), commitA)
			handsOverForNothingFixed(t, r.round(commitA, commitA))
		})
	}
	// conflictBeforeReview ends the fix of a conflict the read before a review
	// found, with a head.
	conflictBeforeReview := func(t *testing.T, r *run, head string) {
		t.Helper()
		d := r.event(flow.EventPullRead, `{"request":`+strconv.FormatInt(r.position, 10)+`,"pull":12,"head":"`+commitA+`","conflict":true}`)
		job(t, d, flow.RoleFix)
		r.goesOn(r.fixEnds(head), head)
	}
	t.Run("a conflict between two neither counts nor starts anew", func(t *testing.T) {
		r := reviewing(t, flow.DefaultV15{})
		if d := r.round(commitA, commitA); d.Step != flow.StepReview {
			t.Fatalf("decision %+v", d)
		}
		conflictBeforeReview(t, r, commitA)
		handsOverForNothingFixed(t, r.round(commitA, commitA))
	})
	t.Run("a conflict solved with a new head starts anew", func(t *testing.T) {
		r := reviewing(t, flow.DefaultV15{})
		r.round(commitA, commitA)
		conflictBeforeReview(t, r, commitC)
		r.goesOn(r.round(commitC, commitC), commitC)
	})
}

func TestTheReasonHasTheSummaryOfTheLastSessionAsData(t *testing.T) {
	last := func(t *testing.T, summary string) string {
		t.Helper()
		r := reviewing(t, flow.DefaultV15{})
		r.goesOn(r.round(commitA, commitA), commitA)
		job(t, r.result(changesAt(commitA)), flow.RoleFix)
		data, err := json.Marshal(summary)
		if err != nil {
			t.Fatal(err)
		}
		return handsOverForNothingFixed(t, r.event(flow.EventJobResult,
			`{"outcome":"succeeded","result":{"head_commit":"`+commitA+`"},"summary":`+string(data)+`}`))
	}
	got := last(t, "  only @owner\ncan `run`\tit\u202e. ")
	if !strings.HasSuffix(got, "; of the last session it said: `only @owner can 'run' it.`") {
		t.Errorf("reason %q", got)
	}
	if strings.ContainsAny(got, "\n\t\u202e") {
		t.Errorf("reason %q is not one line", got)
	}
	long := last(t, strings.Repeat("ä", 10000))
	if !strings.HasSuffix(long, "`"+strings.Repeat("ä", 500)+" …`") {
		t.Errorf("reason of %d characters is not cut: %.200q", len([]rune(long)), long)
	}
	for _, empty := range []string{"", " \n\u200b "} {
		if got := last(t, empty); !strings.HasSuffix(got, "of the last session it gave no summary") {
			t.Errorf("%q: reason %q", empty, got)
		}
	}
}

func TestEarlierVersionsReviewAgain(t *testing.T) {
	r := reviewing(t, flow.DefaultV14{})
	for range 3 {
		r.goesOn(r.round(commitA, commitA), commitA)
	}
}
