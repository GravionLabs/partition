// The test of a release candidate (ADR 0008): a task of KindCandidate tries it,
// and the release checks the report against what the session was given.

package flow

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// MaxTestTries is the number of failed tests in a row after which a release
// asks a person.
const MaxTestTries = 2

// maxSummary bounds, in characters, the summary of a test.
const maxSummary = 2000

// GivenItem is an item of a release with the acceptance criteria its test is
// given; the report counts them from 1.
type GivenItem struct {
	Item     int      `json:"item"`
	Criteria []string `json:"criteria"`
}

// FaultIssue is an issue about a fault of a release. SetAside says that a
// person closed it without a merge; opening it again ends that.
type FaultIssue struct {
	Issue     int    `json:"issue"`
	Title     string `json:"title,omitempty"`
	Item      int    `json:"item,omitempty"`
	Criterion int    `json:"criterion,omitempty"`
	SetAside  bool   `json:"set_aside,omitempty"`
	Open      bool   `json:"open,omitempty"`
	// Candidate is the number of the last candidate that had the fault or
	// waits for it, Merges the merges of the issue that stood when it was last
	// reported.
	Candidate int `json:"candidate,omitempty"`
	Merges    int `json:"merges,omitempty"`
}

// TestStarted is the answer to ActionStartTest.
type TestStarted struct {
	Request int64 `json:"request"`
	// Attempt is that of the cause of the task.
	Attempt int `json:"attempt"`
	Task    int `json:"task,omitempty"`
	// Error says why no task was started.
	Error string `json:"error,omitempty"`
}

// TestEnded is the payload of EventTestEnded.
type TestEnded struct {
	Attempt int `json:"attempt"`
	Task    int `json:"task"`
	// Step is the final step of the task, Reason why it is not done.
	Step   string `json:"step"`
	Reason string `json:"reason,omitempty"`
	// Given is what the session was given, Report what it returned.
	Given  []GivenItem                     `json:"given,omitempty"`
	Report *protocol.CandidateReportResult `json:"report,omitempty"`
}

// test asks for a task that tries the candidate. after says why the last one
// did not count.
func (r Release) test(item Item, ev Event, st ReleaseState, after string) Decision {
	st.Attempt++
	st.Tries++
	st.Task = 0
	st.Waiting = "the test of the candidate"
	if after != "" {
		st.Waiting += ", started once more: " + after
	}
	return r.to(item, ev, st, StepTesting, "", r.startTest(item, st))
}

func (Release) startTest(item Item, st ReleaseState) Action {
	return Action{Kind: ActionStartTest, Head: st.Commit,
		Name: fmt.Sprintf("release-%d/%d/%d", item.Number, st.Earlier+1, st.Attempt)}
}

// testing follows the task of a test.
func (r Release) testing(item Item, ev Event, policy Policy, st ReleaseState) Decision {
	stay := Decision{Step: item.Step}
	switch ev.Type {
	case EventTimerFired:
		var timer Timer
		if err := json.Unmarshal(ev.Payload, &timer); err != nil || timer.Name != TimerTest || st.Task != 0 {
			return stay
		}
		st.Waiting = "the test of the candidate"
		return r.to(item, ev, st, StepTesting, "", r.startTest(item, st))
	case EventTestStarted:
		var started TestStarted
		if err := json.Unmarshal(ev.Payload, &started); err != nil || started.Attempt != st.Attempt || st.Task != 0 {
			return stay
		}
		if started.Task == 0 {
			st.Waiting = "a start of the test that works; the last one failed: " + started.Error
			return r.to(item, ev, st, StepTesting, "", Action{Kind: ActionTimer, Name: TimerTest, At: ev.Time.Add(ReleaseStartWait).UTC()})
		}
		st.Task = started.Task
		st.Waiting = "the test of the candidate by " + item.Repo + "#task-" + strconv.Itoa(st.Task)
		return r.to(item, ev, st, StepTesting, "")
	case EventTestEnded:
		var ended TestEnded
		if err := json.Unmarshal(ev.Payload, &ended); err != nil || ended.Attempt != st.Attempt {
			return stay
		}
		why := ended.Reason
		if ended.Step == StepDone {
			why = refusedReport(st.Commit, ended)
		}
		if why != "" || ended.Step != StepDone {
			return r.testFailed(item, ev, st, cut(why, maxSummary))
		}
		st.Task, st.Tries = 0, 0
		report := complete(ended)
		st.Report, st.Summary = &report, summarize(report)
		if len(report.Faults) > 0 {
			return r.writeFaults(item, ev, st)
		}
		return r.pass(item, ev, st)
	}
	return stay
}

