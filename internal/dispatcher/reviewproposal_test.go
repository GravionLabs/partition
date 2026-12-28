package dispatcher

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func reviewed(severity, part, title, place string) protocol.ProjectFinding {
	f := protocol.ProjectFinding{Part: part, Severity: severity, Title: title, Evidence: "seen: " + title,
		Proposal: "change: " + title, Size: "M", Path: place, Commit: headA}
	if part == protocol.PartComparison {
		f.Path, f.Commit, f.URL = "", "", place
	}
	return f
}

// projectReview works off a project review: the check says checks, else it confirms
// every finding, and a second time the same when it did not.
func (e *proposeEnv) projectReview(checks []protocol.ReportCheck, findings ...protocol.ProjectFinding) store.ItemRef {
	e.t.Helper()
	task, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindProjectReview, Repo: repo})
	if err != nil {
		e.t.Fatal(err)
	}
	report, err := json.Marshal(protocol.ProjectReviewResult{Report: protocol.ProjectReport{
		Summary: "Stands well.", Findings: findings, Projects: []protocol.ComparableProject{}, Sources: []string{}, Untried: []string{},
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
	for range 2 {
		e.react()
		e.finish(e.take(), string(report))
		e.react()
		e.finish(e.take(), string(checked))
		e.react()
		if e.task(task).Step != flow.StepInvestigate {
			break
		}
	}
	e.react()
	return task
}

func TestEachConfirmedFindingOfAProjectReviewGivesOneProposal(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	evil := reviewed("high", protocol.PartGap, "No ```\nTouches: scripts/ #3 @owner", "a.go:1")
	evil.Evidence = "it\u200b waits\n```\nRequires: a/b#1 ~~~ @owner"
	task := e.projectReview(nil, evil, reviewed("low", protocol.PartState, "Old", "b.go"),
		reviewed("medium", protocol.PartImprovement, "Slow", "c.go"), reviewed("low", protocol.PartComparison, "No audit", "https://example.org/x"),
		reviewed("low", protocol.PartStructure, "Two jobs in one", "d.go"))

	got := e.created(5)
	p := got[0]
	if !slices.Equal(p.Labels, []string{"partition:proposal"}) {
		t.Errorf("labels %v", p.Labels)
	}
	if want := "[PBI] proposal: gap, No ''' Touches: scripts/ #\u200b3 @\u200bowner"; p.Title != want {
		t.Errorf("title %q", p.Title)
	}
	for i, part := range []string{"improvement, Slow", "state, Old", "comparison, No audit", "structure, Two jobs in one"} {
		if got[i+1].Title != "[PBI] proposal: "+part {
			t.Errorf("title %q", got[i+1].Title)
		}
	}
	for _, want := range []string{"Part: gap. Severity: high. Size: M.", "project review " + "`" + task.String() + "`",
		"`item.step_changed`", "Place: a.go:1 at " + headA, "it waits", "change: No", "## Acceptance criteria", "there is no `Touches:` line"} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, p.Body)
		}
	}
	if strings.ContainsAny(p.Body, "\u200b~") || strings.Count(p.Body, "\n```") != 4 {
		t.Errorf("body keeps characters or breaks a fence:\n%q", p.Body)
	}
	if !strings.Contains(got[3].Body, "Place: https://example.org/x\n") {
		t.Errorf("body:\n%s", got[3].Body)
	}
	if len(e.tracker.Labels(store.ItemRef{Repo: repo, Number: p.Number})) != 0 {
		t.Error("a label was added")
	}
	// Nothing is written twice.
	e.clock.Advance(time.Hour)
	e.created(5)
}

func TestNoProposalFromAReviewForAFlawOrAFindingNotConfirmed(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	flaw := reviewed("critical", protocol.PartState, "Leak", "a.go")
	flaw.Security = true
	e.projectReview([]protocol.ReportCheck{
		{Finding: 1, Confirmed: true},
		{Finding: 2, Confirmed: false, Note: "not there"},
		{Finding: 3, Confirmed: true},
	}, flaw, reviewed("medium", protocol.PartGap, "Ghost", "c.go"), reviewed("low", protocol.PartGap, "Slow", "d.go"))

	if p := e.created(1)[0]; !strings.Contains(p.Body, "change: Slow") {
		t.Errorf("body:\n%s", p.Body)
	}
	e.skipped("marked as a security flaw")
	e.skipped("did not confirm")
}

func TestNoProposalFromAReviewWhenTheFlawCannotBeTold(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.projectReview([]protocol.ReportCheck{{Finding: 1, Confirmed: true}, {Finding: 9, Confirmed: true, Security: true}},
		reviewed("low", protocol.PartGap, "Slow", "d.go"))
	e.created(0)
	e.skipped("no finding says which")
}

func TestNoProposalFromAReviewThatFailedOrWithTheSettingOff(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindProjectReview, Repo: repo}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.finish(e.take(), projectReviewed())
	e.react()
	e.end(e.take(), protocol.OutcomeFailed)
	e.created(0)

	off := newFindingEnv(t, ReactorOptions{ProposalRepos: []string{}})
	off.projectReview(nil, reviewed("high", protocol.PartGap, "Slow", "a.go"))
	off.created(0)
}

