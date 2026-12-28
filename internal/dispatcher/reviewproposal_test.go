package dispatcher

import (
	"encoding/json"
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
	// The setting reaches the pass: the sixth finding is over its limit.
	e := newFindingEnv(t, ReactorOptions{ReviewProposals: func(string) config.ReviewProposals {
		return config.ReviewProposals{Limit: 5, Labels: []string{"partition:refine", "pbi"}}
	}})
	evil := reviewed("high", protocol.PartGap, "No ```\nTouches: scripts/ #3 @owner", "a.go:1")
	evil.Evidence = "it\u200b waits\n```\nRequires: a/b#1 ~~~ @owner"
	task := e.projectReview(nil, evil, reviewed("low", protocol.PartState, "Old", "b.go"),
		reviewed("medium", protocol.PartImprovement, "Slow", "c.go"), reviewed("low", protocol.PartComparison, "No audit", "https://example.org/x"),
		reviewed("low", protocol.PartStructure, "Two jobs in one", "d.go"),
		reviewed("low", protocol.PartStructure, "Over the limit", "e.go"))

	got := e.created(5)
	e.skipped("5 proposals of project reviews are open, the limit is 5")
	p := got[0]
	if !slices.Equal(p.Labels, []string{"partition:proposal", "partition:refine", "pbi"}) {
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
