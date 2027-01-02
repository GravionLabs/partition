package dispatcher

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func newFindingEnv(t *testing.T, of RoutineOptions) *proposeEnv {
	t.Helper()
	policy := flow.DefaultPolicy("owner", "main")
	policy.Budget = 10
	return newProposeEnv(t, ReactorOptions{Route: fixedRoute(flow.NameReport, policy)}, of)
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
	e := newFindingEnv(t, RoutineOptions{})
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
	if comment := e.tracker.ReportComment(ref(7)); !strings.Contains(comment, "Slow") || !strings.Contains(comment, "Open") {
		t.Errorf("the report lacks a finding:\n%s", comment)
	}
	// Nothing is written twice.
	e.clock.Advance(time.Hour)
	e.created(2)
}

func TestAStopBetweenAFindingsIssueAndItsRecordWritesNoSecond(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, RoutineOptions{})
	e.issues.cut = true
	e.answer(7, nil, finding("high", "Slow", "a.go"))
	e.clock.Advance(time.Hour)
	e.created(1)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 1 {
		t.Errorf("%d records", n)
	}
}

// The transaction that publishes a report also records that it was kept back.
func TestNoProposalFromAWithheldReport(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, RoutineOptions{})
	flaw := finding("critical", "Leak", "a.go")
	flaw.Security = true
	e.answer(7, nil, flaw, finding("low", "Slow", "d.go"))
	e.created(0)
	e.skipped("marked as a security flaw")
	e.skipped("was not published")
}
