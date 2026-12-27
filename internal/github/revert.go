package github

// The revert of a merge: the merged pull request, the pull request that takes
// it back and the issue put back to a person. When a person asks for it, it is
// written with their login (NewPersonClient), like the ready mark. The
// dispatcher calls Revert and PutBack with the app for a red base
// (redrevert.go); Revert then takes the merge token.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// MergedPull is a merged pull request.
type MergedPull struct {
	Number       int
	Title        string
	Commit       string
	MergedAt     time.Time
	Base         string
	Merged       bool
	State        string
	nodeID, repo string
}

// RevertPull is the pull request that takes a merge back.
type RevertPull struct {
	Number int
	URL    string
	// State is open, merged or closed.
	State string
}

// States of a RevertPull.
const (
	RevertOpen   = "open"
	RevertMerged = "merged"
	RevertClosed = "closed"
)

// ConflictError says that GitHub could not revert a merge: the base changed
// the files since. Nothing was written.
type ConflictError struct {
	// Files are those of the pull request that changed on the base since its
	// merge.
	Files []string
	// Cause is what GitHub answered.
	Cause error
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("github: the merge cannot be reverted: changed on the base since: %s (%v)",
		strings.Join(e.Files, ", "), e.Cause)
}

func (e *ConflictError) Unwrap() error { return e.Cause }

const mergedPullQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){
id title state merged mergedAt baseRefName mergeCommit{oid}}}}`

// MergedPull reads a pull request. One that is not merged has no Commit.
func (c *Client) MergedPull(ctx context.Context, repo string, number int) (MergedPull, error) {
	var data struct {
		Repository struct {
			PullRequest *struct {
				ID          string    `json:"id"`
				Title       string    `json:"title"`
				State       string    `json:"state"`
				Merged      bool      `json:"merged"`
				MergedAt    time.Time `json:"mergedAt"`
				BaseRefName string    `json:"baseRefName"`
				MergeCommit *struct {
					OID string `json:"oid"`
				} `json:"mergeCommit"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	owner, name, _ := strings.Cut(repo, "/")
	if err := c.graphql(ctx, repo, "mergedPull", mergedPullQuery,
		map[string]any{"owner": owner, "name": name, "number": number}, &data); err != nil {
		return MergedPull{}, err
	}
	p := data.Repository.PullRequest
	if p == nil {
		return MergedPull{}, fmt.Errorf("github: pull request %s#%d: %w", repo, number, ErrNotFound)
	}
	out := MergedPull{Number: number, Title: p.Title, State: p.State, Merged: p.Merged, MergedAt: p.MergedAt,
		Base: p.BaseRefName, nodeID: p.ID, repo: repo}
	if p.MergeCommit != nil {
		out.Commit = p.MergeCommit.OID
	}
	return out, nil
}

// revertMark starts the body of a revert pull request, so that a second call
// finds it.
func revertMark(pull int) string { return fmt.Sprintf("<!-- partition: revert of #%d -->", pull) }

type restPull struct {
	pull
	HTMLURL  string `json:"html_url"`
	MergeSHA string `json:"merge_commit_sha"`
}

func (p restPull) revert() RevertPull {
	out := RevertPull{Number: p.Number, URL: p.HTMLURL, State: p.State}
	if p.Merged || p.MergedAt != nil {
		out.State = RevertMerged
	}
	return out
}

// RevertOf returns the open or merged pull request that takes m back, among
// the newest 100 into its base, or nil.
func (c *Client) RevertOf(ctx context.Context, m MergedPull) (*RevertPull, error) {
	var pulls []restPull
	if err := c.get(ctx, m.repo, "/pulls", "/pulls?state=all&sort=created&direction=desc&per_page=100&base="+
		url.QueryEscape(m.Base), &pulls); err != nil {
		return nil, err
	}
	for _, p := range pulls {
		// Anyone can open a pull request from a fork and write the mark.
		if !strings.HasPrefix(p.Body, revertMark(m.Number)) || p.fork(m.repo) {
			continue
		}
		if r := p.revert(); r.State != RevertClosed {
			return &r, nil
		}
	}
	return nil, nil
}

// PullOf reads a pull request as far as a revert needs it.
func (c *Client) PullOf(ctx context.Context, repo string, number int) (RevertPull, error) {
	var p restPull
	if err := c.get(ctx, repo, "/pulls/{number}", "/pulls/"+strconv.Itoa(number), &p); err != nil {
		return RevertPull{}, err
	}
	return p.revert(), nil
}

const revertMutation = `mutation($id:ID!,$title:String!,$body:String!){
revertPullRequest(input:{pullRequestId:$id,title:$title,body:$body}){revertPullRequest{number url}}}`

// unlinked keeps a text from referring to an issue: neither GitHub nor the
// reader must take the revert for the delivery of one. A zero-width space
// splits each reference.
func unlinked(text string) string {
	return strings.NewReplacer("#", "#\u200b", "/issues/", "/issues/\u200b").Replace(text)
}

// quoted writes a text as a block of code, which links and closes nothing.
func quoted(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + unlinked(text) + "\n" + fence
}

