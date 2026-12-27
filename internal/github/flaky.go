package github

// The issue of a flaky check: one open issue per check, found again by a mark
// in its body, with the label bug and nothing that releases it.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const (
	flakyLabel = "bug"
	// flakyCommentEvery is the least time between two comments on the issue of
	// a flaky check.
	flakyCommentEvery = 24 * time.Hour
)

// flakyMark is the mark of the issue and the comments of a check. It holds a
// hash, so no name can end the HTML comment.
func flakyMark(check string) string {
	return fmt.Sprintf("<!-- partition:flaky-check sha256=%x -->", sha256.Sum256([]byte(check)))
}

// ReportFlaky tells the open issue of a check the cases whose commit it does
// not name yet, in one comment and at most one a day. Without an open issue it
// creates one with the label bug when create is set. What the issue and its
// comments hold is read before every write, so a repeated call repeats nothing.
func (c *Client) ReportFlaky(ctx context.Context, repo, check string, cases []events.FlakyCheck, create bool) (events.FlakyIssue, error) {
	var none events.FlakyIssue
	mark := flakyMark(check)
	open, err := c.flakyIssue(ctx, repo, mark)
	if err != nil {
		return none, err
	}
	if open == nil {
		if !create {
			return none, nil
		}
		a, err := c.writeAnswer(ctx, http.MethodPost, repo, "/issues", "/issues", map[string]any{
			"title":  "Flaky check " + events.Code(check),
			"labels": []string{flakyLabel},
			"body": mark + "\nThe check " + events.Code(check) + " failed and later passed on the same commit, " +
				"on more than one commit within 14 days.\n\n" + flakyCases(cases) +
				"\npartition sees only a check that somebody ran again, so this is not every case.\n",
		})
		if err != nil {
			return none, err
		}
		var created struct {
			Number int `json:"number"`
		}
		if err := json.Unmarshal(a.body, &created); err != nil {
			return none, fmt.Errorf("github: the new issue of %s: %w", repo, err)
		}
		return events.FlakyIssue{Number: created.Number}, nil
	}
	found := events.FlakyIssue{Number: open.Number}
	comments, err := c.comments(ctx, repo, open.Number)
	if err != nil {
		return none, err
	}
	named, last := open.Body, time.Time{}
	for _, co := range comments {
		if !strings.Contains(co.Body, mark) {
			continue
		}
		own, err := c.own(ctx, co.User, co.App)
		if err != nil {
			return none, err
		}
		if !own {
			continue
		}
		named += co.Body
		if co.CreatedAt.After(last) {
			last = co.CreatedAt
		}
	}
	cases = slices.DeleteFunc(slices.Clone(cases), func(f events.FlakyCheck) bool { return strings.Contains(named, f.Commit) })
	if len(cases) == 0 {
		return found, nil
	}
	if next := last.Add(flakyCommentEvery); !last.IsZero() && c.now().Before(next) {
		found.Wait = next
		return found, nil
	}
	n := strconv.Itoa(open.Number)
	return found, c.post(ctx, repo, "/issues/{n}/comments", "/issues/"+n+"/comments",
		map[string]any{"body": mark + "\nThe check " + events.Code(check) + " was flaky again.\n\n" + flakyCases(cases)})
}

type markedIssue struct {
	Number      int       `json:"number"`
	Body        string    `json:"body"`
	State       string    `json:"state"`
	PullRequest *struct{} `json:"pull_request"`
	User        *author   `json:"user"`
	App         *viaApp   `json:"performed_via_github_app"`
}

// flakyIssue returns the oldest open issue of the app with the mark, or nil.
// Anybody can write the mark into an issue of their own, so only that of the
// app counts. The label is not asked for: a person may change it.
func (c *Client) flakyIssue(ctx context.Context, repo, mark string) (*markedIssue, error) {
	issues, err := list[markedIssue](ctx, c, repo, "/issues", "/issues?state=open&sort=created&direction=asc&per_page=100")
	if err != nil {
		return nil, err
	}
	for _, i := range issues {
		if i.PullRequest != nil || !strings.Contains(i.Body, mark) {
			continue
		}
		if own, err := c.own(ctx, i.User, i.App); err != nil {
			return nil, err
		} else if own {
			return &i, nil
		}
	}
	return nil, nil
}

// flakyCases lists the commits of the cases with the run that failed.
func flakyCases(cases []events.FlakyCheck) string {
	var b strings.Builder
	for _, f := range cases {
		fmt.Fprintf(&b, "- commit %s of pull request #%d", f.Commit, f.Pull)
		if strings.HasPrefix(f.URL, "https://") && !strings.ContainsAny(f.URL, " \t\r\n<>") {
			fmt.Fprintf(&b, ", [failed run](<%s>)", f.URL)
		}
		b.WriteString("\n")
	}
	return b.String()
}
