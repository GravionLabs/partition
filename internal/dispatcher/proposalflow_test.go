package dispatcher

import (
	"encoding/json"
	"errors"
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

func TestAFingerprintIsProposedOnceAndADeclinedOneNever(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.report(entryJSON("fault", "one", "t", e.handedOver(7, "two reviews approved #7 without showing it; first: a")))
	first := e.created(1)[0]

	// Another subject, item and number in the reason: the same evidence.
	e.report(entryJSON("improvement", "two", "t", e.handedOver(8, "two reviews approved #8 without showing it; first: b")))
	e.created(1)
	e.skipped("open proposal")

	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "three", "t", e.handedOver(9, "two reviews approved #9 without showing it")))
	e.created(1)
	e.skipped("declined")
}

func TestADeclinedRedPhaseHoldsForThatPhaseOnly(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	red := e.red("test")
	e.report(entryJSON("fault", "red", "t", red))
	first := e.created(1)[0]
	if !strings.Contains(first.Body, "The check `test` passes on the base.") {
		t.Errorf("body:\n%s", first.Body)
	}
	e.issues.CloseProposal(first.Number, "duplicate", e.clock.Now())
	e.report(entryJSON("fault", "same phase", "t", red))
	e.created(1)
	e.report(entryJSON("fault", "a later phase", "t", e.red("test")))
	e.created(2)
}

func TestADeclinedFailedCheckDoesNotSilenceARedBase(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	failed := e.add(events.SourceGitHub, events.ChecksCompleted, nil,
		map[string]any{"failed_checks": []events.FailedCheck{{Name: "test"}}})
	e.report(entryJSON("fault", "pull request", "t", failed))
	first := e.created(1)[0]
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "red", "t", e.red("test")))
	e.created(2)
}

// The reasons as the flows write them, with another commit each time.
func TestTheCommitOfAHandoverIsNotPartOfItsFingerprint(t *testing.T) {
	t.Parallel()
	const one, two = "1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b", "fedcba9876543210fedcba9876543210fedcba98"
	for _, reason := range []string{
		"the checks of %s did not finish within 30 minutes",
		"the checks of %s failed, and the checks of the base main are red too",
		"a person reviews and merges #7 at %s",
	} {
		t.Run(reason, func(t *testing.T) {
			e := newMemoryProposals(t)
			e.report(entryJSON("fault", "one", "t", e.handedOver(7, fmt.Sprintf(reason, one))))
			first := e.created(1)[0]
			if !strings.Contains(first.Title, "SHA") {
				t.Errorf("title %q", first.Title)
			}
			e.report(entryJSON("fault", "two", "t", e.handedOver(8, fmt.Sprintf(reason, two))))
			e.created(1)
			e.skipped("open proposal")
		})
	}
}

func TestAProposalWhoseMarkAPersonRemovedIsStillKnown(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	red := e.red("test")
	e.report(entryJSON("fault", "a", "t", red))
	first := e.created(1)[0]
	e.issues.UnmarkProposal(first.Number)
	e.clock.Advance(proposalStates)
	e.report(entryJSON("fault", "b", "t", red))
	e.created(1)
	e.skipped("open proposal")
	if n := len(e.closed()); n != 0 {
		t.Errorf("recorded as closed %d times", n)
	}
	// The phase comes from the log too.
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "c", "t", red))
	e.created(1)
	e.skipped("declined")
}

func TestACompletedRedPhaseIsProposedAgainForALaterOne(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	red := e.red("test")
	e.report(entryJSON("fault", "red", "t", red))
	first := e.created(1)[0]
	// The evidence began before the close.
	e.clock.Advance(time.Hour)
	e.issues.CloseProposal(first.Number, "completed", e.clock.Now())
	e.report(entryJSON("fault", "from before", "t", red))
	e.created(1)
	e.skipped("before the fix")

	// A phase that begins after the close.
	e.clock.Advance(time.Hour)
	e.report(entryJSON("fault", "again", "t", e.red("test")))
	second := e.created(2)[1]
	if !strings.Contains(second.Body, fmt.Sprintf("#%d was closed as completed and did not hold", first.Number)) {
		t.Errorf("body:\n%s", second.Body)
	}
}

