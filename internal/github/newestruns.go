package github

// Which run of a workflow counts. A workflow of GitHub Actions can run more than
// once for one commit, for example on opened and again on edited, and each run
// has a check suite of its own. Of the runs of one workflow with the same event
// only the newest counts, for the source, the merge and the base alike.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// suiteRun is one run of a workflow for a commit, with its check suite. Status
// and conclusion are in the case of the API that gave them.
type suiteRun struct {
	// suite is the id of its check suite, workflow that of its workflow.
	suite, workflow int64
	event           string
	// number counts the runs of the workflow up. A repeated run keeps its own.
	number             int
	name, url          string
	status, conclusion string
}

// state is the conclusion of a run that has ended, else its status, as GraphQL
// writes them.
func (r suiteRun) state() string {
	if status := strings.ToUpper(r.status); status != "COMPLETED" {
		return status
	}
	return strings.ToUpper(r.conclusion)
}

// runOrder says which runs of a commit do not count.
type runOrder struct {
	// replaced are the check suites of the runs that a newer one replaced.
	replaced map[int64]bool
	// newest are the runs that replaced another one.
	newest []suiteRun
}

// orderRuns finds the newest run of each workflow and event. Two events are kept
// apart, such as push and pull_request: they can test different code. A run
// without a workflow replaces none and is not replaced, and neither does one that
// was skipped as a whole: it started for something else, such as another label.
func orderRuns(runs []suiteRun) runOrder {
	type kind struct {
		workflow int64
		event    string
	}
	last := map[kind]suiteRun{}
	order := runOrder{replaced: map[int64]bool{}}
	replacing := map[kind]bool{}
	for _, r := range runs {
		if r.workflow == 0 || r.suite == 0 || r.state() == "SKIPPED" {
			continue
		}
		k := kind{r.workflow, r.event}
		other, seen := last[k]
		if !seen {
			last[k] = r
			continue
		}
		if other.suite == r.suite {
			continue
		}
		if other.number > r.number {
			r, other = other, r
		}
		last[k], replacing[k] = r, true
		order.replaced[other.suite] = true
	}
	for _, r := range runs {
		k := kind{r.workflow, r.event}
		if replacing[k] && last[k].suite == r.suite {
			order.newest = append(order.newest, r)
			replacing[k] = false
		}
	}
	return order
}

// replaces reports whether the run of the check suite replaced an older one.
func (o runOrder) replaces(suite int64) bool {
	for _, r := range o.newest {
		if r.suite == suite {
			return true
		}
	}
	return false
}

// unchecked are the runs that replaced an older one, did not pass and have none
// of the checks, given by their suites: one that waits, or that ended before it
// had a job. The checks of the older run no longer count, so without these runs
// the commit would look as if the workflow had never run.
func (o runOrder) unchecked(suites map[int64]bool) []suiteRun {
	var out []suiteRun
	for _, r := range o.newest {
		if !suites[r.suite] && !passed[r.state()] {
			out = append(out, r)
		}
	}
	return out
}

