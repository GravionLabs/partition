package dispatcher

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestWhichProposalsOfARepositoryAreWritten(t *testing.T) {
	t.Parallel()
	got := sourcesOf([]string{"a/one", "a/two"}, []string{"A/Two", "a/three"}, []string{"a/one", "a/four"})
	want := []repoSources{{"a/one", true, false, true}, {"a/two", true, true, false}, {"a/three", false, true, false}, {"a/four", false, false, true}}
	if !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// taskEvent is an event of task 3 at a position.
func taskEvent(position int64, payload string) store.Event {
	return store.Event{Position: position, Time: start, Payload: json.RawMessage(payload), Item: &store.ItemRef{Repo: repo, Number: 3, Kind: store.KindTask}}
}

func idsOf(pending []pendingEntry) string {
	var ids []string
	for _, p := range pending {
		ids = append(ids, p.id)
	}
	return strings.Join(ids, " ")
}

func TestWhichEntriesOfAReportArePending(t *testing.T) {
	t.Parallel()
	reports := []store.Event{taskEvent(9, `{"entries":[{"subject":"a"},{"subject":"b"}]}`), taskEvent(12, `{"entries":[]}`), taskEvent(15, `{"entries":[{"subject":"c"}]}`)}
	of := []patternNote{note(5, "a.go", start)}
	for name, c := range map[string]struct {
		ofPattern         map[int][]patternNote
		observe, patterns bool
		settled           map[string]bool
		want              string
	}{
		"all":                                    {nil, true, false, nil, "task-3/9/1 task-3/9/2 task-3/15/1"},
		"one is recorded":                        {nil, true, true, map[string]bool{"task-3/9/1": true}, "task-3/9/2 task-3/15/1"},
		"the setting is off":                     {nil, false, true, nil, ""},
		"of a pattern, the first of each report": {map[int][]patternNote{3: of}, false, true, nil, "task-3/9/1 task-3/15/1"},
		"of a pattern, the first is recorded":    {map[int][]patternNote{3: of}, true, true, map[string]bool{"task-3/9/1": true}, "task-3/15/1"},
		"of a pattern, patterns are off":         {map[int][]patternNote{3: of}, true, false, nil, ""},
		"of a pattern that is not in the log":    {map[int][]patternNote{3: nil}, true, true, nil, ""},
		"of a pattern of another task":           {map[int][]patternNote{4: of}, false, true, nil, ""},
	} {
		got, err := pendingReports(reports, c.ofPattern, c.observe, c.patterns, c.settled)
		if err != nil || idsOf(got) != c.want {
			t.Errorf("%s: %q, %v; want %q", name, idsOf(got), err, c.want)
		}
		for _, p := range got {
			if (p.pattern != nil) != (c.ofPattern != nil) {
				t.Errorf("%s: %s has the notes %+v", name, p.id, p.pattern)
			}
		}
	}
	if _, err := pendingReports([]store.Event{taskEvent(9, `[]`)}, nil, true, true, nil); err == nil || !strings.Contains(err.Error(), "event 9") {
		t.Errorf("a payload that is no report: %v", err)
	}
	rules, err := pendingRules([]store.Event{taskEvent(9, `{"proposals":[{"rule":{"cause":"x"}},{"rule":{"cause":"y"}}]}`)}, map[string]bool{"task-3/9/1": true})
	if err != nil || len(rules) != 1 || rules[0].id != "task-3/9/2" || rules[0].rule.Rule.Cause != "y" {
		t.Errorf("rules %+v, %v", rules, err)
	}
}

// refusals are the pending findings with why each is never proposed.
func refusals(pending []pendingEntry) (out []string) {
	for _, p := range pending {
		out = append(out, p.id+": "+p.finding.refusal)
	}
	return out
}

func TestWhichFindingsAreNeverProposed(t *testing.T) {
	t.Parallel()
	const (
		flaw     = "the finding is marked as a security flaw"
		unknown  = "the report names a security flaw and no finding says which"
		withheld = "the report names a security flaw and was not published"
		refuted  = "the check did not confirm the finding"
	)
	type found = protocol.ReportFinding
	low, high := found{Severity: "low"}, found{Severity: "high"}
	marked, unconfirmed := found{Severity: "critical", Security: true}, found{Severity: "medium", Unconfirmed: true}
	both := func(ids ...string) []string { return ids }
	for name, c := range map[string]struct {
		report   protocol.Report
		withheld bool
		settled  int
		want     []string
	}{
		"the most severe first":        {protocol.Report{Findings: []found{low, high, low}}, false, 0, both("2: ", "1: ", "3: ")},
		"one is recorded":              {protocol.Report{Findings: []found{low, high}}, false, 2, both("1: ")},
		"a flaw and one not confirmed": {protocol.Report{Security: true, Findings: []found{low, marked, unconfirmed}}, false, 0, both("2: "+flaw, "3: "+refuted, "1: ")},
		"kept back":                    {protocol.Report{Security: true, Findings: []found{low, marked}}, true, 0, both("2: "+flaw, "1: "+withheld)},
		"a flaw that no finding is":    {protocol.Report{Security: true, Findings: []found{low}}, false, 0, both("1: " + unknown)},
		"the mark of an earlier one is gone": {protocol.Report{Security: true, SecurityLost: true, Findings: []found{marked, low}}, false, 0,
			both("1: "+flaw, "2: "+unknown)},
		"none": {protocol.Report{}, false, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			payload, err := json.Marshal(flow.ReportPublished{Report: &c.report, Withheld: c.withheld})
			if err != nil {
				t.Fatal(err)
			}
			published := store.Event{Position: 9, Item: &store.ItemRef{Repo: repo, Number: 7}, Payload: payload}
			got, err := pendingFindings([]store.Event{published}, map[string]bool{fmt.Sprintf("issue-7/9/%d", c.settled): true})
			if err != nil || !slices.Equal(refusals(got), prefixed("issue-7/9/", c.want)) {
				t.Errorf("of a report %q, %v; want %q", refusals(got), err, c.want)
			}
			if c.withheld {
				return
			}
			// The same holds for a project review, which is never kept back.
			review := protocol.ProjectReport{Security: c.report.Security, SecurityLost: c.report.SecurityLost}
			for _, f := range c.report.Findings {
				review.Findings = append(review.Findings, protocol.ProjectFinding{Severity: f.Severity, Security: f.Security, Unconfirmed: f.Unconfirmed})
			}
			done := func(checked bool) []doneTask {
				state, err := json.Marshal(map[string]any{"report": review, "checked": checked})
				if err != nil {
					t.Fatal(err)
				}
				ended := taskEvent(9, `{}`)
				return []doneTask{{ended, store.Item{Ref: *ended.Item, State: state}}}
			}
			got, err = pendingReviews(done(true), map[string]bool{fmt.Sprintf("review-3/9/%d", c.settled): true})
			if err != nil || !slices.Equal(refusals(got), prefixed("review-3/9/", c.want)) {
				t.Errorf("of a review %q, %v; want %q", refusals(got), err, c.want)
			}
			if got, err = pendingReviews(done(false), nil); err != nil || len(got) != 0 {
				t.Errorf("of a review without a check %+v, %v", got, err)
			}
		})
	}
	if got, err := pendingFindings([]store.Event{{Payload: json.RawMessage(`{"withheld":false}`)}}, nil); err != nil || len(got) != 0 {
		t.Errorf("without a report: %+v, %v", got, err)
	}
}

