package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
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
	// Draft says that the pull request is a draft.
	Draft bool
	// Mergeable is MERGEABLE, CONFLICTING or UNKNOWN.
	Mergeable string
	// Rollup is the combined state of the checks, empty without any.
	Rollup string
	Checks []Check
	// BaseChecks counts the check runs and commit statuses of the head commit
	// of the base branch by their state, all of them, however many there are.
	BaseChecks map[string]int
	// BaseFailed names the checks of that commit that failed, each name once.
	// It is nil when the commit has more checks than one query returns: a part
	// of them would count a failure of the base as one of the head alone.
	BaseFailed []string
	// ChangedFiles is the number of files the pull request changes.
	ChangedFiles int
	// BaseRef is the name of the base branch.
	BaseRef string
}

const pullStateQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){
state headRefOid isDraft mergeable changedFiles baseRefName baseRef{target{... on Commit{statusCheckRollup{contexts(first:100){checkRunCountsByState{state count} statusContextCountsByState{state count} pageInfo{hasNextPage} nodes{__typename ... on CheckRun{name status conclusion} ... on StatusContext{context state}}}} ` + suitesQuery + `}}} commits(last:1){nodes{commit{oid statusCheckRollup{state contexts(first:100){pageInfo{hasNextPage}
nodes{__typename ... on CheckRun{name status conclusion} ... on StatusContext{context state}}}}}}}}}}`

// contextNode is one check run or commit status of a rollup.
type contextNode struct {
	Type       string `json:"__typename"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Context    string `json:"context"`
	State      string `json:"state"`
}

// check reads a node as a Check: a status is one that has completed unless it
// is pending or expected.
func (n contextNode) check() Check {
	if n.Type != "StatusContext" {
		return Check{Name: n.Name, Status: n.Status, Conclusion: n.Conclusion}
	}
	if n.State == "PENDING" || n.State == "EXPECTED" {
		return Check{Name: n.Context, Status: "IN_PROGRESS"}
	}
	return Check{Name: n.Context, Status: "COMPLETED", Conclusion: n.State}
}

// failedNames names the checks that failed, each name once. A cancelled one
// did not fail.
func failedNames(checks []Check) []string {
	var names []string
	for _, c := range checks {
		if c.Status == "COMPLETED" && failedBase[c.Conclusion] && !slices.Contains(names, c.Name) {
			names = append(names, c.Name)
		}
	}
	return names
}