func TestACompletedProposalIsProposedAgainOnlyFromANewVersion(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.versionStarts("1")
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	first := e.created(1)[0]
	e.issues.CloseProposal(first.Number, "completed", e.clock.Now())
	e.clock.Advance(time.Hour)
	e.versionStarts("1")
	e.report(entryJSON("fault", "b", "t", e.handedOver(8, "stuck")))
	e.created(1)
	e.versionStarts("2")
	e.report(entryJSON("fault", "c", "t", e.handedOver(9, "stuck")))
	e.created(2)
}

func TestNothingIsWrittenForAHandoverOfARedPhaseATaskHandles(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{
		redHandover,
		"the checks of " + headA + " failed, and the checks of the base main were red too and have not turned green; last: x",
	} {
		t.Run(reason, func(t *testing.T) {
			e := newMemoryProposals(t)
			e.redTask(e.red("test"), flow.StepDone)
			e.report(entryJSON("improvement", "red", "t", e.handedOver(7, reason)))
			e.created(0)
			e.skipped("handles its red phase")
		})
	}
}

func TestAHandoverAfterTheBaseTurnedGreenIsOfThePhaseOfItsRepairSession(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.redTask(e.red("test"), flow.StepDone)
	ref := store.ItemRef{Repo: repo, Number: 7}
	e.add(store.SourceDispatcher, flow.EventRepairSession, &ref, map[string]string{"cause": "base"})
	e.green()
	e.report(entryJSON("fault", "red", "t", e.handedOver(7, redHandover+"; a repair session looked at it")))
	e.created(0)
	e.skipped("handles its red phase")
}

func TestADeclinedRedHandoverHoldsForItsPhaseOnly(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.red("test")
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, redHandover)))
	first := e.created(1)[0]
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.report(entryJSON("fault", "same phase", "t", e.handedOver(8, redHandover)))
	e.created(1)
	e.skipped("declined")
	e.green()
	e.red("test")
	e.report(entryJSON("fault", "a later phase", "t", e.handedOver(9, redHandover)))
	e.created(2)
}

func TestNothingIsWrittenForACriterionThatHasAnIssue(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.add(events.SourceGitHub, events.DefectReported, nil, events.Defect{Repo: repo, Issue: 40, Item: 7})
	e.report(entryJSON("fault", "criterion", "t", e.handedOver(7, "stuck")))
	e.created(0)
	e.skipped("names item #7")
}

func TestAFailedWriteIsTriedAgainAndGivesOneIssue(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.issues.Fail(errors.New("down"))
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	e.created(0)
	e.issues.Fail(nil)
	e.created(0)
	e.clock.Advance(closeRetry)
	e.created(1)
	e.created(1)
	if got := keysOf(e.events(events.ProposalWritten)); got != "proposal/"+repo+"/task-100/3/1" {
		t.Errorf("recorded as %q", got)
	}
}

func TestAProposalUnderTheOldNameIsFoundUntilTheChangeoverEnds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ended bool
		asked []string
		want  int
	}{
		"not ended": {false, []string{"partition:proposal", "agent:proposal"}, 1},
		"ended":     {true, []string{"partition:proposal"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMemoryProposals(t)
			file := &config.File{Repos: []config.Repo{{Repo: repo, OldLabelsEnded: c.ended}}}
			e.settings.labels = file.ProposalLabels
			// An issue under the old name that the log has no record of.
			e.issues.labels, e.issues.cut = []string{"agent:proposal"}, true
			e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
			e.created(1)
			clear(e.pass.memory.retries)
			e.created(c.want)
			if !slices.Equal(e.issues.asked, c.asked) {
				t.Errorf("asked for %v, want %v", e.issues.asked, c.asked)
			}
		})
	}
}

func TestWithoutTheSettingThereIsNoProposal(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.settings.observe = []string{"acme/other"}
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	e.created(0)
}

func TestAClosedProposalIsRecorded(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	p := e.created(1)[0]
	e.issues.CloseProposal(p.Number, "completed", e.clock.Now())
	e.clock.Advance(proposalStates)
	e.react()
	states := e.events(events.ProposalState)
	if len(states) != 1 || !slices.Equal(e.closed(), []int{p.Number}) {
		t.Fatalf("%d states, closed %v", len(states), e.closed())
	}
	if want := fmt.Sprintf("proposal-state/%s#%d/%d/false", repo, p.Number, e.clock.Now().UnixNano()); states[0].Key != want {
		t.Errorf("key %s, want %s", states[0].Key, want)
	}
}