func prefixed(prefix string, all []string) (out []string) {
	for _, s := range all {
		out = append(out, prefix+s)
	}
	return out
}

// outcome is a plan in one line: the reason and issue of a skipped one, else
// the title of the issue that is created.
func outcome(plan proposalPlan) string {
	if plan.issue != nil {
		return "write " + plan.issue.Title
	}
	return fmt.Sprintf("%s #%d", plan.record.Reason, plan.record.Issue)
}

// proposal is an issue with fingerprints that was closed at a time for a reason,
// open without one.
func proposal(reason string, closed time.Time, phase string, prints ...string) events.ProposalIssue {
	return events.ProposalIssue{Number: 40, Open: reason == "", StateReason: reason, ClosedAt: closed,
		Mark: events.ProposalMark{Entry: "task-1/1/1", Phase: phase, Fingerprints: prints}}
}

func TestWhatBecomesOfAnEntry(t *testing.T) {
	t.Parallel()
	item := ref(7)
	of := func(change func(*entryFacts)) entryFacts {
		f := entryFacts{grounds: grounds{all: []store.Evidence{{Position: 20, Type: "typ", Item: &item, Time: start}}, class: classHandover, tokens: []string{"handover/none/stuck"}}}
		if change != nil {
			change(&f)
		}
		return f
	}
	print := of(nil).fingerprints()[0]
	red := func(phase string, began time.Time) entryFacts {
		return of(func(f *entryFacts) { f.phase, f.phaseStart = phase, began })
	}
	task := func(step string) entryFacts {
		return of(func(f *entryFacts) {
			f.redTasks = []store.Item{{Ref: store.ItemRef{Repo: repo, Number: 3, Kind: store.KindTask}, Step: step}}
		})
	}
	starts := func(starts ...versionStart) entryFacts { return of(func(f *entryFacts) { f.starts = starts }) }
	const (
		write    = "write [PBI] proposal: improvement, handover/none/stuck"
		before   = "its evidence is from before the fix of a completed proposal #40"
		declined = "its fingerprint is declined #40"
	)
	closed := start.Add(-time.Hour)
	for name, c := range map[string]struct {
		facts    entryFacts
		existing []events.ProposalIssue
		want     string
		again    bool
	}{
		"new":                            {of(nil), nil, write, false},
		"no evidence":                    {entryFacts{}, nil, "the log has none of its events #0", false},
		"a task has its red phase":       {task(flow.StepDone), nil, repo + "#task-3 handles its red phase #0", false},
		"that task was dropped":          {task(flow.StepDropped), nil, write, false},
		"it rests on an acceptance":      {of(func(f *entryFacts) { f.all[0].Flow = flow.KindAcceptance }), nil, "it rests on the acceptance " + item.String() + ", which writes its own issues #0", false},
		"a bug issue names its item":     {of(func(f *entryFacts) { f.defects = []defect{{40, 8}, {41, 7}} }), nil, "the bug issue #41 names item #7 as its cause #0", false},
		"another fingerprint":            {of(nil), []events.ProposalIssue{proposal("", closed, "", "x")}, write, false},
		"open":                           {of(nil), []events.ProposalIssue{proposal("", closed, "", "x", print)}, "an open proposal has its fingerprint #40", false},
		"declined":                       {of(nil), []events.ProposalIssue{proposal("not_planned", closed, "", print)}, declined, false},
		"a duplicate":                    {of(nil), []events.ProposalIssue{proposal("duplicate", closed, "", print)}, declined, false},
		"the red phase was declined":     {red("p1", start), []events.ProposalIssue{proposal("not_planned", closed, "p1", print)}, declined, false},
		"another red phase was declined": {red("p2", start), []events.ProposalIssue{proposal("not_planned", closed, "p1", print)}, write, false},
		"the red phase was completed":    {red("p1", start), []events.ProposalIssue{proposal("completed", closed, "p1", print)}, before, false},
		"a red phase from before":        {red("p2", closed), []events.ProposalIssue{proposal("completed", closed, "p1", print)}, before, false},
		"a red phase after the fix":      {red("p2", start), []events.ProposalIssue{proposal("completed", closed, "p1", print)}, write, true},
		"a red phase long after the fix": {red("p2", start.Add(8*day)), []events.ProposalIssue{proposal("completed", closed, "p1", print)}, write, false},
		"no version since the fix":       {starts(versionStart{5, closed, "1"}), []events.ProposalIssue{proposal("completed", closed, "", print)}, before, false},
		"from before the new version":    {starts(versionStart{21, start, "2"}), []events.ProposalIssue{proposal("completed", closed, "", print)}, before, false},
		"from the new version":           {starts(versionStart{19, start, "2"}), []events.ProposalIssue{proposal("completed", closed, "", print)}, write, true},
	} {
		plan := planEntry(repo, pendingEntry{id: "task-3/9/1"}, c.facts, c.existing, nil)
		if got := outcome(plan); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if plan.record.Repo != repo || plan.record.Entry != "task-3/9/1" {
			t.Errorf("%s: record %+v", name, plan.record)
		}
		if plan.issue != nil && strings.Contains(plan.issue.Body, "#40 was closed as completed and did not hold") != c.again {
			t.Errorf("%s: the body names the earlier one: %t", name, !c.again)
		}
	}
}