// PullState reads head, draft, mergeable state and check results in one query. It
// fails rather than answer with a part of the checks or with those of another
// commit: a merge is confirmed with it.
func (c *Client) PullState(ctx context.Context, repo string, number int) (PullState, error) {
	type pageInfo struct {
		HasNextPage bool `json:"hasNextPage"`
	}
	type count struct {
		State string `json:"state"`
		Count int    `json:"count"`
	}
	var data struct {
		Repository struct {
			PullRequest *struct {
				State      string `json:"state"`
				HeadRefOid string `json:"headRefOid"`
				IsDraft    bool   `json:"isDraft"`
				Mergeable  string `json:"mergeable"`
				Files      int    `json:"changedFiles"`
				BaseName   string `json:"baseRefName"`
				BaseRef    *struct {
					Target struct {
						Rollup *struct {
							Contexts struct {
								Runs     []count       `json:"checkRunCountsByState"`
								Statuses []count       `json:"statusContextCountsByState"`
								PageInfo pageInfo      `json:"pageInfo"`
								Nodes    []contextNode `json:"nodes"`
							} `json:"contexts"`
						} `json:"statusCheckRollup"`
						Suites actionsSuites `json:"checkSuites"`
					} `json:"target"`
				} `json:"baseRef"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							OID    string `json:"oid"`
							Rollup *struct {
								State    string `json:"state"`
								Contexts struct {
									PageInfo pageInfo      `json:"pageInfo"`
									Nodes    []contextNode `json:"nodes"`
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
	state := PullState{State: p.State, Head: p.HeadRefOid, Draft: p.IsDraft, Mergeable: p.Mergeable, ChangedFiles: p.Files, BaseRef: p.BaseName}
	if p.BaseRef != nil && p.BaseRef.Target.Rollup != nil {
		contexts := p.BaseRef.Target.Rollup.Contexts
		state.BaseChecks = map[string]int{}
		for _, n := range append(contexts.Runs, contexts.Statuses...) {
			state.BaseChecks[n.State] += n.Count
		}
		if !contexts.PageInfo.HasNextPage {
			var checks []Check
			for _, n := range contexts.Nodes {
				checks = append(checks, n.check())
			}
			state.BaseFailed = failedNames(checks)
		}
		p.BaseRef.Target.Suites.count(state.BaseChecks)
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
		state.Checks = append(state.Checks, n.check())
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

// BaseConclusion is baseConclusion of the checks of the base.
func (p PullState) BaseConclusion() string { return baseConclusion(p.BaseChecks) }

// baseConclusion says what the checks of a base, counted by state, show about
// its code. The merge and the reader both judge a base with it. It is
// events.ConclusionFailure with at least one check that failed, whatever the
// others gave, and events.ConclusionSuccess when at least one passed and the
// others passed or were skipped. Else it is empty: a check that was cancelled,
// went stale or still runs shows nothing, and so does a run of a workflow that
// waits or was dropped before it had checks. The combined state of GitHub is no
// help, it calls a commit with a cancelled check a FAILURE.
func baseConclusion(states map[string]int) string {
	success, unknown := false, false
	for state, n := range states {
		if n == 0 {
			continue
		}
		switch {
		case failedBase[state]:
			return events.ConclusionFailure
		case state == "SUCCESS" || state == "NEUTRAL":
			success = true
		case state == "SKIPPED":
		default:
			unknown = true
		}
	}
	if success && !unknown {
		return events.ConclusionSuccess
	}
	return ""
}

// failedBase are the states of a check that make a base red.
var failedBase = map[string]bool{
	"FAILURE": true, "ERROR": true, "TIMED_OUT": true, "STARTUP_FAILURE": true, "ACTION_REQUIRED": true,
}

// PullFacts reads the pull request with PullState and returns what the merge
// judges: state, head, draft, mergeable state and the conclusions of the checks of
// the head and of the base.
func (c *Client) PullFacts(ctx context.Context, repo string, number int) (events.PullState, error) {
	p, err := c.PullState(ctx, repo, number)
	if err != nil {
		return events.PullState{}, err
	}
	return events.PullState{
		State: p.State, Head: p.Head, Draft: p.Draft, Mergeable: p.Mergeable,
		Checks: p.Conclusion(), BaseChecks: p.BaseConclusion(), ChangedFiles: p.ChangedFiles,
		BaseRef:      p.BaseRef,
		FailedChecks: failedNames(p.Checks), BaseFailedChecks: p.BaseFailed,
	}, nil
}

const (
	// workflowDir holds the workflows of a repository. They run with its
	// secrets, so a person merges what changes them.
	workflowDir = ".github/workflows/"
	// maxFiles is how many files of a pull request GitHub lists.
	maxFiles = 3000
	// maxNamed is how many of the workflow files a reason names.
	maxNamed = 3
)

// NeedsPerson says why a person has to merge the pull request, and is empty
// when none has to: it changes, adds, deletes or renames a file below
// .github/workflows/, or more files than GitHub lists. facts is the read the
// merge is judged by. One request per 100 files; GraphQL would answer with
// facts, but does not name the old path of a renamed file.
//
// The list does not say which commit it is of, but each file that is not
// removed does. A list with another commit or another number of files than
// facts is an error, so no merge follows from an older head; from a newer one
// none can, since Merge names the head.
func (c *Client) NeedsPerson(ctx context.Context, repo string, number int, facts events.PullState) (string, error) {
	found, _, why, err := c.workflowChanges(ctx, repo, number, facts)
	if err != nil || why != "" || len(found) == 0 {
		return why, err
	}
	return fmt.Sprintf("pull request #%d changes %s; workflows run with the secrets of the repository, so a person has to merge it",
		number, quotedPaths(found)), nil
}

// PullFiles returns the paths the pull request touches, a renamed file with its
// new and its old one, and of these the ones it takes away: a removed file and
// the old name of a renamed one. Or it says why no whole list of them can be
// had: the pull request changes more files than GitHub lists. A list that cannot be read, or that is not that of
// facts, is an error. It asks for the pages NeedsPerson asked for, which GitHub
// does not count again while they are unchanged.
func (c *Client) PullFiles(ctx context.Context, repo string, number int, facts events.PullState) (files, gone []string, why string, err error) {
	if facts.ChangedFiles > maxFiles {
		return nil, nil, fmt.Sprintf("pull request #%d changes %d files and GitHub lists only %d, so changes of protected paths cannot be ruled out; a person has to merge it",
			number, facts.ChangedFiles, maxFiles), nil
	}
	err = c.changedFiles(ctx, repo, number, facts, func(f changedName) {
		files = append(files, f.Name)
		switch f.Status {
		case "removed":
			gone = append(gone, f.Name)
		case "renamed":
			files, gone = append(files, f.Previous), append(gone, f.Previous)
		}
	})
	if err != nil {
		return nil, nil, "", err
	}
	return files, gone, "", nil
}

// workflowChanges returns the files below .github/workflows/ the pull request
// touches, each once by the name a reason gives it, and left, the old names of
// those renamed from one workflow name to another; or why no list of them can
// be had.
func (c *Client) workflowChanges(ctx context.Context, repo string, number int, facts events.PullState) (found, left []string, why string, err error) {
	if facts.ChangedFiles > maxFiles {
		return nil, nil, fmt.Sprintf("pull request #%d changes %d files and GitHub lists only %d, so changes of workflow files cannot be ruled out; a person has to merge it",
			number, facts.ChangedFiles, maxFiles), nil
	}
	err = c.changedFiles(ctx, repo, number, facts, func(f changedName) {
		moved := f.Status == "renamed" && strings.HasPrefix(f.Previous, workflowDir)
		switch {
		case strings.HasPrefix(f.Name, workflowDir):
			found = append(found, f.Name)
			if moved {
				left = append(left, f.Previous)
			}
		case moved:
			found = append(found, f.Previous)
		}
	})
	if err != nil {
		return nil, nil, "", err
	}
	return found, left, "", nil
}

// MissingPictures says why the pull request may not be merged for its
// pictures, or nothing: it changes a file of the paths and its description
// links none on flow.PicturesBranch, or one looked does not name. More files than GitHub lists count as such a change
// too. The list of files is held to facts like that of NeedsPerson.
func (c *Client) MissingPictures(ctx context.Context, repo string, number int, facts events.PullState, paths, looked []string) (string, string, error) {
	var changed []string
	if facts.ChangedFiles > maxFiles {
		// What is not listed cannot be ruled out: take the first path as changed.
		changed = append(changed, paths[0])
	} else {
		err := c.changedFiles(ctx, repo, number, facts, func(f changedName) {
			changed = append(changed, f.Name)
			if f.Status == "renamed" {
				changed = append(changed, f.Previous)
			}
		})
		if err != nil {
			return "", "", err
		}
	}
	if !slices.ContainsFunc(changed, func(file string) bool { return flow.NeedsPictures(paths, file) }) {
		return "", "", nil
	}
	var pr struct {
		Body string `json:"body"`
	}
	if err := c.get(ctx, repo, "/pulls/{number}", "/pulls/"+strconv.Itoa(number), &pr); err != nil {
		return "", "", err
	}
	reason, why := flow.MissingPictures(repo, number, paths, changed, pr.Body, looked)
	return reason, why, nil
}

// changedName is one file of the list of a pull request.
type changedName struct {
	Name     string `json:"filename"`
	Previous string `json:"previous_filename"`
	Status   string `json:"status"`
	Contents string `json:"contents_url"`
	SHA      string `json:"sha"`
}

// changedFiles reads the files the pull request changes, one request per 100,
// and gives each to use. A list with another commit than the head of facts or
// another number of files is an error.
func (c *Client) changedFiles(ctx context.Context, repo string, number int, facts events.PullState, use func(changedName)) error {
	const route = "/pulls/{number}/files"
	files := 0
	err := c.pages(ctx, repo, route, "/pulls/"+strconv.Itoa(number)+"/files?per_page=100", true, func(body []byte) error {
		var page []changedName
		if err := json.Unmarshal(body, &page); err != nil {
			return err
		}
		files += len(page)
		for _, f := range page {
			// A removed file names a commit of the base.
			if f.Status != "removed" {
				contents, err := url.Parse(f.Contents)
				if err != nil {
					return err
				}
				if ref := contents.Query().Get("ref"); ref != facts.Head {
					return fmt.Errorf("the files of #%d are those of commit %q, not of its head %s", number, ref, facts.Head)
				}
			}
			use(f)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if files != facts.ChangedFiles {
		return fmt.Errorf("github: /repos/{repo}%s: %d files of #%d, which changes %d", route, files, number, facts.ChangedFiles)
	}
	return nil
}

// quotedPaths names the first of the paths for a reason, which becomes a comment: as
// code a name is only text.
func quotedPaths(paths []string) string {
	more := ""
	if n := len(paths) - maxNamed; n > 0 {
		paths, more = paths[:maxNamed], fmt.Sprintf(" and %d more", n)
	}
	quoted := make([]string, len(paths))
	for i, name := range paths {
		quoted[i] = "`" + strings.ReplaceAll(strings.Trim(strconv.Quote(name), `"`), "`", "'") + "`"
	}
	return strings.Join(quoted, ", ") + more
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