// workflowRuns reads the runs of GitHub Actions for a commit with REST.
func (cs *Checks) workflowRuns(ctx context.Context, repo, sha string) ([]suiteRun, error) {
	var runs []suiteRun
	err := cs.client.pages(ctx, repo, "/actions/runs", "/actions/runs?exclude_pull_requests=true&head_sha="+sha+"&per_page=100",
		false, func(body []byte) error {
			var page struct {
				Runs []struct {
					Suite      int64  `json:"check_suite_id"`
					Workflow   int64  `json:"workflow_id"`
					Event      string `json:"event"`
					Number     int    `json:"run_number"`
					Name       string `json:"name"`
					URL        string `json:"html_url"`
					Status     string `json:"status"`
					Conclusion string `json:"conclusion"`
				} `json:"workflow_runs"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, r := range page.Runs {
				runs = append(runs, suiteRun{
					suite: r.Suite, workflow: r.Workflow, event: r.Event, number: r.Number,
					name: r.Name, url: r.URL, status: r.Status, conclusion: r.Conclusion,
				})
			}
			return nil
		})
	if err != nil {
		return nil, fmt.Errorf("the runs of the workflows: %w", err)
	}
	return runs, nil
}

// headSuites is what the check suites of a head say.
type headSuites struct {
	// ran says that a suite has ended, running that one has not.
	ran, running bool
	// conclusion is events.ConclusionFailure when one that has ended failed, else
	// events.ConclusionSuccess.
	conclusion string
	order      runOrder
}

// readSuites reads the check suites of a head. A suite without check runs says
// nothing, as GitHub creates one for every app that may write checks, but for
// that of a run that replaced an older one and that of a run of GitHub Actions
// that has not ended, which has none before its first job. The suites do not
// name their workflow, so the runs are read too when more than one is of GitHub
// Actions and one of these has not passed: else no order changes the answer.
func (cs *Checks) readSuites(ctx context.Context, repo, head string) (headSuites, error) {
	type suite struct {
		ID         int64  `json:"id"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Runs       int    `json:"latest_check_runs_count"`
		App        struct {
			ID int64 `json:"id"`
		} `json:"app"`
	}
	out := headSuites{conclusion: events.ConclusionSuccess}
	var suites []suite
	err := cs.client.pages(ctx, repo, "/commits/{sha}/check-suites", "/commits/"+head+"/check-suites?per_page=100",
		false, func(body []byte) error {
			var page struct {
				Suites []suite `json:"check_suites"`
			}
			err := json.Unmarshal(body, &page)
			suites = append(suites, page.Suites...)
			return err
		})
	if err != nil {
		return out, err
	}
	actions, open := 0, false
	for _, su := range suites {
		if su.App.ID == actionsApp {
			actions++
			open = open || su.Status != "completed" || !passing[su.Conclusion]
		}
	}
	if actions > 1 && open {
		runs, err := cs.workflowRuns(ctx, repo, head)
		if err != nil {
			return out, err
		}
		out.order = orderRuns(runs)
	}
	known := map[int64]bool{}
	for _, su := range suites {
		known[su.ID] = true
		// A run that was canceled before it had a job says nothing.
		state := suiteRun{status: su.Status, conclusion: su.Conclusion}.unfinished()
		waits := su.App.ID == actionsApp && state != "" && state != "CANCELLED"
		switch {
		case out.order.replaced[su.ID] || (su.Runs == 0 && !waits && !out.order.replaces(su.ID)):
		case su.Status != "completed":
			out.running = true
		default:
			out.ran = true
			if !passing[su.Conclusion] {
				out.conclusion = events.ConclusionFailure
			}
		}
	}
	// A run that began after the suites were read replaces an older one already;
	// how it ends is for the next read.
	for _, r := range out.order.newest {
		out.running = out.running || !known[r.suite]
	}
	return out, nil
}

// actionsApp is the id of the app of GitHub Actions. The suites of other apps say
// nothing about a base: GitHub makes one for every app that may write checks, and
// one without check runs stays queued.
const actionsApp = 15368

// unfinished is the state of a run that was not carried out to its end, empty for
// any other. A run that waits for its concurrency group, or was dropped from it, has
// no check runs: without this a commit whose other checks passed would be green.
func (r suiteRun) unfinished() string {
	if state := r.state(); !strings.EqualFold(r.status, "COMPLETED") || state == "CANCELLED" {
		return state
	}
	return ""
}

// suitesQuery reads the suites of actionsApp, each that of one run of a workflow.
const suitesQuery = `checkSuites(first:100,filterBy:{appId:15368}){pageInfo{hasNextPage} nodes{databaseId status conclusion workflowRun{event runNumber url workflow{databaseId name}}}}`

// actionsSuites are the check suites of a commit in GraphQL, with suitesQuery.
type actionsSuites struct {
	PageInfo pageInfo `json:"pageInfo"`
	Nodes    []struct {
		ID         int64  `json:"databaseId"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Run        *struct {
			Event    string `json:"event"`
			Number   int    `json:"runNumber"`
			URL      string `json:"url"`
			Workflow struct {
				ID   int64  `json:"databaseId"`
				Name string `json:"name"`
			} `json:"workflow"`
		} `json:"workflowRun"`
	} `json:"nodes"`
}

func (s actionsSuites) runs() []suiteRun {
	var out []suiteRun
	for _, n := range s.Nodes {
		r := suiteRun{suite: n.ID, status: n.Status, conclusion: n.Conclusion}
		if n.Run != nil {
			r.workflow, r.name = n.Run.Workflow.ID, n.Run.Workflow.Name
			r.event, r.number, r.url = n.Run.Event, n.Run.Number, n.Run.URL
		}
		out = append(out, r)
	}
	return out
}

// order is orderRuns of the suites. When there are more than one query returns,
// the newest run may be among the others, so every run counts.
func (s actionsSuites) order() runOrder {
	if s.PageInfo.HasNextPage {
		return runOrder{}
	}
	return orderRuns(s.runs())
}

// rollupContexts are the checks of a commit in GraphQL, with contextsQuery.
type rollupContexts struct {
	// Runs and Statuses count all checks, Nodes are the first 100.
	Runs     []stateCount  `json:"checkRunCountsByState"`
	Statuses []stateCount  `json:"statusContextCountsByState"`
	PageInfo pageInfo      `json:"pageInfo"`
	Nodes    []contextNode `json:"nodes"`
}

// contextsQuery reads the checks of a commit: their counts, the suite of each to
// leave out those of a replaced run, and the name to find stepCheck.
const contextsQuery = `contexts(first:100){checkRunCountsByState{state count} statusContextCountsByState{state count} nodes{__typename ... on CheckRun{name status conclusion checkSuite{databaseId}}}}`

// newestChecks returns the checks among the nodes that count, with a check in the
// name of the workflow for each run that is unchecked.
func newestChecks(nodes []contextNode, order runOrder) []Check {
	var checks []Check
	suites := map[int64]bool{}
	for _, n := range nodes {
		suites[n.Suite.ID] = true
		if !order.replaced[n.Suite.ID] {
			checks = append(checks, n.check())
		}
	}
	for _, r := range order.unchecked(suites) {
		checks = append(checks, Check{Name: r.name, Status: strings.ToUpper(r.status), Conclusion: strings.ToUpper(r.conclusion)})
	}
	return checks
}

// states counts the checks of a commit that count by their state, with the
// unfinished runs and stepState for a stepCheck. Beyond the first 100 checks a
// check of a replaced run is not found and so still counts, and no stepCheck is
// found.
func (c rollupContexts) states(suites actionsSuites) map[string]int {
	states := map[string]int{}
	for _, list := range [][]stateCount{c.Runs, c.Statuses} {
		for _, n := range list {
			states[n.State] += n.Count
		}
	}
	order := suites.order()
	checked := map[int64]bool{}
	for _, n := range c.Nodes {
		checked[n.Suite.ID] = true
		if !order.replaced[n.Suite.ID] {
			if saysStep(n.Name, n.Conclusion) {
				states[stepState]++
			}
			continue
		}
		state := n.Conclusion
		if n.Status != "COMPLETED" {
			state = n.Status
		}
		if states[state] > 0 {
			states[state]--
		}
	}
	countRuns(states, suites.runs(), order, checked)
	return states
}

// countRuns adds to the checks counted by state the runs that count beside their
// checks, those unfinished and those unchecked, and returns the unchecked.
func countRuns(states map[string]int, runs []suiteRun, order runOrder, checked map[int64]bool) []suiteRun {
	for _, r := range runs {
		if state := r.unfinished(); state != "" && !order.replaced[r.suite] {
			states[state]++
		}
	}
	unchecked := order.unchecked(checked)
	for _, r := range unchecked {
		if r.unfinished() == "" {
			states[r.state()]++
		}
	}
	return unchecked
}