func TestWhatBecomesOfAFinding(t *testing.T) {
	t.Parallel()
	f := finding("high", "Slow start", "a.go:1")
	print := findingFingerprint(f)
	others := func(n int, entry string) (out []events.ProposalIssue) {
		for range n {
			out = append(out, events.ProposalIssue{Number: 50, Open: true, Mark: events.ProposalMark{Entry: entry}})
		}
		return out
	}
	const write = "write [PBI] proposal: high finding 1 of the report of issue 7"
	report := reportFinding{item: ref(7), number: 1, finding: f}
	review, check := report, report
	review.review = &protocol.ProjectFinding{Part: protocol.PartGap, Title: "Slow start"}
	check.check, check.finding = &checkedPoint{release: 5, point: protocol.ReleaseCheckPoint{Point: "It is up"}}, protocol.ReportFinding{}
	const writeReview, writeCheck = "write [PBI] proposal: gap, Slow start", "write [PBI] proposal: release 5, It is up"
	for name, c := range map[string]struct {
		found    reportFinding
		asked    time.Time
		existing []events.ProposalIssue
		want     string
	}{
		"new":                              {report, start, nil, write},
		"open, whatever the line":          {report, start, []events.ProposalIssue{proposal("", start, "", findingFingerprint(finding("low", "slow start!", "a.go:2-4")))}, "an open proposal has its fingerprint #40"},
		"another file":                     {report, start, []events.ProposalIssue{proposal("", start, "", findingFingerprint(finding("high", "Slow start", "b.go:1")))}, write},
		"declined":                         {report, start, []events.ProposalIssue{proposal("not_planned", start, "", print)}, "its fingerprint is declined #40"},
		"asked for before the fix":         {report, start, []events.ProposalIssue{proposal("completed", start, "", print)}, "its evidence is from before the fix of a completed proposal #40"},
		"asked for after the fix":          {report, start.Add(time.Second), []events.ProposalIssue{proposal("completed", start, "", print)}, write},
		"nine are open":                    {report, start, others(9, "task-1/1/1"), write},
		"ten are open":                     {report, start, others(10, "task-1/1/1"), "10 proposals are open, the limit is 10 #0"},
		"ten of reviews are open":          {report, start, others(10, "review-1/1/1"), write},
		"ten of breakdowns are open":       {report, start, others(10, "breakdown-1/1/x"), write},
		"of a review, two of reviews":      {review, start, others(2, "review-1/1/1"), "2 proposals of project reviews are open, the limit is 2 #0"},
		"of a review, ten others":          {review, start, others(10, "task-1/1/1"), writeReview},
		"of a review, a report has it":     {review, start, []events.ProposalIssue{proposal("", start, "", print)}, "an open proposal has its fingerprint #40"},
		"a point of a release check":       {check, start, others(9, "task-1/1/1"), writeCheck},
		"a point, ten are open":            {check, start, others(10, "issue-1/1/1"), "10 proposals are open, the limit is 10 #0"},
		"a point of another release, open": {check, start, []events.ProposalIssue{proposal("", start, "", checkFingerprint(protocol.ReleaseCheckPoint{Point: "it is UP."}))}, "an open proposal has its fingerprint #40"},
	} {
		limit := proposalLimit{open: maxOpenProposals, what: "proposals"}
		if c.found.review != nil {
			limit = proposalLimit{2, "proposals of project reviews", []string{"pbi"}}
		}
		plan := planFinding(repo, pendingEntry{id: "e", finding: &c.found}, findingFacts{asked: c.asked, paths: []string{"a.go"}}, c.existing, limit, nil)
		if got := outcome(plan); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if plan.issue != nil && slices.Contains(plan.issue.Labels, "pbi") != (c.found.review != nil) {
			t.Errorf("%s: labels %q", name, plan.issue.Labels)
		}
		if plan.issue != nil && strings.Contains(plan.issue.Body, "Touches: a.go\n") != (c.want == write) {
			t.Errorf("%s: only the log of an issue names files:\n%s", name, plan.issue.Body)
		}
	}
}