// The states of the open ones are read also where the setting is off: they
// stop observations. A repository that left partition.yaml is left alone.
func TestWithTheSettingOffTheStatesOfOpenProposalsAreStillRead(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.settings.observe, e.settings.gone = nil, []string{"acme/gone"}
	e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck")))
	n, err := e.issues.CreateProposal(t.Context(), repo, events.NewProposal{})
	if err != nil {
		t.Fatal(err)
	}
	e.write(store.SourceDispatcher, events.ProposalWritten, nil, proposalRecord{Repo: repo, Issue: n})
	e.write(store.SourceDispatcher, events.ProposalWritten, nil, proposalRecord{Repo: "acme/gone", Issue: 1})
	e.created(1)
	e.issues.CloseProposal(n, "completed", e.clock.Now())
	e.clock.Advance(proposalStates - time.Second)
	e.created(1)
	if got := e.closed(); len(got) != 0 {
		t.Errorf("read again too early: %v", got)
	}
	e.clock.Advance(time.Second)
	// The entry of the report is still not written.
	e.created(1)
	if got := e.closed(); !slices.Equal(got, []int{n}) {
		t.Errorf("closed %v", got)
	}
	reads := e.issues.reads
	e.clock.Advance(proposalStates)
	e.created(1)
	if e.issues.reads != reads {
		t.Error("the states are read while none is open")
	}
}

func TestTheMostSevereFindingsComeFirstAtTheLimit(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	var findings []protocol.ReportFinding
	for i := range maxOpenProposals {
		findings = append(findings, finding("low", fmt.Sprintf("Small %c", 'a'+i), "a.go"))
	}
	findings = append(findings, finding("medium", "Middle", "a.go"), finding("critical", "Worst", "a.go"), finding("high", "Bad", "a.go"))
	e.answer(7, findings...)

	got := e.created(maxOpenProposals)
	for i, severity := range []string{"critical", "high", "medium", "low"} {
		if !strings.Contains(got[i].Title, severity+" finding") {
			t.Errorf("proposal %d: %q", i, got[i].Title)
		}
	}
	if n := len(e.reasons("10 proposals are open, the limit is 10")); n != 3 {
		t.Errorf("%d skipped", n)
	}
	// A skipped one stays skipped, also once there is room again.
	e.issues.CloseProposal(got[0].Number, "completed", e.clock.Now())
	e.clock.Advance(time.Hour)
	e.created(maxOpenProposals)
}

func TestAFindingIsProposedOnceWhileOpenAndADeclinedOneNever(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.answer(7, finding("high", "Slow start", "a.go:1"), finding("high", "slow start!", "a.go:2-4"))
	first := e.created(1)[0]
	e.answer(8, finding("low", "Slow start.", "a.go:90"))
	e.created(1)
	e.skipped("open proposal")

	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.clock.Advance(time.Hour)
	e.answer(9, finding("high", "Slow start", "a.go:1"))
	e.created(1)
	e.skipped("declined")
}

func TestACompletedFindingIsProposedAgainOnlyByALaterReport(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.answer(7, finding("high", "Slow", "a.go"))
	first := e.created(1)[0]

	// Closed after the report of issue 8 was asked for.
	e.issues.CloseProposal(first.Number, "completed", e.clock.Now().Add(time.Hour))
	e.answer(8, finding("high", "Slow", "a.go"))
	e.created(1)
	e.skipped("before the fix")

	e.clock.Advance(2 * time.Hour)
	e.answer(9, finding("high", "Slow", "a.go"))
	if p := e.created(2)[1]; !strings.Contains(p.Body, fmt.Sprintf("#%d was closed as completed and did not hold", first.Number)) {
		t.Errorf("body:\n%s", p.Body)
	}
}

