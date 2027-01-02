package github

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

func workflowRunsPath(head string) string {
	return "/actions/runs?exclude_pull_requests=true&head_sha=" + head + "&per_page=100"
}

// runOf is one run of a workflow for a commit, with one check unless it has none.
type runOf struct {
	workflow, number int
	event            string
	// state is the status, or the conclusion of one that ended.
	state string
	check string
}

// commitOf is what GitHub has for a commit: the runs, their suites numbered from
// 1, the state of a check of another app and that of a commit status.
type commitOf struct {
	runs          []runOf
	other, status string
	// idle is the app of a queued suite without check runs, 0 for none.
	idle int
}

func endedAs(state string) (status string, conclusion any) {
	if slices.Contains([]string{"queued", "pending", "in_progress"}, state) {
		return state, nil
	}
	return "completed", state
}

func upper(v any) any {
	if s, ok := v.(string); ok {
		return strings.ToUpper(s)
	}
	return v
}

// serve makes the fake answer REST and GraphQL with the commit, as the head of
// pull request 9 and of the base.
func (c commitOf) serve(f *fake) {
	restSuites, restChecks, restRuns := []m{}, []m{}, []m{}
	nodes, suiteNodes, statuses := []m{}, []m{}, []m{}
	counted := []m{}
	check := func(suite, app int, name, state string) {
		status, conclusion := endedAs(state)
		restChecks = append(restChecks, m{"name": name, "status": status, "conclusion": conclusion,
			"html_url": "https://github.com/run/" + name, "check_suite": m{"id": suite}, "app": m{"id": app}, "id": suite})
		nodes = append(nodes, m{"__typename": "CheckRun", "name": name, "status": upper(status), "conclusion": upper(conclusion),
			"checkSuite": m{"databaseId": suite}})
		counted = append(counted, m{"state": strings.ToUpper(state), "count": 1})
	}
	suite := func(id, app int, state string, checks int) {
		status, conclusion := endedAs(state)
		restSuites = append(restSuites, m{"id": id, "app": m{"id": app}, "status": status, "conclusion": conclusion,
			"latest_check_runs_count": checks})
	}
	for i, r := range c.runs {
		id, checks := i+1, 0
		if r.check != "" {
			checks = 1
			check(id, actionsApp, r.check, r.state)
		}
		suite(id, actionsApp, r.state, checks)
		status, conclusion := endedAs(r.state)
		restRuns = append(restRuns, m{"check_suite_id": id, "workflow_id": r.workflow, "event": r.event, "run_number": r.number,
			"name": "Workflow", "html_url": "https://github.com/workflow", "status": status, "conclusion": conclusion})
		suiteNodes = append(suiteNodes, m{"databaseId": id, "status": upper(status), "conclusion": upper(conclusion),
			"workflowRun": m{"event": r.event, "runNumber": r.number, "workflow": m{"databaseId": r.workflow, "name": "Workflow"}}})
	}
	if c.other != "" {
		suite(100, 999, c.other, 1)
		check(100, 999, "external", c.other)
	}
	if c.idle != 0 {
		suite(101, c.idle, "queued", 0)
	}
	countedStatuses := []m{}
	if c.status != "" {
		statuses = append(statuses, m{"context": "ci", "state": c.status})
		nodes = append(nodes, m{"__typename": "StatusContext", "context": "ci", "state": strings.ToUpper(c.status)})
		countedStatuses = append(countedStatuses, m{"state": strings.ToUpper(c.status), "count": 1})
	}
	f.set("/git/ref/heads/"+branch, m{"object": m{"sha": sha1}})
	f.set("/pulls/9", pullJSON(9, "open", sha1))
	f.set(suitesPath, m{"check_suites": restSuites})
	f.set(runsPath, m{"check_runs": restChecks})
	f.set("/commits/"+sha1+"/status?per_page=100", m{"statuses": statuses})
	f.set(workflowRunsPath(sha1), m{"workflow_runs": restRuns})
	commit := m{"oid": sha1, "checkSuites": m{"nodes": suiteNodes}, "statusCheckRollup": m{"state": "FAILURE",
		"contexts": m{"checkRunCountsByState": counted, "statusContextCountsByState": countedStatuses, "nodes": nodes}}}
	data, err := json.Marshal(m{"data": m{"repository": m{
		"pullRequest": m{"state": "OPEN", "headRefOid": sha1, "mergeable": "MERGEABLE", "baseRefName": branch,
			"baseRef": m{"target": commit}, "commits": m{"nodes": []m{{"commit": commit}}}},
		// The same commit for ReleaseCommits.
		"head":             m{"target": m{"oid": sha1}},
		"defaultBranchRef": m{"compare": m{"commits": m{"nodes": []m{commit}}}},
	}}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.graphql = string(data)
}

// The source, the merge with its gate, the base as the reader and as the merge
// see it and a release judge the runs of one commit alike.
func TestOfTheRunsOfAWorkflowOnlyTheNewestCounts(t *testing.T) {
	const success, failure = events.ConclusionSuccess, events.ConclusionFailure
	const pr = "pull_request"
	ci := runOf{workflow: 1, number: 5, event: pr, state: "success", check: "ci"}
	cases := map[string]struct {
		commit commitOf
		// event is that of the source, head the merge, base the base.
		event, head, base string
		failed            []string
	}{
		// GravionLabs/cartouche#756, pull request 760.
		"an old red run and a newer green one": {
			commitOf{runs: []runOf{ci, {2, 1027, pr, "failure", "pr-checks / PR checks"}, {2, 1028, pr, "success", "pr-checks / PR checks"}}},
			success, success, success, nil},
		"the newest is listed first": {
			commitOf{runs: []runOf{{2, 1028, pr, "success", "title"}, {2, 1027, pr, "failure", "title"}, {2, 1026, pr, "cancelled", "title"}}},
			success, success, success, nil},
		"an older green run and a newer red one": {
			commitOf{runs: []runOf{ci, {2, 7, pr, "success", "title"}, {2, 8, pr, "failure", "title"}}},
			failure, failure, failure, []string{"title"}},
		"a newer run still runs after a green one": {
			commitOf{runs: []runOf{ci, {2, 7, pr, "success", "title"}, {2, 8, pr, "in_progress", "title"}}}, "", "", "", nil},
		"a newer run still runs after a red one": {
			commitOf{runs: []runOf{ci, {2, 7, pr, "failure", "title"}, {2, 8, pr, "in_progress", "title"}}}, "", "", "", nil},
		"a newer run waits and has no check yet": {
			commitOf{runs: []runOf{ci, {2, 7, pr, "success", "title"}, {2, 8, pr, "pending", ""}}}, "", "", "", nil},
		"a newer run failed before it had a check": {
			commitOf{runs: []runOf{ci, {2, 7, pr, "success", "title"}, {2, 8, pr, "startup_failure", ""}}},
			failure, failure, failure, []string{"Workflow"}},
		"a newer run was cancelled": {
			commitOf{runs: []runOf{ci, {2, 7, pr, "success", "title"}, {2, 8, pr, "cancelled", "title"}}}, failure, failure, "", nil},
		"an older run still runs": {
			commitOf{runs: []runOf{ci, {2, 7, pr, "in_progress", "title"}, {2, 8, pr, "success", "title"}}}, success, success, success, nil},
		"two workflows with a job of the same name": {
			commitOf{runs: []runOf{{1, 7, pr, "failure", "test"}, {2, 8, pr, "success", "test"}}}, failure, failure, failure, []string{"test"}},
		"two events of one workflow": {
			commitOf{runs: []runOf{{1, 7, "push", "failure", "test"}, {1, 8, pr, "success", "test"}}}, failure, failure, failure, []string{"test"}},
		"a check of another app is red": {
			commitOf{runs: []runOf{{2, 7, pr, "failure", "title"}, {2, 8, pr, "success", "title"}}, other: "failure"},
			failure, failure, failure, []string{"external"}},
		"a check of another app still runs": {
			commitOf{runs: []runOf{{2, 7, pr, "failure", "title"}, {2, 8, pr, "success", "title"}}, other: "in_progress"}, "", "", "", nil},
		// A commit status is no check suite, so the source does not see it.
		"a commit status is red": {
			commitOf{runs: []runOf{{2, 7, pr, "failure", "title"}, {2, 8, pr, "success", "title"}}, status: "error"},
			success, failure, failure, []string{"ci"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			c.commit.serve(f)
			s, log := newSource(t, f)
			checksDone(t, s)
			if c.event == "" {
				equal(t, log.keys())
			} else {
				equal(t, log.keys(), opened9, "checks.completed "+repo+"#9/checks/"+sha1+"/"+c.event)
			}
			names := func(checks []events.FailedCheck) []string {
				var out []string
				for _, check := range checks {
					out = append(out, check.Name)
				}
				return out
			}
			if c.event == failure {
				if got := names(payload[events.Checks](t, log, events.ChecksCompleted)[0].Failed); !slices.Equal(got, c.failed) {
					t.Errorf("the event names %q, want %q", got, c.failed)
				}
			}

			facts, err := pullsOf(s.client).PullFacts(context.Background(), repo, 9)
			if err != nil {
				t.Fatal(err)
			}
			if facts.Checks != c.head || !slices.Equal(facts.FailedChecks, c.failed) {
				t.Errorf("the merge reads %q %q, want %q %q", facts.Checks, facts.FailedChecks, c.head, c.failed)
			}
			if facts.BaseChecks != c.base || !slices.Equal(facts.BaseFailedChecks, c.failed) {
				t.Errorf("the merge reads the base %q %q, want %q %q", facts.BaseChecks, facts.BaseFailedChecks, c.base, c.failed)
			}
			green, _, err := flow.CheckGates([]string{flow.GateChecksGreen}, flow.Facts{Head: sha1, Checks: facts.Checks, Approved: sha1})
			if err != nil || green != (c.head == success) {
				t.Errorf("the gate lets it pass: %v, %v", green, err)
			}

			base, err := checksOf(s.client).readBase(context.Background(), repo, branch)
			if err != nil {
				t.Fatal(err)
			}
			if got := baseConclusion(base.states); got != c.base || !slices.Equal(names(base.failed), c.failed) {
				t.Errorf("the reader reads the base %q %q, want %q %q", got, names(base.failed), c.base, c.failed)
			}
			commits, err := NewReleases(checksOf(s.client)).ReleaseCommits(context.Background(), repo, branch, "")
			if err != nil || len(commits) != 1 || commits[0].Checks != c.base {
				t.Errorf("a release reads %+v, %v; want %q", commits, err, c.base)
			}
		})
	}
}

// Of more suites than one query returns the newest run may be among the others.
func TestEveryRunCountsWhenNotAllAreKnown(t *testing.T) {
	f := newFake(t)
	commitOf{runs: []runOf{{2, 7, "push", "failure", "title"}, {2, 8, "push", "success", "title"}}}.serve(f)
	f.graphql = strings.ReplaceAll(f.graphql, `"checkSuites":{`, `"checkSuites":{"pageInfo":{"hasNextPage":true},`)
	facts, err := pullsOf(newAppClient(t, f)).PullFacts(context.Background(), repo, 9)
	if err != nil || facts.Checks != events.ConclusionFailure || facts.BaseChecks != events.ConclusionFailure {
		t.Errorf("PullFacts = %+v, %v", facts, err)
	}
}

// A run that began between the two reads replaces the red one already, but nobody
// knows yet how it ends.
func TestARunNewerThanTheSuitesIsWaitedFor(t *testing.T) {
	f := newFake(t)
	runs := []runOf{{1, 5, "pull_request", "success", "ci"}, {2, 7, "pull_request", "failure", "title"}}
	commitOf{runs: append(slices.Clone(runs), runOf{2, 8, "pull_request", "queued", ""})}.serve(f)
	later := f.bodies["/repos/"+repo+workflowRunsPath(sha1)]
	commitOf{runs: runs}.serve(f)
	f.bodies["/repos/"+repo+workflowRunsPath(sha1)] = later
	s, log := newSource(t, f)
	checksDone(t, s)
	equal(t, log.keys())
}

// The runs are read only when they can change the answer, and a failed read of
// them tells nothing instead of a red or green head.
func TestTheRunsAreReadOnlyWhenTheyMatter(t *testing.T) {
	const pr = "pull_request"
	for name, c := range map[string]struct {
		runs  []runOf
		reads int
	}{
		"every run passed": {[]runOf{{1, 5, pr, "success", "ci"}, {2, 7, pr, "success", "title"}, {2, 8, pr, "skipped", "title"}}, 0},
		"one red run":      {[]runOf{{1, 5, pr, "failure", "ci"}}, 0},
		"one of two red":   {[]runOf{{2, 7, pr, "failure", "title"}, {2, 8, pr, "success", "title"}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			commitOf{runs: c.runs}.serve(f)
			s, _ := newSource(t, f)
			checksDone(t, s)
			if n := f.count("GET /repos/" + repo + "/actions/runs"); n != c.reads {
				t.Errorf("the runs were read %d times, want %d", n, c.reads)
			}
		})
	}

	f := newFake(t)
	commitOf{runs: []runOf{{2, 7, pr, "failure", "title"}, {2, 8, pr, "success", "title"}}}.serve(f)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/actions/runs") {
			return false
		}
		w.WriteHeader(http.StatusInternalServerError)
		return true
	}
	s, log := newSource(t, f)
	if err := s.observeChecks(context.Background(), ViaReader, repo, 9, sha1); err == nil {
		t.Error("a failed read of the runs is no error")
	}
	equal(t, log.keys())
}

