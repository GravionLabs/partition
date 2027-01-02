package github

// The reader watches the base branch of each repository and records when it
// turns red or green. The routine read is REST, so it is conditional and an
// unchanged base costs no quota; the history behind a red base is one GraphQL
// query, asked only when it turns red.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const (
	// unknownGreenWindow and unknownGreenMerges bound the merges named when
	// no commit of the base is known to be green.
	unknownGreenWindow = 24 * time.Hour
	unknownGreenMerges = 20
)

// baseState is what the reader reads of the head of a base.
type baseState struct {
	head string
	// states counts the check runs, the commit statuses and the unfinished runs
	// of GitHub Actions as PullState does.
	states map[string]int
	failed []events.FailedCheck
}

func (b *baseState) add(state, name, link string) {
	state = strings.ToUpper(state)
	b.states[state]++
	if failedBase[state] {
		b.failed = append(b.failed, events.FailedCheck{Name: name, URL: link})
	}
}

// refHead reads the head of the branch with REST.
func (c *Client) refHead(ctx context.Context, repo, branch string) (string, error) {
	parts := strings.Split(branch, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.get(ctx, repo, "/git/ref/{ref}", "/git/ref/heads/"+strings.Join(parts, "/"), &ref); err != nil {
		return "", err
	}
	if !commit.MatchString(ref.Object.SHA) {
		return "", fmt.Errorf("github: the head of %s of %s is no commit", branch, repo)
	}
	return ref.Object.SHA, nil
}

// readBase reads the head of the branch and its checks with REST.
func (cs *Checks) readBase(ctx context.Context, repo, branch string) (baseState, error) {
	head, err := cs.client.refHead(ctx, repo, branch)
	if err != nil {
		return baseState{states: map[string]int{}}, err
	}
	state := baseState{head: head, states: map[string]int{}}
	steps, err := cs.untested(ctx, repo)
	if err != nil {
		return state, err
	}
	noteStep(state.states, steps, head)
	checks, err := cs.checkRuns(ctx, repo, state.head)
	if err != nil {
		return state, err
	}
	runs, err := cs.workflowRuns(ctx, repo, state.head)
	if err != nil {
		return state, err
	}
	order := orderRuns(runs)
	checked := map[int64]bool{}
	for _, r := range checks {
		checked[r.suite] = true
		if !order.replaced[r.suite] {
			state.add(r.state, r.name, r.url)
			if saysStep(r.name, r.state) {
				state.states[stepState]++
			}
		}
	}
	for _, r := range countRuns(state.states, runs, order, checked) {
		if failedBase[r.state()] {
			state.failed = append(state.failed, events.FailedCheck{Name: r.name, URL: r.url})
		}
	}
	err = cs.client.pages(ctx, repo, "/commits/{sha}/status", "/commits/"+state.head+"/status?per_page=100",
		false, func(body []byte) error {
			var page struct {
				Statuses []struct {
					Context string `json:"context"`
					State   string `json:"state"`
					URL     string `json:"target_url"`
				} `json:"statuses"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, s := range page.Statuses {
				state.add(s.State, s.Context, s.URL)
			}
			return nil
		})
	return state, err
}

// checkResult is one check run of a commit; its state is its conclusion, or its
// status while it runs.
type checkResult struct {
	// suite is the id of its check suite.
	suite            int64
	state, name, url string
}

// checkRuns reads the latest check runs of a commit, also those of a run that a
// newer one replaced.
func (cs *Checks) checkRuns(ctx context.Context, repo, sha string) ([]checkResult, error) {
	var out []checkResult
	// filter=latest: after a re-run only the latest attempt counts, as in the
	// checkRunCountsByState of the merge. filter=all also lists the failed runs
	// of earlier attempts.
	err := cs.client.pages(ctx, repo, "/commits/{sha}/check-runs", "/commits/"+sha+"/check-runs?filter=latest&per_page=100",
		false, func(body []byte) error {
			var page struct {
				Runs []struct {
					Name       string `json:"name"`
					Status     string `json:"status"`
					Conclusion string `json:"conclusion"`
					URL        string `json:"html_url"`
					Suite      struct {
						ID int64 `json:"id"`
					} `json:"check_suite"`
				} `json:"check_runs"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, r := range page.Runs {
				if r.Status != "completed" {
					r.Conclusion = r.Status
				}
				out = append(out, checkResult{suite: r.Suite.ID, state: r.Conclusion, name: r.Name, url: r.URL})
			}
			return nil
		})
	return out, err
}

// failedChecks names the checks of a head that failed, each name once, at
// most events.MaxFailedChecks. A cancelled one did not fail, and one of a run
// that is replaced in the order does not count.
func (cs *Checks) failedChecks(ctx context.Context, repo, head string, order runOrder) ([]events.FailedCheck, error) {
	checks, err := cs.checkRuns(ctx, repo, head)
	if err != nil {
		return nil, err
	}
	suites := map[int64]bool{}
	for _, r := range checks {
		suites[r.suite] = true
	}
	for _, r := range order.unchecked(suites) {
		checks = append(checks, checkResult{suite: r.suite, state: r.state(), name: r.name, url: r.url})
	}
	var failed []events.FailedCheck
	for _, r := range checks {
		if order.replaced[r.suite] || !failedBase[strings.ToUpper(r.state)] || len(failed) == events.MaxFailedChecks ||
			slices.ContainsFunc(failed, func(f events.FailedCheck) bool { return f.Name == r.name }) {
			continue
		}
		failed = append(failed, events.FailedCheck{Name: r.name, URL: r.url})
	}
	return failed, nil
}

// baseCommit is one commit of the history of a base.
type baseCommit struct {
	OID       string    `json:"oid"`
	Committed time.Time `json:"committedDate"`
	Parents   struct {
		Nodes []struct {
			OID string `json:"oid"`
		} `json:"nodes"`
	} `json:"parents"`
	Rollup *struct {
		Contexts rollupContexts `json:"contexts"`
	} `json:"statusCheckRollup"`
	Suites actionsSuites `json:"checkSuites"`
	Pulls  struct {
		Nodes []struct {
			Number  int    `json:"number"`
			Merged  bool   `json:"merged"`
			Body    string `json:"body"`
			HeadRef string `json:"headRefName"`
			BaseRef string `json:"baseRefName"`
			Head    *struct {
				FullName string `json:"nameWithOwner"`
			} `json:"headRepository"`
		} `json:"nodes"`
	} `json:"associatedPullRequests"`
}

type stateCount struct {
	State string `json:"state"`
	Count int    `json:"count"`
}

// conclusion judges the commit by its checks; steps are those of untested.
func (c baseCommit) conclusion(steps map[string]bool) string {
	var contexts rollupContexts
	if c.Rollup != nil {
		contexts = c.Rollup.Contexts
	}
	states := contexts.states(c.Suites)
	noteStep(states, steps, c.OID)
	return baseConclusion(states)
}

// merge names the commit with the pull request that was merged into the branch
// with it, and the item of that one.
func (c baseCommit) merge(repo, branch string) events.BaseMerge {
	out := events.BaseMerge{Commit: c.OID}
	for _, n := range c.Pulls.Nodes {
		if !n.Merged || n.BaseRef != branch {
			continue
		}
		p := pull{Body: n.Body}
		p.Head.Ref = n.HeadRef
		if n.Head != nil {
			p.Head.Repo = &struct {
				FullName string `json:"full_name"`
			}{n.Head.FullName}
		}
		out.Pull = n.Number
		if item := p.item(repo); item != nil {
			out.Item = item.Number
		}
		break
	}
	return out
}

const baseHistoryQuery = `query($owner:String!,$name:String!,$oid:GitObjectID!){repository(owner:$owner,name:$name){object(oid:$oid){... on Commit{
history(first:100){nodes{oid committedDate parents(first:1){nodes{oid}}
statusCheckRollup{` + contextsQuery + `}
` + suitesQuery + `
associatedPullRequests(first:10){nodes{number merged body headRefName baseRefName headRepository{nameWithOwner}}}}}}}}}`

// sinceGreen returns the last green commit before head, empty when none of
// the last 100 is known to be, and the merges after it up to head. It follows
// first parents only: the commits of a merged branch were never the base.
func (cs *Checks) sinceGreen(ctx context.Context, repo, branch, head string) (string, []events.BaseMerge, error) {
	var data struct {
		Repository struct {
			Object *struct {
				History struct {
					Nodes []baseCommit `json:"nodes"`
				} `json:"history"`
			} `json:"object"`
		} `json:"repository"`
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return "", nil, errors.New("github: a repository is owner/name")
	}
	err := cs.client.graphql(ctx, repo, "baseHistory", baseHistoryQuery,
		map[string]any{"owner": owner, "name": name, "oid": head}, &data)
	if err != nil {
		return "", nil, err
	}
	if data.Repository.Object == nil {
		return "", nil, fmt.Errorf("github: history of %s at %s: %w", repo, head, ErrNotFound)
	}
	steps, err := cs.untested(ctx, repo)
	if err != nil {
		return "", nil, err
	}
	commits := map[string]baseCommit{}
	for _, n := range data.Repository.Object.History.Nodes {
		commits[n.OID] = n
	}
	// after is the chain from head back, the newest first.
	var after []baseCommit
	green := ""
	for next := head; next != ""; {
		n, ok := commits[next]
		if !ok {
			break
		}
		if n.OID != head && n.conclusion(steps) == events.ConclusionSuccess {
			green = n.OID
			break
		}
		after = append(after, n)
		next = ""
		if len(n.Parents.Nodes) > 0 {
			next = n.Parents.Nodes[0].OID
		}
	}
	if len(after) == 0 {
		return "", nil, fmt.Errorf("github: history of %s does not begin at %s", repo, head)
	}
	merges := []events.BaseMerge{}
	named := map[int]bool{}
	since := cs.client.now().Add(-unknownGreenWindow)
	for _, n := range after {
		if green == "" && (n.Committed.Before(since) || len(merges) == unknownGreenMerges) {
			break
		}
		m := n.merge(repo, branch)
		// A rebase merge gives one pull request several commits.
		if m.Pull != 0 && named[m.Pull] {
			continue
		}
		named[m.Pull] = true
		merges = append(merges, m)
	}
	slices.Reverse(merges)
	return green, merges, nil
}

// reconcileBase reads the base of a repository and appends base.red or
// base.green when its state changed. A base that is neither, as one with
// running or cancelled checks, changes nothing.
func (s *Source) reconcileBase(ctx context.Context, repo string) error {
	ctx, set := s.pin(ctx)
	branch := set.Base(repo)
	if branch == "" {
		return nil
	}
	state, err := s.ci.readBase(ctx, repo, branch)
	// Without a head it was the branch that was not found.
	if state.head == "" && errors.Is(err, ErrNotFound) {
		return missingBaseError{branch, fmt.Errorf("base %s: %w", branch, err)}
	}
	if err != nil {
		return fmt.Errorf("base %s: %w", branch, err)
	}
	conclusion := baseConclusion(state.states)
	if conclusion == "" {
		return nil
	}
	defer s.lock(repo, 0)()
	latest, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.BaseRed, events.BaseGreen)
	if err != nil {
		return err
	}
	last := latest[0]
	red := conclusion == events.ConclusionFailure
	if red == (last.Type == events.BaseRed) {
		return nil
	}
	if !red {
		return s.emit(ctx, ViaReader, events.BaseGreen, events.BaseKey(repo, events.BaseGreen, state.head, last.Position), nil,
			events.GreenBase{Repo: repo, Branch: branch, Commit: state.head})
	}
	green, merges, err := s.ci.sinceGreen(ctx, repo, branch, state.head)
	if err != nil {
		return fmt.Errorf("base %s: %w", branch, err)
	}
	return s.emit(ctx, ViaReader, events.BaseRed, events.BaseKey(repo, events.BaseRed, state.head, last.Position), nil,
		events.RedBase{Repo: repo, Branch: branch, Commit: state.head, Failed: state.failed,
			LastGreen: green, GreenUnknown: green == "", Merges: merges})
}
