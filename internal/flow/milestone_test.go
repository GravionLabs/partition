package flow

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestAMilestoneIsDone(t *testing.T) {
	done := func(n int) MilestoneIssue {
		return MilestoneIssue{Repo: "o/r", Number: n, Closed: true, Completed: true, Merges: []string{"m"}}
	}
	open := func(n int) MilestoneIssue { return MilestoneIssue{Repo: "o/r", Number: n} }
	feature := func(i MilestoneIssue, below ...MilestoneIssue) MilestoneIssue {
		i.Feature, i.Below = true, below
		return i
	}
	notPlanned := MilestoneIssue{Repo: "o/r", Number: 3, Closed: true, OpenPull: 9}
	pull := done(3)
	pull.OpenPull = 9
	handed := open(3)
	handed.HandedOver = true
	for name, c := range map[string]struct {
		issues []MilestoneIssue
		want   []Holding
		done   bool
	}{
		"a Feature, open itself, with closed issues below": {issues: []MilestoneIssue{feature(open(1), done(2))}, done: true},
		"a Feature with an open issue below":               {issues: []MilestoneIssue{feature(done(1), open(2))}, want: []Holding{{Repo: "o/r", Number: 2, Why: HoldsOpen}}},
		"an open issue two levels below":                   {issues: []MilestoneIssue{feature(open(1), feature(done(2), open(4)))}, want: []Holding{{Repo: "o/r", Number: 4, Why: HoldsOpen}}},
		"an open Feature with none below":                  {issues: []MilestoneIssue{feature(open(1))}, want: []Holding{{Repo: "o/r", Number: 1, Why: HoldsOpen}}},
		"a closed Feature with none below":                 {issues: []MilestoneIssue{feature(done(1))}, done: true},
		"an open issue below no Feature":                   {issues: []MilestoneIssue{feature(done(1)), open(5)}, want: []Holding{{Repo: "o/r", Number: 5, Why: HoldsOpen}}},
		"closed as not planned or duplicate":               {issues: []MilestoneIssue{feature(done(1), notPlanned)}, done: true},
		"a closed issue with an open pull request":         {issues: []MilestoneIssue{feature(done(1), pull)}, want: []Holding{{Repo: "o/r", Number: 3, Why: HoldsPull, Pull: 9}}},
		"an issue handed over":                             {issues: []MilestoneIssue{feature(done(1), handed)}, want: []Holding{{Repo: "o/r", Number: 3, Why: HoldsHandover}}},
		"no Feature":                                       {issues: []MilestoneIssue{done(1)}},
		"an issue that is below a Feature and of its own":  {issues: []MilestoneIssue{feature(open(1), open(2)), open(2)}, want: []Holding{{Repo: "o/r", Number: 2, Why: HoldsOpen}}},
	} {
		m := Milestone{Number: 1, Issues: c.issues}
		want := c.want
		if want == nil {
			want = []Holding{}
		}
		if got := m.Holding(); !reflect.DeepEqual(got, want) || m.Done() != c.done {
			t.Errorf("%s: holding %+v, done %v", name, got, m.Done())
		}
		m.Error = "HTTP 502"
		if m.Done() {
			t.Errorf("%s: done though it was not read in full", name)
		}
	}
}

func TestTheMergesOfAMilestone(t *testing.T) {
	m := Milestone{Issues: []MilestoneIssue{{Repo: "o/r", Feature: true, Below: []MilestoneIssue{
		{Repo: "O/R", Closed: true, Completed: true, Merges: []string{"a", "b"}},
		{Repo: "o/other", Closed: true, Completed: true, Merges: []string{"c"}},
		{Repo: "o/r", Closed: true, Merges: []string{"d"}},
		{Repo: "o/r", Merges: []string{"a"}},
	}}}}
	if got := m.Merges("o/r"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("%v", got)
	}
}

func TestAMergeIntoAnotherBranchHolds(t *testing.T) {
	i := MilestoneIssue{Repo: "o/r", Number: 2, Closed: true, Completed: true, Elsewhere: 10}
	want := []Holding{{Repo: "o/r", Number: 2, Why: HoldsElsewhere, Pull: 10}}
	if got := IssueHolding(i); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	i.Completed = false
	if got := IssueHolding(i); len(got) != 0 {
		t.Errorf("closed as not planned: %+v", got)
	}
}

func TestANewCommitOfAReleaseForgetsWhatTheLastLacked(t *testing.T) {
	state, err := json.Marshal(ReleaseState{Left: []string{"#8"}})
	if err != nil {
		t.Fatal(err)
	}
	read, err := json.Marshal(BaseRead{Commits: []ReleaseCommit{{Commit: "abc", Checks: "success"}}})
	if err != nil {
		t.Fatal(err)
	}
	policy := Policy{User: "u", Release: &ReleaseSettings{CandidateWorkflow: "c.yml"}}
	d := Release{}.Decide(Item{Repo: "o/r", Number: 1, Step: StepChoosing, State: state},
		Event{Source: "dispatcher", Type: EventBaseRead, Payload: read}, policy)
	var st ReleaseState
	if err := json.Unmarshal(d.State, &st); err != nil || st.Commit != "abc" || len(st.Left) != 0 {
		t.Errorf("%+v, %v", st, err)
	}
}