func TestWhatBecomesOfAnObservationOfAPattern(t *testing.T) {
	t.Parallel()
	of := []patternNote{note(5, "a.go", start), note(9, "b.go", start)}
	of[0].Files, of[1].Files = []string{"a.go"}, []string{"b.go", "a.go", "no path"}
	first, second := of[0].fingerprint(), of[1].fingerprint()
	measure := &proposalMeasure{Figure: "f"}
	own := proposal("", start, "", first)
	own.Mark.Entry = "task-3/9/1"
	const write = "write [PBI] proposal: conflicts in a file, a.go and 1 more"
	for name, c := range map[string]struct {
		existing []events.ProposalIssue
		want     string
	}{
		"new":             {nil, write},
		"another is open": {[]events.ProposalIssue{proposal("", start, "", "x")}, write},
		"one is open":     {[]events.ProposalIssue{proposal("", start, "", second)}, "a proposal of this pattern is open or declined #40"},
		"declined":        {[]events.ProposalIssue{proposal("not_planned", start, "", first)}, "a proposal of this pattern is open or declined #40"},
		"completed":       {[]events.ProposalIssue{proposal("completed", start, "", first)}, write},
		"its own issue":   {[]events.ProposalIssue{own}, " #40"},
	} {
		plan := planPattern(repo, pendingEntry{id: "task-3/9/1", pattern: of}, measure, c.existing, start, nil)
		if got := outcome(plan); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if plan.record.Through != 9 || !plan.record.At.Equal(start) || (plan.record.Measure != nil) != (plan.record.Reason == "") {
			t.Errorf("%s: record %+v", name, plan.record)
		}
		if plan.issue != nil && !strings.Contains(plan.issue.Body, "Touches: a.go, b.go\n") {
			t.Errorf("%s: body\n%s", name, plan.issue.Body)
		}
	}
}