// testFailed starts a failed test once more; the second failure asks a person.
func (r Release) testFailed(item Item, ev Event, st ReleaseState, why string) Decision {
	if why == "" {
		why = "the task did not end as done"
	}
	if st.Tries < MaxTestTries {
		return r.test(item, ev, st, why)
	}
	st.Task = 0
	st.Waiting = fmt.Sprintf("a person: the test failed %d times, the last one: %s; test again with partition release continue %s "+
		"or end the release with partition release stop %s", st.Tries, why, item.Repo, item.Repo)
	return r.to(item, ev, st, StepAsking, why)
}

// late takes back the task of a test whose start was recorded after its
// release was stopped.
func (Release) late(item Item, ev Event) Decision {
	d := Decision{Step: item.Step}
	var started TestStarted
	if item.Step == StepStopped && ev.Type == EventTestStarted && json.Unmarshal(ev.Payload, &started) == nil && started.Task > 0 {
		d.Actions = []Action{{Kind: ActionDropTest, Task: started.Task}}
	}
	return d
}

// refusedReport says why the report of a test is refused, empty when it is
// not. Its shape was checked when the result came in.
func refusedReport(commit string, ended TestEnded) string {
	report := ended.Report
	if report == nil {
		return "the session gave no report"
	}
	if !strings.EqualFold(report.Commit, commit) {
		return "the report is of the commit " + short(report.Commit) + ", not of the candidate"
	}
	known := func(number, criterion int) string {
		i := slices.IndexFunc(ended.Given, func(g GivenItem) bool { return g.Item == number })
		switch {
		case i < 0:
			return fmt.Sprintf("the report names the item #%d, which the release does not have", number)
		case criterion > len(ended.Given[i].Criteria):
			return fmt.Sprintf("the report names the criterion %d of #%d, which it does not have", criterion, number)
		}
		return ""
	}
	seen := map[[2]int]bool{}
	items := map[int]bool{}
	fails := false
	for _, it := range report.Items {
		if why := known(it.Item, 0); why != "" {
			return why
		}
		if items[it.Item] {
			return fmt.Sprintf("the report has #%d twice", it.Item)
		}
		items[it.Item] = true
		for _, c := range it.Criteria {
			if why := known(it.Item, c.Criterion); why != "" {
				return why
			}
			if seen[[2]int{it.Item, c.Criterion}] {
				return fmt.Sprintf("the report has the criterion %d of #%d twice", c.Criterion, it.Item)
			}
			seen[[2]int{it.Item, c.Criterion}] = true
			fails = fails || c.Result == protocol.CriterionFails
		}
	}
	for _, f := range report.Faults {
		if f.Item == 0 && f.Criterion != 0 {
			return "the report names a criterion of a fault without its item"
		}
		if f.Item != 0 {
			if why := known(f.Item, f.Criterion); why != "" {
				return why
			}
		}
	}
	if fails && len(report.Faults) == 0 {
		return "the report says that a criterion fails and has no fault"
	}
	return ""
}

// complete returns the report with every item and criterion that was given:
// one that is missing is untried.
func complete(ended TestEnded) protocol.CandidateReportResult {
	out := protocol.CandidateReportResult{Commit: ended.Report.Commit, Items: []protocol.CandidateItem{}, Faults: ended.Report.Faults}
	found := map[[2]int]protocol.CandidateCriterion{}
	for _, it := range ended.Report.Items {
		for _, c := range it.Criteria {
			found[[2]int{it.Item, c.Criterion}] = c
		}
	}
	for _, g := range ended.Given {
		it := protocol.CandidateItem{Item: g.Item, Criteria: []protocol.CandidateCriterion{}}
		for n := 1; n <= len(g.Criteria); n++ {
			c, ok := found[[2]int{g.Item, n}]
			if !ok {
				c = protocol.CandidateCriterion{Criterion: n, Result: protocol.CriterionUntried, Done: "not in the report"}
			}
			it.Criteria = append(it.Criteria, c)
		}
		out.Items = append(out.Items, it)
	}
	return out
}

// summarize says what a test tried: the counts, and every criterion that was
// not tried or fails.
func summarize(report protocol.CandidateReportResult) string {
	count := map[string]int{}
	named := map[string][]string{}
	for _, it := range report.Items {
		numbers := map[string][]string{}
		for _, c := range it.Criteria {
			count[c.Result]++
			numbers[c.Result] = append(numbers[c.Result], strconv.Itoa(c.Criterion))
		}
		for result, list := range numbers {
			named[result] = append(named[result], fmt.Sprintf("#%d (%s)", it.Item, strings.Join(list, ", ")))
		}
	}
	out := fmt.Sprintf("Criteria: %d work, %d fail, %d untried. Faults: %d.",
		count[protocol.CriterionWorks], count[protocol.CriterionFails], count[protocol.CriterionUntried], len(report.Faults))
	if list := named[protocol.CriterionUntried]; len(list) > 0 {
		out += " Not tried: " + strings.Join(list, ", ") + "."
	}
	if list := named[protocol.CriterionFails]; len(list) > 0 {
		out += " Failing: " + strings.Join(list, ", ") + "."
	}
	return cut(out, maxSummary)
}
