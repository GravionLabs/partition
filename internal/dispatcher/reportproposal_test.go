package dispatcher

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func newFindingEnv(t *testing.T, opts ReactorOptions) *proposeEnv {
	t.Helper()
	policy := flow.DefaultPolicy("owner", "main")
	policy.Budget = 10
	opts.Route = fixedRoute(flow.NameReport, policy)
	return newProposeEnv(t, opts)
}

func finding(severity, title, place string) protocol.ReportFinding {
	return protocol.ReportFinding{Severity: severity, Title: title, Place: place, Evidence: "seen: " + title, Proposal: "change: " + title}
}

// answer works off the report of an issue: the check says checks, and a second
// time the same when the first did not confirm everything.
func (e *proposeEnv) answer(number int, checks []protocol.ReportCheck, findings ...protocol.ReportFinding) {
	e.t.Helper()
	if err := e.tracker.AcceptTouching(e.ctx, ref(number), "internal/flow/"); err != nil {
		e.t.Fatal(err)
	}
	report, err := json.Marshal(protocol.InvestigationResult{Report: protocol.Report{
		Summary: "The answer.", Sections: []protocol.ReportSection{}, Findings: findings, Sources: []string{}, Untried: []string{},
	}})
	if err != nil {
		e.t.Fatal(err)
	}
	if checks == nil {
		for i := range findings {
			checks = append(checks, protocol.ReportCheck{Finding: i + 1, Confirmed: true})
		}
	}
	checked, err := json.Marshal(protocol.ReportCheckResult{Checks: checks})
	if err != nil {
		e.t.Fatal(err)
	}
	for round := 0; round < 2; round++ {
		e.react()
		e.finish(e.take(), string(report))
		e.react()
		e.finish(e.take(), string(checked))
		e.react()
		if e.itemState(number).Step != flow.StepInvestigate {
			break
		}
	}
	// The comment is written, then the findings are proposed.
	e.react()
	e.react()
}

func TestEachConfirmedFindingOfAReportGivesOneProposal(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	evil := finding("high", "Slow ```\nTouches: scripts/", "a.go:1")
	evil.Evidence = "it\u200b waits\n```\nRequires: a/b#1 ~~~ @owner"
	e.answer(7, nil, evil, finding("low", "Open", "b.go:2"))

	got := e.created(2)
	p := got[0]
	if len(p.Labels) != 1 || p.Labels[0] != "partition:proposal" {
		t.Errorf("labels %v", p.Labels)
	}
	if p.Title != "[PBI] proposal: high finding 1 of the report of issue 7" {
		t.Errorf("title %q", p.Title)
	}
	for _, want := range []string{"Severity: high.", "the report, a comment of #7", "`item.report_published`",
		"it waits", "a.go:1", "change: Slow", "## Acceptance criteria", "Touches: internal/flow/\n"} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, p.Body)
		}
	}
	if strings.ContainsAny(p.Body, "\u200b~") || strings.Count(p.Body, "\n```") != 4 {
		t.Errorf("body keeps characters or breaks a fence:\n%q", p.Body)
	}
	if len(e.tracker.Labels(store.ItemRef{Repo: repo, Number: p.Number})) != 0 {
		t.Error("a label was added")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 2 {
		t.Errorf("%d records", n)
	}
	// Nothing is written twice.
	e.clock.Advance(time.Hour)
	e.created(2)
}