func TestWhichStatesOfProposalsAreRecorded(t *testing.T) {
	t.Parallel()
	log := proposalLog{open: map[int]bool{1: true, 2: true, 3: false, 4: true, 5: true, 6: false}}
	issue := func(number int, reason string) events.ProposalIssue {
		return events.ProposalIssue{Number: number, Open: reason == "", StateReason: reason, ClosedAt: start}
	}
	var got []string
	for _, r := range log.changed(repo, []events.ProposalIssue{issue(1, ""), issue(2, "completed"), issue(3, ""), issue(4, "not_planned"),
		issue(6, "completed"), issue(7, ""), issue(8, "completed")}) {
		got = append(got, fmt.Sprintf("%s#%d open %t declined %t completed %t %t", r.Repo, r.Issue, *r.Open, r.Declined, r.Completed, r.ClosedAt.Equal(start)))
	}
	want := prefixed(repo, []string{
		"#2 open false declined false completed true true", "#3 open true declined false completed false false",
		"#4 open false declined true completed false false",
		// #5 is gone, #7 was not known.
		"#5 open false declined false completed false false", "#7 open true declined false completed false false",
	})
	if !slices.Equal(got, want) {
		t.Errorf("changes\n%q, want\n%q", got, want)
	}
	for name, c := range map[string]struct {
		known   map[int]bool
		observe bool
		ago     time.Duration
		want    bool
	}{
		"one is open":                    {map[int]bool{1: true, 2: false}, false, 5 * time.Minute, true},
		"read a moment ago":              {map[int]bool{1: true}, true, 5*time.Minute - time.Second, false},
		"all are closed":                 {map[int]bool{1: false}, false, time.Hour, false},
		"all are closed, the setting on": {map[int]bool{1: false}, true, time.Hour, true},
		"none was written":               {nil, true, time.Hour, false},
	} {
		if got := (proposalLog{open: c.known}).statesDue(c.observe, c.ago); got != c.want {
			t.Errorf("%s: read %t, want %t", name, got, c.want)
		}
	}
}

