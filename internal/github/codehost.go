package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

var commit = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Check is one check run or commit status of the head.
type Check struct {
	Name string
	// Status is QUEUED, IN_PROGRESS or COMPLETED; a commit status that is not
	// pending is COMPLETED.
	Status string
	// Conclusion is empty until Status is COMPLETED.
	Conclusion string
}

// PullState is the state of a pull request as GitHub has it now.
type PullState struct {
	// State is OPEN, CLOSED or MERGED.
	State string
	Head  string
	// Mergeable is MERGEABLE, CONFLICTING or UNKNOWN.
	Mergeable string
	// Rollup is the combined state of the checks, empty without any.
	Rollup string
	Checks []Check
	// BaseChecks counts the check runs and commit statuses of the head commit
	// of the base branch by their state, all of them, however many there are.
	BaseChecks map[string]int
}

const pullStateQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){
state headRefOid mergeable baseRef{target{... on Commit{statusCheckRollup{contexts{checkRunCountsByState{state count} statusContextCountsByState{state count}}}}}} commits(last:1){nodes{commit{oid statusCheckRollup{state contexts(first:100){pageInfo{hasNextPage}
nodes{__typename ... on CheckRun{name status conclusion} ... on StatusContext{context state}}}}}}}}}}`

// PullState reads head, mergeable state and check results in one query. It
// fails rather than answer with a part of the checks or with those of another
// commit: a merge is confirmed with it.
func (c *Client) PullState(ctx context.Context, repo string, number int) (PullState, error) {
	type count struct {
		State string `json:"state"`
		Count int    `json:"count"`
	}
	var data struct {
		Repository struct {
			PullRequest *struct {
				State      string `json:"state"`
				HeadRefOid string `json:"headRefOid"`
				Mergeable  string `json:"mergeable"`
				BaseRef    *struct {
					Target struct {
						Rollup *struct {
							Contexts struct {
								Runs     []count `json:"checkRunCountsByState"`
								Statuses []count `json:"statusContextCountsByState"`
							} `json:"contexts"`
						} `json:"statusCheckRollup"`
					} `json:"target"`
				} `json:"baseRef"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							OID    string `json:"oid"`
							Rollup *struct {
								State    string `json:"state"`
								Contexts struct {
									PageInfo struct {
										HasNextPage bool `json:"hasNextPage"`
									} `json:"pageInfo"`
									Nodes []struct {
										Type       string `json:"__typename"`
										Name       string `json:"name"`
										Status     string `json:"status"`
										Conclusion string `json:"conclusion"`
										Context    string `json:"context"`
										State      string `json:"state"`
									} `json:"nodes"`
								} `json:"contexts"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return PullState{}, errors.New("github: a repository is owner/name")
	}
	err := c.graphql(ctx, repo, "pullState", pullStateQuery,
		map[string]any{"owner": owner, "name": name, "number": number}, &data)
	if err != nil {
		return PullState{}, err
	}
	p := data.Repository.PullRequest
	if p == nil {
		return PullState{}, fmt.Errorf("github: pull request %s#%d: %w", repo, number, ErrNotFound)
	}
	state := PullState{State: p.State, Head: p.HeadRefOid, Mergeable: p.Mergeable}
	if p.BaseRef != nil && p.BaseRef.Target.Rollup != nil {
		contexts := p.BaseRef.Target.Rollup.Contexts
		state.BaseChecks = map[string]int{}
		for _, n := range append(contexts.Runs, contexts.Statuses...) {
			state.BaseChecks[n.State] += n.Count
		}
	}
	if len(p.Commits.Nodes) != 1 || p.Commits.Nodes[0].Commit.OID != p.HeadRefOid {
		return PullState{}, fmt.Errorf("github: pull request %s#%d: its last commit is not its head", repo, number)
	}
	rollup := p.Commits.Nodes[0].Commit.Rollup
	if rollup == nil {
		return state, nil
	}
	if rollup.Contexts.PageInfo.HasNextPage {
		return PullState{}, fmt.Errorf("github: pull request %s#%d has more than 100 checks", repo, number)
	}
	state.Rollup = rollup.State
	for _, n := range rollup.Contexts.Nodes {
		if n.Type != "StatusContext" {
			state.Checks = append(state.Checks, Check{Name: n.Name, Status: n.Status, Conclusion: n.Conclusion})
			continue
		}
		check := Check{Name: n.Context, Status: "COMPLETED", Conclusion: n.State}
		if n.State == "PENDING" || n.State == "EXPECTED" {
			check.Status, check.Conclusion = "IN_PROGRESS", ""
		}
		state.Checks = append(state.Checks, check)
	}
	return state, nil
}

// passed are the conclusions of a check that let a merge pass.
var passed = map[string]bool{"SUCCESS": true, "NEUTRAL": true, "SKIPPED": true}

// Conclusion is events.ConclusionSuccess when there are checks and every one
// has finished and passed, events.ConclusionFailure as soon as one has
// finished and not passed, and empty otherwise: while one runs or before any
// has started.
func (p PullState) Conclusion() string {
	running := len(p.Checks) == 0
	for _, check := range p.Checks {
		switch {
		case check.Status != "COMPLETED":
			running = true
		case !passed[check.Conclusion]:
			return events.ConclusionFailure
		}
	}
	if running {
		return ""
	}
	return events.ConclusionSuccess
}

// BaseConclusion says what the checks of the base show about its code. It is
// events.ConclusionFailure with at least one check that failed, whatever the
// others gave, and events.ConclusionSuccess when at least one passed and the
// others passed or were skipped. Else it is empty: a check that was cancelled,
// went stale or still runs shows nothing. The combined state of GitHub is no
// help, it calls a commit with a cancelled check a FAILURE.
func (p PullState) BaseConclusion() string {
	success, unknown := false, false
	for state, n := range p.BaseChecks {
		if n == 0 {
			continue
		}
		switch state {
		case "FAILURE", "ERROR", "TIMED_OUT", "STARTUP_FAILURE", "ACTION_REQUIRED":
			return events.ConclusionFailure
		case "SUCCESS", "NEUTRAL":
			success = true
		case "SKIPPED":
		default:
			unknown = true
		}
	}
	if success && !unknown {
		return events.ConclusionSuccess
	}
	return ""
}

// PullFacts reads the pull request with PullState and returns what the merge
// judges: state, head, mergeable state and the conclusions of the checks of
// the head and of the base.
func (c *Client) PullFacts(ctx context.Context, repo string, number int) (events.PullState, error) {
	p, err := c.PullState(ctx, repo, number)
	if err != nil {
		return events.PullState{}, err
	}
	return events.PullState{
		State: p.State, Head: p.Head, Mergeable: p.Mergeable,
		Checks: p.Conclusion(), BaseChecks: p.BaseConclusion(),
	}, nil
}

// mergeMethods are the merge methods GitHub knows.
var mergeMethods = map[string]bool{"merge": true, "squash": true, "rebase": true}

// Merge merges the pull request with a token of the repository that may write
// its contents and pull requests and nothing else. It passes head as sha, so
// GitHub refuses the merge when the head is another commit by then. The app
// is no bypass actor of a ruleset: required checks and reviews hold for it.
// It returns the commit the merge made.
func (c *Client) Merge(ctx context.Context, repo string, number int, head, method string) (string, error) {
	if !commit.MatchString(head) {
		return "", fmt.Errorf("github: %q is no commit", head)
	}
	if !mergeMethods[method] {
		return "", fmt.Errorf("github: unknown merge method %q", method)
	}
	body := fmt.Sprintf(`{"sha":%q,"merge_method":%q}`, head, method)
	a, err := c.installation(ctx, repo, "core", request{
		method: http.MethodPut, route: "/repos/{repo}/pulls/{number}/merge",
		url:  c.apiURL + "/repos/" + repo + "/pulls/" + strconv.Itoa(number) + "/merge",
		body: []byte(body), scope: scopeMerge,
	})
	if err != nil {
		return "", err
	}
	var merged struct {
		SHA    string `json:"sha"`
		Merged bool   `json:"merged"`
	}
	if err := json.Unmarshal(a.body, &merged); err != nil {
		return "", fmt.Errorf("github: PUT /repos/{repo}/pulls/{number}/merge: %w", err)
	}
	if !merged.Merged {
		return "", fmt.Errorf("github: pull request %s#%d was not merged", repo, number)
	}
	return merged.SHA, nil
}
