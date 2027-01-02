// The milestones of a repository with their issues (ADR 0008, "When a milestone
// is done") and the close of a released one, the one write: partition creates
// and renames none, moves no issue between them and opens none again.

package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
)

const (
	// maxMilestonePages bounds each list of a milestone read, maxBelow how
	// deep the sub-issues are followed.
	maxMilestonePages = 20
	maxBelow          = 8
)

const milestonePull = `number title state merged body headRefName baseRefName mergeCommit{oid} repository{nameWithOwner} headRepository{nameWithOwner}`

const milestoneFields = `number title state stateReason(enableDuplicate:true) repository{nameWithOwner}
labels(first:50){nodes{name}} subIssuesSummary{total}
closedByPullRequestsReferences(includeClosedPrs:true,first:20){pageInfo{hasNextPage} nodes{` + milestonePull + `}}
timelineItems(itemTypes:[CROSS_REFERENCED_EVENT],first:100){pageInfo{hasNextPage} nodes{... on CrossReferencedEvent{source{... on PullRequest{` + milestonePull + `}}}}}`

const milestonesQuery = `query($owner:String!,$name:String!,$after:String){repository(owner:$owner,name:$name){
milestones(states:OPEN,first:100,after:$after){pageInfo{hasNextPage endCursor} nodes{number title}}}}`

const milestoneIssuesQuery = `query($owner:String!,$name:String!,$number:Int!,$after:String){repository(owner:$owner,name:$name){
milestone(number:$number){title issues(first:25,after:$after){totalCount pageInfo{hasNextPage endCursor} nodes{` + milestoneFields + `}}}}}`

const subIssuesQuery = `query($owner:String!,$name:String!,$number:Int!,$after:String){repository(owner:$owner,name:$name){
issue(number:$number){subIssues(first:25,after:$after){totalCount pageInfo{hasNextPage endCursor} nodes{` + milestoneFields + `}}}}}`