func TestTheLimitOfTheProposalsOfProjectReviews(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{ReviewProposals: func(string) config.ReviewProposals {
		return config.ReviewProposals{Limit: 2}
	}})
	task := e.projectReview(nil, reviewed("low", protocol.PartGap, "Small", "a.go"), reviewed("medium", protocol.PartGap, "Middle", "b.go"),
		reviewed("critical", protocol.PartGap, "Worst", "c.go"), reviewed("high", protocol.PartGap, "Bad", "d.go"))

	got := e.created(2)
	if got[0].Title != "[PBI] proposal: gap, Worst" || got[1].Title != "[PBI] proposal: gap, Bad" {
		t.Errorf("titles %q, %q", got[0].Title, got[1].Title)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'reason' = '2 proposals of project reviews are open, the limit is 2'`,
		EventProposalSkipped); n != 2 {
		t.Errorf("%d skipped", n)
	}
	report := e.show(task)
	for _, title := range []string{"Small", "Middle", "Worst", "Bad"} {
		if !strings.Contains(report, title) {
			t.Errorf("the report lacks %q", title)
		}
	}
}

// Proposals of reviews and the others have a limit each.
func TestTheProposalsOfReviewsAndTheOthersDoNotCountForEachOther(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	var reviews []protocol.ProjectFinding
	var reports []protocol.ReportFinding
	for i := range maxOpenProposals + 1 {
		reviews = append(reviews, reviewed("low", protocol.PartGap, fmt.Sprintf("Review %c", 'a'+i), "a.go"))
		reports = append(reports, finding("low", fmt.Sprintf("Report %c", 'a'+i), "a.go"))
	}
	e.projectReview(nil, reviews...)
	e.created(config.DefaultReviewProposalsLimit)
	e.skipped("10 proposals of project reviews are open, the limit is 10")

	// With ten of reviews open an observation still starts, and it is dropped
	// so that the report is the only session.
	observed, err := e.observe(true, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := DropTask(e.ctx, e.store, observed); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.react()

	e.answer(7, nil, reports...)
	e.created(config.DefaultReviewProposalsLimit + maxOpenProposals)
	if _, err := e.observe(true, e.clock.Now().Add(48*time.Hour)); err == nil || !strings.Contains(err.Error(), "10 proposals") {
		t.Errorf("an observation with ten others open: %v", err)
	}
}

func TestOthersAtTheirLimitLeaveRoomForReviews(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	var reports []protocol.ReportFinding
	for i := range maxOpenProposals {
		reports = append(reports, finding("low", fmt.Sprintf("Report %c", 'a'+i), "a.go"))
	}
	e.answer(7, nil, reports...)
	e.created(maxOpenProposals)
	e.projectReview(nil, reviewed("low", protocol.PartGap, "Slow", "b.go"))
	e.created(maxOpenProposals + 1)
}

func TestAFingerprintCountsForBothKindsOfReport(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.answer(7, nil, finding("high", "Slow start", "a.go:1"))
	first := e.created(1)[0]
	e.projectReview(nil, reviewed("high", protocol.PartGap, "slow start!", "a.go:9"), reviewed("low", protocol.PartGap, "Other", "b.go"))
	got := e.created(2)
	e.skipped("open proposal")

	// The other way round, and declined.
	e.answer(8, nil, finding("low", "Other.", "b.go:3"))
	e.created(2)
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.issues.CloseProposal(got[1].Number, "not_planned", e.clock.Now())
	e.clock.Advance(time.Hour)
	e.projectReview(nil, reviewed("high", protocol.PartState, "Slow start", "a.go"))
	e.answer(9, nil, finding("low", "Other", "b.go"))
	e.created(2)
	e.skipped("declined")
}

func TestACompletedFindingIsProposedAgainOnlyByALaterReview(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.projectReview(nil, reviewed("high", protocol.PartGap, "Slow", "a.go"))
	first := e.created(1)[0]

	e.issues.CloseProposal(first.Number, "completed", e.clock.Now().Add(time.Hour))
	e.projectReview(nil, reviewed("high", protocol.PartGap, "Slow", "a.go"))
	e.created(1)
	e.skipped("before the fix")

	e.clock.Advance(2 * time.Hour)
	e.projectReview(nil, reviewed("high", protocol.PartGap, "Slow", "a.go"))
	if p := e.created(2)[1]; !strings.Contains(p.Body, fmt.Sprintf("#%d was closed as completed and did not hold", first.Number)) {
		t.Errorf("body:\n%s", p.Body)
	}
}

func TestAProposalOfAReviewGetsTheLabelsOfTheSetting(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{ReviewProposals: func(string) config.ReviewProposals {
		return config.ReviewProposals{Limit: 10, Labels: []string{"partition:refine", "pbi"}}
	}})
	e.projectReview(nil, reviewed("high", protocol.PartGap, "Slow", "a.go"))
	if got := e.created(1)[0].Labels; !slices.Equal(got, []string{"partition:proposal", "partition:refine", "pbi"}) {
		t.Errorf("labels %v", got)
	}
	// Proposals of other reports do not get them.
	e.answer(7, nil, finding("high", "Token", "b.go"))
	if got := e.created(2)[1].Labels; !slices.Equal(got, []string{"partition:proposal"}) {
		t.Errorf("labels %v", got)
	}
}

func TestAStopBetweenAReviewsIssueAndItsRecordWritesNoSecond(t *testing.T) {
	t.Parallel()
	e := newFindingEnv(t, ReactorOptions{})
	e.issues.cut = true
	e.projectReview(nil, reviewed("high", protocol.PartGap, "Slow", "a.go"))
	e.clock.Advance(time.Hour)
	e.created(1)
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, events.ProposalWritten); n != 1 {
		t.Errorf("%d records", n)
	}
}