func TestAFindingIsNotProposedWithTheSettingOff(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.settings.observe = nil
	e.answer(7, finding("high", "Slow", "a.go"))
	e.created(0)
}
func TestTheLimitOfTheProposalsOfProjectReviews(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.settings.reviews = config.ReviewProposals{Limit: 2}
	e.projectReview(reviewed("low", protocol.PartGap, "Small", "a.go"), reviewed("medium", protocol.PartGap, "Middle", "b.go"),
		reviewed("critical", protocol.PartGap, "Worst", "c.go"), reviewed("high", protocol.PartGap, "Bad", "d.go"))

	got := e.created(2)
	if got[0].Title != "[PBI] proposal: gap, Worst" || got[1].Title != "[PBI] proposal: gap, Bad" {
		t.Errorf("titles %q, %q", got[0].Title, got[1].Title)
	}
	if n := len(e.reasons("2 proposals of project reviews are open, the limit is 2")); n != 2 {
		t.Errorf("%d skipped", n)
	}
}

// Proposals of reviews and the others have a limit each.
func TestTheProposalsOfReviewsAndTheOthersDoNotCountForEachOther(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	var reviews []protocol.ProjectFinding
	var reports []protocol.ReportFinding
	for i := range maxOpenProposals + 1 {
		reviews = append(reviews, reviewed("low", protocol.PartGap, fmt.Sprintf("Review %c", 'a'+i), "a.go"))
		reports = append(reports, finding("low", fmt.Sprintf("Report %c", 'a'+i), "a.go"))
	}
	e.projectReview(reviews...)
	e.created(config.DefaultReviewProposalsLimit)
	e.skipped("10 proposals of project reviews are open, the limit is 10")

	e.answer(7, reports...)
	e.created(config.DefaultReviewProposalsLimit + maxOpenProposals)
	e.skipped("10 proposals are open, the limit is 10")
}

func TestOthersAtTheirLimitLeaveRoomForReviews(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	var reports []protocol.ReportFinding
	for i := range maxOpenProposals {
		reports = append(reports, finding("low", fmt.Sprintf("Report %c", 'a'+i), "a.go"))
	}
	e.answer(7, reports...)
	e.created(maxOpenProposals)
	e.projectReview(reviewed("low", protocol.PartGap, "Slow", "b.go"))
	e.created(maxOpenProposals + 1)
}

func TestAFingerprintCountsForBothKindsOfReport(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.answer(7, finding("high", "Slow start", "a.go:1"))
	first := e.created(1)[0]
	e.projectReview(reviewed("high", protocol.PartGap, "slow start!", "a.go:9"), reviewed("low", protocol.PartGap, "Other", "b.go"))
	got := e.created(2)
	e.skipped("open proposal")

	// The other way round, and declined.
	e.answer(8, finding("low", "Other.", "b.go:3"))
	e.created(2)
	e.issues.CloseProposal(first.Number, "not_planned", e.clock.Now())
	e.issues.CloseProposal(got[1].Number, "not_planned", e.clock.Now())
	e.clock.Advance(time.Hour)
	e.projectReview(reviewed("high", protocol.PartState, "Slow start", "a.go"))
	e.answer(9, finding("low", "Other", "b.go"))
	e.created(2)
	e.skipped("declined")
}

func TestACompletedFindingIsProposedAgainOnlyByALaterReview(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.projectReview(reviewed("high", protocol.PartGap, "Slow", "a.go"))
	first := e.created(1)[0]

	e.issues.CloseProposal(first.Number, "completed", e.clock.Now().Add(time.Hour))
	e.projectReview(reviewed("high", protocol.PartGap, "Slow", "a.go"))
	e.created(1)
	e.skipped("before the fix")

	e.clock.Advance(2 * time.Hour)
	e.projectReview(reviewed("high", protocol.PartGap, "Slow", "a.go"))
	if p := e.created(2)[1]; !strings.Contains(p.Body, fmt.Sprintf("#%d was closed as completed and did not hold", first.Number)) {
		t.Errorf("body:\n%s", p.Body)
	}
}