// A job of an old run that GitHub did not start is not why the newest is red.
func TestNotStartedChecksLeavesOutAReplacedRun(t *testing.T) {
	f := newFake(t)
	commitOf{runs: []runOf{{2, 7, "push", "failure", "test"}, {2, 8, "push", "failure", "test"}}}.serve(f)
	// The jobs have the ids of the suites here.
	f.set("/actions/jobs/1", m{"conclusion": "failure", "runner_name": "", "steps": []m{}})
	f.set("/actions/jobs/2", m{"conclusion": "failure", "runner_name": "r", "steps": []m{{"name": "a"}}})
	if got, err := checksOf(newAppClient(t, f)).NotStartedChecks(context.Background(), repo, sha1); err != nil || len(got) != 0 {
		t.Errorf("NotStartedChecks = %+v, %v", got, err)
	}
}

// A run of GitHub Actions that waits, such as for its concurrency group, has no
// check runs yet: the head is not done before the run has ended.
func TestARunWithoutJobsIsWaitedFor(t *testing.T) {
	const pr = "pull_request"
	ci := runOf{workflow: 1, number: 5, event: pr, state: "success", check: "ci"}
	for _, conclusion := range []string{events.ConclusionSuccess, events.ConclusionFailure} {
		t.Run(conclusion, func(t *testing.T) {
			f := newFake(t)
			s, log := newSource(t, f)
			observe := func(second runOf) {
				t.Helper()
				commitOf{runs: []runOf{ci, second}}.serve(f)
				if err := s.observeChecks(context.Background(), ViaReader, repo, 9, sha1); err != nil {
					t.Fatal(err)
				}
			}
			observe(runOf{2, 7, pr, "queued", ""})
			equal(t, log.keys())
			ended := runOf{2, 7, pr, conclusion, "title"}
			observe(ended)
			observe(ended)
			equal(t, log.keys(), opened9, "checks.completed "+repo+"#9/checks/"+sha1+"/"+conclusion)
		})
	}
}

// What has no check runs and is not waited for holds the event back no longer.
func TestSuitesWithoutCheckRunsThatAreNotWaitedFor(t *testing.T) {
	const pr = "pull_request"
	ci := runOf{workflow: 1, number: 5, event: pr, state: "success", check: "ci"}
	for name, c := range map[string]struct {
		runs []runOf
		// app is that of a queued suite without check runs beside the runs.
		app int
	}{
		"a suite of another app":   {[]runOf{ci}, 999},
		"a replaced run":           {[]runOf{ci, {2, 7, pr, "queued", ""}, {2, 8, pr, "success", "title"}}, 0},
		"a run skipped as a whole": {[]runOf{ci, {2, 7, pr, "skipped", ""}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			commitOf{runs: c.runs, idle: c.app}.serve(f)
			s, log := newSource(t, f)
			checksDone(t, s)
			equal(t, log.keys(), opened9, "checks.completed "+repo+"#9/checks/"+sha1+"/success")
		})
	}
}
