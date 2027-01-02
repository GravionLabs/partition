package github

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
)

// maxReleasePages bounds the commits a release reads, 100 to a page.
const maxReleasePages = 20

const releaseCommitsQuery = `query($owner:String!,$name:String!,$ref:String!,$after:String){repository(owner:$owner,name:$name){
head:ref(qualifiedName:$ref){target{oid}}
defaultBranchRef{compare(headRef:$ref){commits(first:100,after:$after){pageInfo{hasNextPage endCursor}
nodes{oid parents(first:1){nodes{oid}}
statusCheckRollup{` + contextsQuery + `}
` + suitesQuery + `
associatedPullRequests(first:10){nodes{number merged body headRefName baseRefName headRepository{nameWithOwner}}}}}}}}}`

// ReleaseCommits returns the commits of the base that the default branch does
// not have, along the first parents from the head, the newest first. It stops
// before since, a commit; empty names none. It only reads.
func (rs *Releases) ReleaseCommits(ctx context.Context, repo, base, since string) ([]flow.ReleaseCommit, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, errors.New("github: a repository is owner/name")
	}
	steps, err := rs.checks.untested(ctx, repo)
	if err != nil {
		return nil, err
	}
	var head string
	commits := map[string]baseCommit{}
	var after *string
	for page := 0; ; page++ {
		if page == maxReleasePages {
			return nil, fmt.Errorf("github: %s of %s is more than %d commits ahead", base, repo, maxReleasePages*100)
		}
		var data struct {
			Repository struct {
				Head *struct {
					Target struct {
						OID string `json:"oid"`
					} `json:"target"`
				} `json:"head"`
				Default *struct {
					Compare *struct {
						Commits struct {
							PageInfo struct {
								HasNextPage bool   `json:"hasNextPage"`
								EndCursor   string `json:"endCursor"`
							} `json:"pageInfo"`
							Nodes []baseCommit `json:"nodes"`
						} `json:"commits"`
					} `json:"compare"`
				} `json:"defaultBranchRef"`
			} `json:"repository"`
		}
		err := rs.client.graphql(ctx, repo, "releaseCommits", releaseCommitsQuery,
			map[string]any{"owner": owner, "name": name, "ref": "refs/heads/" + base, "after": after}, &data)
		if err != nil {
			return nil, err
		}
		r := data.Repository
		if r.Head == nil || r.Default == nil || r.Default.Compare == nil {
			return nil, fmt.Errorf("github: the base %s of %s: %w", base, repo, ErrNotFound)
		}
		// The head of the first page: a commit pushed meanwhile waits.
		if page == 0 {
			head = r.Head.Target.OID
		}
		list := r.Default.Compare.Commits
		for _, n := range list.Nodes {
			commits[n.OID] = n
		}
		if !list.PageInfo.HasNextPage {
			break
		}
		after = &list.PageInfo.EndCursor
	}
	out := []flow.ReleaseCommit{}
	for next := head; next != since; {
		n, ok := commits[next]
		if !ok {
			break
		}
		out = append(out, flow.ReleaseCommit{Commit: n.OID, Checks: n.conclusion(steps), Item: n.merge(repo, base).Item})
		next = ""
		if len(n.Parents.Nodes) > 0 {
			next = n.Parents.Nodes[0].OID
		}
	}
	return out, nil
}