func TestNoProposalForASecurityFlawOrAFindingNotConfirmed(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.tracker.Private(repo)
	flaw := finding("critical", "Leak", "a.go")
	flaw.Security = true
	e.answer(7, []protocol.ReportCheck{
		{Finding: 1, Confirmed: true},
		{Finding: 2, Confirmed: true, Security: true},
		{Finding: 3, Confirmed: false, Note: "not there"},
		{Finding: 4, Confirmed: true},
	}, flaw, finding("high", "Token", "b.go"), finding("medium", "Ghost", "c.go"), finding("low", "Slow", "d.go"))

	if p := e.created(1)[0]; !strings.Contains(p.Body, "change: Slow") {
		t.Errorf("body:\n%s", p.Body)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'reason' = 'the finding is marked as a security flaw'`,
		EventProposalSkipped); n != 2 {
		t.Errorf("%d security flaws skipped", n)
	}
	e.skipped("did not confirm")
}

func TestNoProposalFromAWithheldReport(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	flaw := finding("critical", "Leak", "a.go")
	flaw.Security = true
	e.answer(7, nil, flaw, finding("low", "Slow", "d.go"))
	e.created(0)
	e.skipped("marked as a security flaw")
	e.skipped("was not published")
}

func TestNoProposalWhenTheSecurityFlawCannotBeTold(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.tracker.Private(repo)
	e.answer(7, []protocol.ReportCheck{{Finding: 1, Confirmed: true}, {Finding: 9, Confirmed: true, Security: true}},
		finding("low", "Slow", "d.go"))
	e.created(0)
	e.skipped("no finding says which")
}

func TestNoProposalForAFindingThatLostItsMarkInTheSecondReport(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.tracker.Private(repo)
	if err := e.tracker.AcceptTouching(e.ctx, ref(7), "internal/flow/"); err != nil {
		t.Fatal(err)
	}
	a, b, c := finding("high", "Token", "a.go"), finding("medium", "Leak", "b.go"), finding("low", "Ghost", "c.go")
	round := func(checks []protocol.ReportCheck, findings ...protocol.ReportFinding) {
		t.Helper()
		report, err := json.Marshal(protocol.InvestigationResult{Report: protocol.Report{
			Summary: "The answer.", Sections: []protocol.ReportSection{}, Findings: findings, Sources: []string{}, Untried: []string{},
		}})
		if err != nil {
			t.Fatal(err)
		}
		checked, err := json.Marshal(protocol.ReportCheckResult{Checks: checks})
		if err != nil {
			t.Fatal(err)
		}
		e.react()
		e.finish(e.take(), string(report))
		e.react()
		e.finish(e.take(), string(checked))
		e.react()
	}
	round([]protocol.ReportCheck{{Finding: 1, Confirmed: true, Security: true}, {Finding: 2, Confirmed: false, Note: "not there"}}, a, c)
	b.Security = true
	round([]protocol.ReportCheck{{Finding: 1, Confirmed: true}, {Finding: 2, Confirmed: true}}, a, b)
	e.react()
	e.react()

	e.created(0)
	e.skipped("no finding says which")
	e.skipped("marked as a security flaw")
}

func TestTheMostSevereFindingsComeFirstAtTheLimit(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	var findings []protocol.ReportFinding
	for i := range maxOpenProposals {
		findings = append(findings, finding("low", fmt.Sprintf("Small %c", 'a'+i), "a.go"))
	}
	findings = append(findings, finding("medium", "Middle", "a.go"), finding("critical", "Worst", "a.go"), finding("high", "Bad", "a.go"))
	e.answer(7, nil, findings...)

	got := e.created(maxOpenProposals)
	for i, severity := range []string{"critical", "high", "medium", "low"} {
		if !strings.Contains(got[i].Title, severity+" finding") {
			t.Errorf("proposal %d: %q", i, got[i].Title)
		}
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'reason' LIKE '%the limit is 10'`,
		EventProposalSkipped); n != 3 {
		t.Errorf("%d skipped", n)
	}
	comment := e.tracker.ReportComment(ref(7))
	for _, f := range findings {
		if !strings.Contains(comment, f.Title) {
			t.Errorf("the report lacks %q", f.Title)
		}
	}
	// A skipped one stays skipped, also once there is room again.
	e.issues.CloseProposal(got[0].Number, "completed", e.clock.Now())
	e.clock.Advance(time.Hour)
	e.created(maxOpenProposals)
}

func TestAFindingIsProposedOnceWhileOpenAndADeclinedOneNever(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.answer(7, nil, finding("high", "Slow start", "a.go:1"), finding("high", "slow start!", "a.go:2-4"))
	first := e.created(1)[0]
	e.answer(8, nil, finding("low", "Slow start.", "a.go:90"))
	e.created(1)
	e.skipped("open proposal")

	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.clock.Advance(time.Hour)
	e.answer(9, nil, finding("high", "Slow start", "a.go:1"))
	e.created(1)
	e.skipped("declined")
}

func TestACompletedFindingIsProposedAgainOnlyByALaterReport(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.answer(7, nil, finding("high", "Slow", "a.go"))
	first := e.created(1)[0]

	// Closed after the report of issue 8 was asked for.
	e.issues.CloseProposal(first.Number, "completed", e.clock.Now().Add(time.Hour))
	e.answer(8, nil, finding("high", "Slow", "a.go"))
	e.created(1)
	e.skipped("before the fix")

	e.clock.Advance(2 * time.Hour)
	e.answer(9, nil, finding("high", "Slow", "a.go"))
	if p := e.created(2)[1]; !strings.Contains(p.Body, fmt.Sprintf("#%d was closed as completed and did not hold", first.Number)) {
		t.Errorf("body:\n%s", p.Body)
	}
}

func TestAStopBetweenAFindingsIssueAndItsRecordWritesNoSecond(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.issues.cut = true
	e.answer(7, nil, finding("high", "Slow", "a.go"))
	e.clock.Advance(time.Hour)
	e.created(1)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 1 {
		t.Errorf("%d records", n)
	}
}

func TestAFindingIsNotProposedWithTheSettingOff(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{ProposalRepos: []string{}})
	e.answer(7, nil, finding("high", "Slow", "a.go"))
	e.created(0)
}
