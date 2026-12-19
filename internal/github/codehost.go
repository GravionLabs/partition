package github

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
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
}

const pullStateQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){
state headRefOid mergeable commits(last:1){nodes{commit{oid statusCheckRollup{state contexts(first:100){pageInfo{hasNextPage}
nodes{__typename ... on CheckRun{name status conclusion} ... on StatusContext{context state}}}}}}}}}}`

// PullState reads head, mergeable state and check results in one query. It
// fails rather than answer with a part of the checks or with those of another
// commit: a merge is confirmed with it.
func (c *Client) PullState(ctx context.Context, repo string, number int) (PullState, error) {
	var data struct {
		Repository struct {
			PullRequest *struct {
				State      string `json:"state"`
				HeadRefOid string `json:"headRefOid"`
				Mergeable  string `json:"mergeable"`
				Commits    struct {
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