func TestAProposalOfAReviewGetsTheLabelsOfTheSetting(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.settings.reviews = config.ReviewProposals{Limit: 10, Labels: []string{"partition:refine", "pbi"}}
	e.projectReview(reviewed("high", protocol.PartGap, "Slow", "a.go"))
	if got := e.created(1)[0].Labels; !slices.Equal(got, []string{"partition:proposal", "partition:refine", "pbi"}) {
		t.Errorf("labels %v", got)
	}
	// Proposals of other reports do not get them.
	e.answer(7, finding("high", "Token", "b.go"))
	if got := e.created(2)[1].Labels; !slices.Equal(got, []string{"partition:proposal"}) {
		t.Errorf("labels %v", got)
	}
}

func TestNoProposalFromAReviewThatFailedOrWithTheSettingOff(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	found := protocol.ProjectReport{Findings: []protocol.ProjectFinding{reviewed("high", protocol.PartGap, "Slow", "a.go")}}
	e.reviewEnds(flow.StepFailed, found)
	e.created(0)
	e.settings.observe = nil
	e.reviewEnds(flow.StepDone, found)
	e.created(0)
}

// The observation of a pattern gives one proposal, whose record says what it
// holds.
func TestTheObservationOfAPatternGivesOneProposal(t *testing.T) {
	t.Parallel()
	e := newMemoryProposals(t)
	e.settings.observe, e.settings.patterns = nil, []string{repo}
	noticed := e.write(store.SourceDispatcher, EventPatternNoticed, nil,
		patternNote{Repo: repo, Pattern: patternFile, Subject: "a.go", At: start, Events: []int64{1}, Files: []string{"a.go"}})
	observation, _, err := e.startTask(t.Context(), TaskRequest{Kind: flow.KindObserve, Repo: repo, Cause: fmt.Sprintf("pattern/%d", noticed)})
	if err != nil {
		t.Fatal(err)
	}
	accepted := e.write(store.SourceDispatcher, EventReportAccepted, &observation,
		json.RawMessage(`{"entries":[`+entryJSON("improvement", "the cause", "t", noticed)+`,`+entryJSON("improvement", "another", "t", noticed)+`]}`))
	// Its issue is written, but the dispatcher stops before the record.
	e.issues.cut = true
	e.created(1)
	clear(e.pass.memory.retries)
	if p := e.created(1)[0]; p.Title != "[PBI] proposal: conflicts in a file, a.go" {
		t.Errorf("title %q", p.Title)
	}
	records := e.events(events.ProposalWritten)
	if len(records) != 1 || records[0].Key != fmt.Sprintf("proposal/%s/task-%d/%d/1", repo, observation.Number, accepted) {
		t.Fatalf("records %+v", records)
	}
	var r proposalRecord
	if e.read(records[0], &r); r.Through != noticed || !r.At.Equal(start) || r.Measure == nil || !slices.Equal(r.Measure.Files, []string{"a.go"}) {
		t.Errorf("record %+v", r)
	}
}

// The dispatcher stops after it wrote an issue and before the record: the issue
// is found by its mark and recorded, and no second one is written.
func TestAnIssueWithoutARecordIsRecordedAndNotWrittenAgain(t *testing.T) {
	t.Parallel()
	for name, write := range map[string]func(e *memoryProposals){
		"an entry":              func(e *memoryProposals) { e.report(entryJSON("fault", "a", "t", e.handedOver(7, "stuck"))) },
		"a finding":             func(e *memoryProposals) { e.answer(7, finding("high", "Slow", "a.go")) },
		"a finding of a review": func(e *memoryProposals) { e.projectReview(reviewed("high", protocol.PartGap, "Slow", "a.go")) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newMemoryProposals(t)
			e.issues.cut = true
			write(e)
			first := e.created(1)[0]
			if n := len(e.events(events.ProposalWritten)); n != 0 {
				t.Fatalf("%d records", n)
			}
			e.clock.Advance(closeRetry)
			e.created(1)
			var r proposalRecord
			records := e.events(events.ProposalWritten)
			if len(records) != 1 {
				t.Fatalf("%d records", len(records))
			}
			if e.read(records[0], &r); r.Issue != first.Number || !slices.Equal(r.Fingerprints, first.Mark.Fingerprints) {
				t.Errorf("record %+v of #%d", r, first.Number)
			}
			if n := len(e.events(EventProposalSkipped)); n != 0 {
				t.Errorf("%d entries are skipped", n)
			}
		})
	}
}
