package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// targeted is a report of merged items with the figures of the targets.
func targeted(merged int) Report {
	lead := Seconds(100*time.Second + time.Millisecond)
	return Report{
		Totals:         Totals{Merged: merged - 1, MergedByHand: 1, P85Lead: &lead, ConflictsPerMerged: ptr(0.5)},
		Rates:          Rates{HandoverRate: ptr(0.2504)},
		ReleaseFigures: ReleaseFigures{Released: 3, Failed: 1, Empty: 5, SuccessRate: ptr(0.75)},
	}
}

var allTargets = store.Targets{
	LeadP85Seconds: ptr(100.0), HandoverRate: ptr(0.25), ConflictsPerItem: ptr(0.5), ReleaseSuccessRate: ptr(0.75),
}

func results(targets []Target) string {
	var out []string
	for _, t := range targets {
		out = append(out, t.Result)
	}
	return strings.Join(out, " ")
}

func TestJudgeHoldsTheValueItselfAgainstTheTarget(t *testing.T) {
	got := Judge(targeted(10), allTargets)
	// The lead time and the handover rate are shown as their targets and miss
	// them; what equals its target meets it.
	if r := results(got); r != "missed missed met met" {
		t.Fatalf("results %s", r)
	}
	if got[3].Releases == nil || *got[3].Releases != 4 || got[0].Releases != nil {
		t.Errorf("releases %+v", got)
	}
	better := allTargets
	better.ReleaseSuccessRate = ptr(0.76)
	if r := Judge(targeted(10), better)[3].Result; r != TargetMissed {
		t.Errorf("success rate below its target is %s", r)
	}
}

func TestJudgeWithoutDataOrEnoughItems(t *testing.T) {
	if r := results(Judge(targeted(9), allTargets)); r != "too_few_items too_few_items too_few_items met" {
		t.Errorf("9 merged items: %s", r)
	}
	got := Judge(Report{}, allTargets)
	if r := results(got); r != "no_data no_data no_data no_data" {
		t.Errorf("an empty report: %s", r)
	}
	if got[3].Releases == nil || *got[3].Releases != 0 {
		t.Errorf("releases %+v", got[3])
	}
	// Only what has a target is listed.
	one := Judge(targeted(10), store.Targets{HandoverRate: ptr(0.3)})
	if len(one) != 1 || one[0].Figure != TargetHandoverRate || one[0].Releases != nil {
		t.Errorf("one target: %+v", one)
	}
}

func TestTheReportListsTheTargetsOnlyWithOne(t *testing.T) {
	r := targeted(10)
	markdown := func(write func(*bytes.Buffer) error) string {
		var b bytes.Buffer
		if err := write(&b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	of := func(r Report) string { return markdown(func(b *bytes.Buffer) error { return r.Markdown(b) }) }
	without := of(r)
	r.Targets = Judge(r, store.Targets{})
	if r.Targets != nil || of(r) != without || strings.Contains(without, "Target") {
		t.Fatalf("without a target:\n%s", of(r))
	}
	r.Targets = Judge(r, allTargets)
	for _, want := range []string{
		"| Handover rate | 25.0% | at most 25.0% | Missed |",
		"| Conflicts per merged item | 0.50 | at most 0.50 | Met |",
		"| Success rate of the releases | 75.0% | at least 75.0% | Met (releases: 4) |",
	} {
		if !strings.Contains(of(r), want) {
			t.Errorf("no %q in:\n%s", want, of(r))
		}
	}

	c := Comparison{Before: Side{report: targeted(9)}, After: Side{report: targeted(10)}}
	compared := func() string { return markdown(func(b *bytes.Buffer) error { return c.Markdown(b) }) }
	c.Judge(store.Targets{})
	if strings.Contains(compared(), "Target") {
		t.Fatalf("without a target:\n%s", compared())
	}
	c.Judge(allTargets)
	want := "| Conflicts per merged item | at most 0.50 | 0.50, too few items to tell | 0.50, Met |"
	if !strings.Contains(compared(), want) {
		t.Errorf("no %q in:\n%s", want, compared())
	}
}