func issueURL(item store.ItemRef) string {
	return fmt.Sprintf("https://github.com/%s/issues/%d", item.Repo, item.Number)
}

// Revert opens the pull request that takes m back, against its base. Its body
// links the pull request and the issue and has no closing keyword, and GitHub
// names its branch revert-<n>-<branch>, which delivers no item. When GitHub
// answers that it cannot revert, not for a missing permission, and the base
// changed files of m since, the error is a *ConflictError and nothing was
// written. After any other error the pull request may be open.
func (c *Client) Revert(ctx context.Context, m MergedPull, item store.ItemRef, reason string) (RevertPull, error) {
	body := fmt.Sprintf("%s\nTakes back the pull request https://github.com/%s/pull/%d of the issue %s\n\nReason:\n\n%s\n",
		revertMark(m.Number), m.repo, m.Number, issueURL(item), quoted(reason))
	var data struct {
		Revert struct {
			Pull *struct {
				Number int    `json:"number"`
				URL    string `json:"url"`
			} `json:"revertPullRequest"`
		} `json:"revertPullRequest"`
	}
	err := c.graphqlAs(ctx, scopeMerge, m.repo, "revertPullRequest", revertMutation,
		map[string]any{"id": m.nodeID, "title": fmt.Sprintf("revert: take back pull request %d", m.Number), "body": body}, &data)
	if err == nil && data.Revert.Pull == nil {
		err = errors.New("github: revertPullRequest answered without a pull request")
	}
	if err == nil {
		return RevertPull{Number: data.Revert.Pull.Number, URL: data.Revert.Pull.URL, State: RevertOpen}, nil
	}
	var answered *graphqlError
	if !errors.As(err, &answered) || answered.refused() {
		return RevertPull{}, err
	}
	// GitHub does not say which files are in the way.
	files, ferr := c.changedSince(ctx, m)
	if ferr != nil || len(files) == 0 {
		return RevertPull{}, errors.Join(err, ferr)
	}
	return RevertPull{}, &ConflictError{Files: files, Cause: err}
}

type changedFile struct {
	Name     string `json:"filename"`
	Previous string `json:"previous_filename"`
}

// changedSince returns the files of m that the base changed after its merge.
// GitHub compares at most 300 files.
func (c *Client) changedSince(ctx context.Context, m MergedPull) ([]string, error) {
	var compare struct {
		Files []changedFile `json:"files"`
	}
	if err := c.get(ctx, m.repo, "/compare/{base}...{head}",
		"/compare/"+url.PathEscape(m.Commit)+"..."+url.PathEscape(m.Base), &compare); err != nil {
		return nil, err
	}
	since := map[string]bool{}
	for _, f := range compare.Files {
		since[f.Name], since[f.Previous] = true, true
	}
	own, err := list[changedFile](ctx, c, m.repo, "/pulls/{number}/files", "/pulls/"+strconv.Itoa(m.Number)+"/files?per_page=100")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range own {
		for _, name := range []string{f.Name, f.Previous} {
			if name != "" && since[name] && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out, nil
}

// revertedMark starts the comment of a revert, so that a repeat finds it.
func revertedMark(revert int) string {
	return fmt.Sprintf("<!-- partition: reverted by #%d -->", revert)
}

// PutBack gives the issue of an item back to a person: it removes the labels,
// opens the issue again and comments with the reason and the revert pull
// request. The labels go first, so the issue is never open and accepted. What
// holds already is not written.
func (c *Client) PutBack(ctx context.Context, item store.ItemRef, labels []string, revert RevertPull, reason string) error {
	i, err := c.issue(ctx, item.Repo, item.Number)
	if err != nil {
		return err
	}
	if _, err := showOf(item, i); err != nil {
		return err
	}
	n := strconv.Itoa(item.Number)
	for _, l := range labels {
		if !i.hasLabel(l) {
			continue
		}
		_, err := c.installation(ctx, item.Repo, "core", request{
			method: http.MethodDelete, route: "/repos/{repo}/issues/{n}/labels/{name}",
			url:   c.apiURL + "/repos/" + item.Repo + "/issues/" + n + "/labels/" + url.PathEscape(l),
			scope: scopeIssues,
		})
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	if i.State != "open" {
		if err := c.write(ctx, http.MethodPatch, item.Repo, "/issues/{n}", "/issues/"+n,
			map[string]any{"state": "open"}); err != nil {
			return err
		}
	}
	comments, err := list[json.RawMessage](ctx, c, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments?per_page=100")
	if err != nil {
		return err
	}
	for _, raw := range comments {
		var co comment
		if err := json.Unmarshal(raw, &co); err != nil {
			return err
		}
		if strings.HasPrefix(co.Body, revertedMark(revert.Number)) {
			return nil
		}
	}
	return c.post(ctx, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments", map[string]any{
		"body": fmt.Sprintf("%s\nThe merge of this issue is taken back with %s. Look at the text before it is accepted again.\n\nReason:\n\n%s",
			revertedMark(revert.Number), revert.URL, quoted(reason)),
	})
}