func TestAFailureOfTheTrackerWaitsTwiceAsLongEachTime(t *testing.T) {
	t.Parallel()
	var r retry
	for i := range 20 {
		was := r.wait
		r = r.next(start)
		if want := min(closeRetry<<i, closeRetryMax); i < 10 && r.wait != want || r.wait < was || r.wait > closeRetryMax || !r.at.Equal(start.Add(r.wait)) {
			t.Fatalf("wait %d: %+v after %s", i+1, r, was)
		}
	}
}

func TestTheReleaseOfAPointAndItsReport(t *testing.T) {
	t.Parallel()
	m := newMemoryProposals(t)
	m.settings.observe, m.settings.learn = nil, []string{repo}
	release := store.ItemRef{Repo: repo, Number: 5, Kind: store.KindRelease}
	m.items[release] = store.Item{Ref: release, FlowName: "release", State: m.json(flow.ReleaseState{Version: "v1.4.0", Commit: headA})}
	checked := func(cause, step string) {
		task := m.task(flow.KindReleaseCheck, cause)
		result := func(outcome protocol.Outcome, points string) {
			m.write(store.SourceDispatcher, store.EventJobResult, &task, map[string]any{"outcome": outcome, "result": json.RawMessage(`{"points":[` + points + `]}`)})
		}
		result(protocol.OutcomeSucceeded, `{"point":"Replaced by the next report","holds":false}`)
		result(protocol.OutcomeSucceeded, `{"point":"It is named","holds":true},{"point":"It `+cause+` downloads","holds":false,"saw":"HTTP 404"}`)
		result(protocol.OutcomeFailed, `{"point":"Of a failed session","holds":false}`)
		m.ends(task, step, struct{}{})
	}
	checked("release-check-5", flow.StepFailed)
	checked("by hand", flow.StepDone)
	checked("release-check-6", flow.StepDone) // is not there
	m.created(0)
	checked("release-check-5", flow.StepDone)
	got := m.created(1)[0]
	if got.Title != "[PBI] proposal: release v1.4.0, It release-check-5 downloads" {
		t.Errorf("title %q", got.Title)
	}
	for _, want := range []string{"Release 5 of the repository, version: `v1.4.0`, released commit: `" + headA + "`. Point 2 of the report", "Saw: HTTP 404"} {
		if !strings.Contains(got.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, got.Body)
		}
	}
	m.clock.Advance(time.Hour)
	m.created(1)
}

func TestTheFilesAnIssueNamedAtItsLastAcceptance(t *testing.T) {
	t.Parallel()
	accepted := func(paths ...string) store.Event {
		data, err := json.Marshal(events.Item{Paths: paths})
		if err != nil {
			t.Fatal(err)
		}
		return store.Event{Type: events.ItemAccepted, Payload: data}
	}
	got, err := acceptedPaths([]store.Event{accepted("old.go"), accepted("b/", "a.go", "no path", strings.Repeat("a", 201))}, nil, []store.Event{accepted("a.go", "c.go"), {Type: "typ"}})
	if err != nil || !slices.Equal(got, []string{"a.go", "b/", "c.go"}) {
		t.Errorf("%q, %v", got, err)
	}
	many := make([]string, 12)
	for i := range many {
		many[i] = fmt.Sprintf("f%02d.go", i)
	}
	if got, err = acceptedPaths([]store.Event{accepted(many...)}); err != nil || !slices.Equal(got, many[:10]) {
		t.Errorf("%q, %v", got, err)
	}
}