type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type issuePull struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	State       string `json:"state"`
	Merged      bool   `json:"merged"`
	Body        string `json:"body"`
	HeadRef     string `json:"headRefName"`
	BaseRef     string `json:"baseRefName"`
	MergeCommit *struct {
		OID string `json:"oid"`
	} `json:"mergeCommit"`
	Repository *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Head *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"headRepository"`
}

// closes reports whether the pull request was made for the issue: it names it
// as its item or in its title. The head of another repository counts once it
// is merged: a person accepted it.
func (p issuePull) closes(repo string, number int) bool {
	rest := pull{Body: p.Body}
	rest.Head.Ref = p.HeadRef
	head := p.Head
	if p.Merged {
		head = p.Repository
	}
	if head != nil {
		rest.Head.Repo = &struct {
			FullName string `json:"full_name"`
		}{head.NameWithOwner}
	}
	item := rest.item(repo)
	return item != nil && item.Number == number
}

// bringsOut reports whether the head of the pull request is the base of the
// repository that is read, as with a rolling release pull request: open, it
// brings out what is merged already and is no work on the issue of repo.
func (p issuePull) bringsOut(read *milestoneRead, repo string) bool {
	return strings.EqualFold(repo, read.repo) && p.HeadRef == read.base &&
		p.Head != nil && strings.EqualFold(p.Head.NameWithOwner, read.repo)
}

type milestoneNode struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	State       string `json:"state"`
	StateReason string `json:"stateReason"`
	Repository  struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Labels struct {
		Nodes []label `json:"nodes"`
	} `json:"labels"`
	Below struct {
		Total int `json:"total"`
	} `json:"subIssuesSummary"`
	Closing struct {
		PageInfo pageInfo    `json:"pageInfo"`
		Nodes    []issuePull `json:"nodes"`
	} `json:"closedByPullRequestsReferences"`
	Timeline struct {
		PageInfo pageInfo `json:"pageInfo"`
		Nodes    []struct {
			Source *issuePull `json:"source"`
		} `json:"nodes"`
	} `json:"timelineItems"`
}

type issueConnection struct {
	TotalCount int              `json:"totalCount"`
	PageInfo   pageInfo         `json:"pageInfo"`
	Nodes      []*milestoneNode `json:"nodes"`
}

var errIncomplete = errors.New("github: the answer about a milestone is incomplete")

// Milestones returns the open milestones of the repository with their issues
// and those below them; base is the one of the repository, on which the merges
// are judged. A milestone that cannot be read in full carries why.
func (rs *Releases) Milestones(ctx context.Context, repo, base string) ([]flow.Milestone, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, errors.New("github: a repository is owner/name")
	}
	var out []flow.Milestone
	var after *string
	for page := 0; ; page++ {
		if page == maxMilestonePages {
			return nil, errIncomplete
		}
		var data struct {
			Repository *struct {
				Milestones *struct {
					PageInfo pageInfo `json:"pageInfo"`
					Nodes    []struct {
						Number int    `json:"number"`
						Title  string `json:"title"`
					} `json:"nodes"`
				} `json:"milestones"`
			} `json:"repository"`
		}
		if err := rs.client.graphql(ctx, repo, "milestones", milestonesQuery,
			map[string]any{"owner": owner, "name": name, "after": after}, &data); err != nil {
			return nil, err
		}
		if data.Repository == nil || data.Repository.Milestones == nil {
			return nil, errIncomplete
		}
		list := data.Repository.Milestones
		for _, n := range list.Nodes {
			m, err := rs.Milestone(ctx, repo, base, n.Number)
			if err != nil {
				m = flow.Milestone{Number: n.Number, Title: n.Title, Error: err.Error()}
			}
			out = append(out, m)
		}
		if !list.PageInfo.HasNextPage {
			return out, nil
		}
		after = &list.PageInfo.EndCursor
	}
}

// Milestone returns one milestone, open or closed.
func (rs *Releases) Milestone(ctx context.Context, repo, base string, number int) (flow.Milestone, error) {
	out := flow.Milestone{Number: number}
	nodes, title, err := rs.issueNodes(ctx, repo, "milestoneIssues", milestoneIssuesQuery, number)
	if err != nil {
		return out, err
	}
	out.Title = title
	read := &milestoneRead{repo: repo, base: base, seen: map[string]bool{}}
	for _, n := range nodes {
		i, err := rs.milestoneIssue(ctx, read, n, 0)
		if err != nil {
			return out, err
		}
		out.Issues = append(out.Issues, i)
	}
	return out, nil
}

// issueNodes reads all pages of the issues of a milestone, whose title it
// returns too, or of the sub-issues of an issue.
func (rs *Releases) issueNodes(ctx context.Context, repo, name, query string, number int) ([]*milestoneNode, string, error) {
	owner, repoName, _ := strings.Cut(repo, "/")
	var out []*milestoneNode
	var after *string
	for page := 0; page < maxMilestonePages; page++ {
		var data struct {
			Repository *struct {
				Milestone *struct {
					Title  string           `json:"title"`
					Issues *issueConnection `json:"issues"`
				} `json:"milestone"`
				Issue *struct {
					SubIssues *issueConnection `json:"subIssues"`
				} `json:"issue"`
			} `json:"repository"`
		}
		if err := rs.client.graphql(ctx, repo, name, query,
			map[string]any{"owner": owner, "name": repoName, "number": number, "after": after}, &data); err != nil {
			return nil, "", err
		}
		if r := data.Repository; r != nil && r.Milestone == nil && name == "milestoneIssues" {
			return nil, "", ErrNotFound
		}
		var list *issueConnection
		title := ""
		switch r := data.Repository; {
		case r == nil:
		case r.Milestone != nil:
			list, title = r.Milestone.Issues, r.Milestone.Title
		case r.Issue != nil:
			list = r.Issue.SubIssues
		}
		if list == nil {
			return nil, "", errIncomplete
		}
		out = append(out, list.Nodes...)
		if !list.PageInfo.HasNextPage {
			// An issue the app may not read is left out or null.
			if len(out) != list.TotalCount {
				return nil, "", errIncomplete
			}
			return out, title, nil
		}
		after = &list.PageInfo.EndCursor
	}
	return nil, "", errIncomplete
}

// milestoneRead is one read of a milestone: its repository and base, and the
// issues above the one that is read.
type milestoneRead struct {
	repo, base string
	seen       map[string]bool
}

// mergedInto reports whether the merge of the pull request reached the base or
// the default branch: it was merged into the base, or one of both holds it.
func (rs *Releases) mergedInto(ctx context.Context, read *milestoneRead, p issuePull) (bool, error) {
	if p.BaseRef == read.base {
		return true, nil
	}
	refs := []string{read.base, ""}
	for _, ref := range refs {
		if rs.holds(read.repo, ref, p.MergeCommit.OID) {
			return true, nil
		}
	}
	for _, ref := range refs {
		lacking, err := rs.Lacking(ctx, read.repo, ref, []string{p.MergeCommit.OID})
		if err != nil || len(lacking) == 0 {
			return err == nil, err
		}
	}
	return false, nil
}

func (rs *Releases) milestoneIssue(ctx context.Context, read *milestoneRead, n *milestoneNode, depth int) (flow.MilestoneIssue, error) {
	if n == nil || n.Repository.NameWithOwner == "" || n.Closing.PageInfo.HasNextPage || n.Timeline.PageInfo.HasNextPage {
		return flow.MilestoneIssue{}, errIncomplete
	}
	repo := n.Repository.NameWithOwner
	raw := issue{Title: n.Title, State: strings.ToLower(n.State), StateReason: strings.ToLower(n.StateReason), Labels: n.Labels.Nodes}
	out := flow.MilestoneIssue{
		Repo: repo, Number: n.Number, Feature: raw.isKind("feature"), Closed: raw.State == "closed",
		Completed: raw.completed(), HandedOver: raw.hasLabel(HandoverLabel),
	}
	var pulls []issuePull
	add := func(p issuePull) {
		if p.Repository != nil && strings.EqualFold(p.Repository.NameWithOwner, repo) &&
			!slices.ContainsFunc(pulls, func(o issuePull) bool { return o.Number == p.Number }) {
			pulls = append(pulls, p)
		}
	}
	for _, p := range n.Closing.Nodes {
		add(p)
	}
	// GitHub links a closing keyword only for the default branch, so what was
	// merged into another base is found by the references to the issue.
	title := "(#" + strconv.Itoa(n.Number) + ")"
	for _, e := range n.Timeline.Nodes {
		if p := e.Source; p != nil && p.Number > 0 && (p.closes(repo, n.Number) || strings.Contains(p.Title, title)) {
			add(*p)
		}
	}
	elsewhere := 0
	for _, p := range pulls {
		switch {
		case p.State == "OPEN" && !p.bringsOut(read, repo):
			out.OpenPull = p.Number
		case p.Merged && p.MergeCommit != nil:
			// The base says nothing about the issues of another repository.
			reached := true
			if strings.EqualFold(repo, read.repo) {
				var err error
				if reached, err = rs.mergedInto(ctx, read, p); err != nil {
					return out, err
				}
			}
			if reached {
				out.Merges = append(out.Merges, p.MergeCommit.OID)
			} else {
				elsewhere = p.Number
			}
		}
	}
	// One that reached the base makes up for one that did not.
	if len(out.Merges) == 0 {
		out.Elsewhere = elsewhere
	}
	key := strings.ToLower(repo) + "#" + strconv.Itoa(n.Number)
	if n.Below.Total == 0 || read.seen[key] {
		return out, nil
	}
	if depth == maxBelow {
		return out, errIncomplete
	}
	read.seen[key] = true
	defer delete(read.seen, key)
	nodes, _, err := rs.issueNodes(ctx, repo, "subIssues", subIssuesQuery, n.Number)
	if err != nil {
		return out, err
	}
	for _, below := range nodes {
		i, err := rs.milestoneIssue(ctx, read, below, depth+1)
		if err != nil {
			return out, err
		}
		out.Below = append(out.Below, i)
	}
	return out, nil
}

// CloseMilestone closes a milestone with the token that may write issues.
func (rs *Releases) CloseMilestone(ctx context.Context, repo string, number int) error {
	return rs.client.write(ctx, http.MethodPatch, repo, "/milestones/{n}", "/milestones/"+strconv.Itoa(number),
		map[string]any{"state": "closed"})
}

// heldCommit is a commit that a ref of a repository, in lower case, holds; an
// empty ref is the default branch.
type heldCommit struct{ repo, ref, commit string }

// holds reports whether GitHub said before that ref holds the commit.
func (rs *Releases) holds(repo, ref, commit string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.held[heldCommit{strings.ToLower(repo), ref, commit}]
}

// Lacking returns those of the commits that ref does not hold; an empty ref is
// the default branch. A commit that ref is known to hold is not asked again.
func (rs *Releases) Lacking(ctx context.Context, repo, ref string, commits []string) ([]string, error) {
	asked := ref
	commits = slices.DeleteFunc(slices.Clone(commits), func(sha string) bool { return rs.holds(repo, asked, sha) })
	if len(commits) == 0 {
		return nil, nil
	}
	if ref == "" {
		var data struct {
			DefaultBranch string `json:"default_branch"`
		}
		if err := rs.client.get(ctx, repo, "", "", &data); err != nil {
			return nil, err
		}
		if ref = data.DefaultBranch; ref == "" {
			return nil, errors.New("github: the default branch is not named")
		}
	}
	var lacking []string
	for _, sha := range commits {
		var compare struct {
			Status string `json:"status"`
		}
		if err := rs.client.get(ctx, repo, "/compare/{base}...{head}",
			"/compare/"+url.PathEscape(sha)+"..."+url.PathEscape(ref)+"?per_page=1", &compare); err != nil {
			return nil, err
		}
		if compare.Status != "ahead" && compare.Status != "identical" {
			lacking = append(lacking, sha)
			continue
		}
		rs.mu.Lock()
		rs.held[heldCommit{strings.ToLower(repo), asked, sha}] = true
		rs.mu.Unlock()
	}
	return lacking, nil
}