func TestADefectThatWasWithdrawnCountsNoMore(t *testing.T) {
	t.Parallel()
	m := newMemoryProposals(t)
	named := func(typ, repo string, issue, item int) {
		m.write(events.SourceGitHub, typ, nil, events.Defect{Repo: repo, Issue: issue, Item: item})
	}
	named(events.DefectReported, repo, 41, 7)
	named(events.DefectReported, strings.ToUpper(repo), 40, 7)
	named(events.DefectReported, repo, 42, 8)
	named(events.DefectWithdrawn, repo, 42, 8)
	named(events.DefectReported, repo, 43, 9)
	named(events.DefectWithdrawn, repo, 43, 9)
	named(events.DefectReported, repo, 43, 9)
	named(events.DefectReported, otherRepo, 44, 7)
	got, err := readDefects(t.Context(), m, repo)
	if err != nil || !slices.Equal(got, []defect{{40, 7}, {41, 7}, {43, 9}}) {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestWhichFiguresOfProposalsAreDue(t *testing.T) {
	t.Parallel()
	carried := measured{repo: repo, issue: 4, completed: true, closedAt: start,
		measure: &proposalMeasure{Figure: "conflicts_with_files_per_merged_item", Direction: "down", Files: []string{"a.go"}, Evidence: start.Add(-day)}}
	but := func(change func(*measured)) measured {
		m := carried
		change(&m)
		return m
	}
	installed := start.Add(time.Hour)
	starts := []versionStart{{1, start.Add(-time.Hour), "1"}, {2, start.Add(time.Minute), "1"}, {3, installed, "2"}, {4, start.Add(day), "3"}}
	for name, c := range map[string]struct {
		of     measured
		starts []versionStart
		now    time.Time
		want   bool
	}{
		"a week after the new version": {carried, starts, installed.Add(7 * day), true},
		"within the week":              {carried, starts, installed.Add(7*day - time.Second), false},
		"no new version":               {carried, starts[:2], installed.Add(30 * day), false},
		"open or declined":             {but(func(m *measured) { m.completed = false }), starts, installed.Add(7 * day), false},
		"without a figure":             {but(func(m *measured) { m.measure = nil }), starts, installed.Add(7 * day), false},
		"written already":              {but(func(m *measured) { m.done = true }), starts, installed.Add(7 * day), false},
	} {
		q, due := c.of.due(c.starts, c.now)
		if due != c.want {
			t.Errorf("%s: due %t, want %t", name, due, c.want)
		}
		if due && (!q.After.Equal(installed) || !q.Before.Equal(start.Add(-day+time.Microsecond)) || q.Span != 7*day || !slices.Equal(q.Files, []string{"a.go"})) {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

// The figure of a pattern of files is the conflicts with the file per merged
// item, whatever the session named.
func TestWhatTheFigureOfAProposalIsReadFor(t *testing.T) {
	t.Parallel()
	entry := func(figure, direction string) protocol.ReportEntry {
		return protocol.ReportEntry{Figure: figure, Direction: direction, Events: []int64{3}}
	}
	file, item := note(9, "a.go", start), note(7, "7", start)
	file.Files, item.Pattern = []string{"a.go"}, patternItem
	for name, c := range map[string]struct {
		of     pendingEntry
		want   *proposalMeasure
		events []int64
	}{
		"a known figure":      {pendingEntry{entry: entry("handovers_per_merged_item", " Down ")}, &proposalMeasure{Figure: "handovers_per_merged_item", Direction: "down"}, []int64{3}},
		"an unknown figure":   {pendingEntry{entry: entry("happiness", "up")}, nil, nil},
		"an unknown way":      {pendingEntry{entry: entry("handovers_per_merged_item", "sideways")}, nil, nil},
		"a rule":              {pendingEntry{rule: &AcceptedRule{}, entry: entry("handovers_per_merged_item", "down")}, nil, nil},
		"a finding":           {pendingEntry{finding: &reportFinding{}, entry: entry("handovers_per_merged_item", "down")}, nil, nil},
		"a pattern of a file": {pendingEntry{pattern: []patternNote{file}, entry: entry("happiness", "up")}, &proposalMeasure{Figure: "conflicts_with_files_per_merged_item", Direction: "down", Files: []string{"a.go"}}, []int64{8}},
		"another pattern":     {pendingEntry{pattern: []patternNote{item}, entry: entry("handovers_per_merged_item", "down")}, &proposalMeasure{Figure: "handovers_per_merged_item", Direction: "down"}, []int64{6}},
	} {
		if got, positions := measureOf(c.of); !reflect.DeepEqual(got, c.want) || !slices.Equal(positions, c.events) {
			t.Errorf("%s: %+v of %v, want %+v of %v", name, got, positions, c.want, c.events)
		}
	}
}
