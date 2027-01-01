// What a release of a refine run writes (#514): the title and text of an issue,
// its native blockers, its labels, and the end of the collecting issue.

package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
)

var blockerName = regexp.MustCompile(`^([^#\s]+/[^#\s]+)?#([1-9][0-9]*)$`)

// WriteRefined adds the blockers that are missing and removes none, and then
// writes title and text, so that a blocker GitHub refuses leaves the text
// unwritten. Title and text are written only over the ones the version was made
// from, which is checked before the first and right before the last write; an
// issue that has the new ones already is not written. events.ErrRefineRefused
// says that it can never be written.
func (c *Client) WriteRefined(ctx context.Context, repo string, number int, w events.RefinedWrite) error {
	// The blockers are read first: one that cannot be found must not leave
	// the text written without it.
	var missing []issue
	if len(w.Blockers) > 0 {
		var err error
		if missing, err = c.missingBlockers(ctx, repo, number, w.Blockers); err != nil {
			return err
		}
	}
	w.Title = strings.TrimSpace(w.Title)
	written, err := c.checkRefined(ctx, repo, number, w)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		if err := c.addBlockedBy(ctx, repo, number, missing); err != nil || written {
			return err
		}
		// The blockers took their time.
		if written, err = c.checkRefined(ctx, repo, number, w); err != nil {
			return err
		}
	}
	if written {
		return nil
	}
	err = c.write(ctx, http.MethodPatch, repo, "/issues/{n}", "/issues/"+strconv.Itoa(number),
		map[string]any{"title": w.Title, "body": w.Body})
	if invalid(err) {
		return events.Refused("GitHub refuses its title or text")
	}
	return err
}

// checkRefined reads the issue and refuses one that is not open or has another
// title or text than the write is made for. written says that it has the new
// ones already.
func (c *Client) checkRefined(ctx context.Context, repo string, number int, w events.RefinedWrite) (written bool, err error) {
	i, err := c.issue(ctx, repo, number)
	switch {
	case errors.Is(err, ErrNotFound):
		return false, events.Refused("the issue is gone")
	case err != nil:
		return false, err
	case i.PullRequest != nil:
		return false, events.Refused("it is a pull request")
	case i.repo() != "" && !strings.EqualFold(i.repo(), repo):
		return false, events.Refused("the issue moved")
	case i.State != "open":
		return false, events.Refused("it is closed")
	}
	switch protocol.TextSHA256(i.Title, i.Body) {
	case protocol.TextSHA256(w.Title, w.Body):
		return true, nil
	case w.FromSHA256:
		return false, nil
	}
	return false, events.Refused("its title or text is not the one its version was made from")
}

// AddBlockers adds those of the named blockers that do not block the issue yet
// and removes none. events.ErrRefineRefused says that one can never be added.
func (c *Client) AddBlockers(ctx context.Context, repo string, number int, blockers []string) error {
	if len(blockers) == 0 {
		return nil
	}
	missing, err := c.missingBlockers(ctx, repo, number, blockers)
	if err != nil {
		return err
	}
	return c.addBlockedBy(ctx, repo, number, missing)
}

func (c *Client) addBlockedBy(ctx context.Context, repo string, number int, missing []issue) error {
	for _, b := range missing {
		err := c.post(ctx, repo, "/issues/{n}/dependencies/blocked_by",
			"/issues/"+strconv.Itoa(number)+"/dependencies/blocked_by", map[string]any{"issue_id": b.ID})
		if invalid(err) {
			return events.Refused("GitHub refuses #" + strconv.Itoa(b.Number) + " as its blocker")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// invalid says that GitHub refuses what was written, which a repeat cannot
// change.
func invalid(err error) bool {
	var status *statusError
	return errors.As(err, &status) && status.status == http.StatusUnprocessableEntity
}

// missingBlockers returns the named issues that do not block the issue yet.
func (c *Client) missingBlockers(ctx context.Context, repo string, number int, names []string) ([]issue, error) {
	has, err := list[issue](ctx, c, repo, "/issues/{n}/dependencies/blocked_by",
		"/issues/"+strconv.Itoa(number)+"/dependencies/blocked_by?per_page=100")
	if errors.Is(err, ErrNotFound) {
		return nil, events.Refused("the issue is gone")
	}
	if err != nil {
		return nil, err
	}
	var out []issue
	for _, name := range names {
		m := blockerName.FindStringSubmatch(name)
		if m == nil {
			return nil, events.Refused("its blocker " + strconv.Quote(name) + " names no issue")
		}
		of := m[1]
		if of == "" {
			of = repo
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return nil, events.Refused("its blocker " + strconv.Quote(name) + " names no issue")
		}
		same := func(b issue) bool {
			// A blocker that names no repository is one of this repository.
			in := b.repo()
			if in == "" {
				in = repo
			}
			return b.Number == n && strings.EqualFold(in, of)
		}
		if n == number && strings.EqualFold(of, repo) || slices.ContainsFunc(has, same) || slices.ContainsFunc(out, same) {
			continue
		}
		b, err := c.issue(ctx, of, n)
		if errors.Is(err, ErrNotFound) {
			return nil, events.Refused("its blocker " + name + " is not found")
		}
		if err != nil {
			return nil, err
		}
		if b.PullRequest != nil {
			return nil, events.Refused("its blocker " + name + " is a pull request")
		}
		out = append(out, b)
	}
	return out, nil
}

// RemoveIssueLabels takes those of the labels off the issue that it has and
// returns the ones it keeps. An issue that is gone has none.
func (c *Client) RemoveIssueLabels(ctx context.Context, repo string, number int, names []string) ([]string, error) {
	i, err := c.issue(ctx, repo, number)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, name := range i.labelNames() {
		if !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) }) {
			kept = append(kept, name)
			continue
		}
		_, err := c.installation(ctx, repo, "core", request{
			method: http.MethodDelete, route: "/repos/{repo}/issues/{n}/labels/{name}",
			url:   c.apiURL + "/repos/" + repo + "/issues/" + strconv.Itoa(number) + "/labels/" + url.PathEscape(name),
			scope: scopeIssues,
		})
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	return kept, nil
}

// CloseRefinement closes a collecting issue as completed.
func (c *Client) CloseRefinement(ctx context.Context, repo string, number int) error {
	err := c.write(ctx, http.MethodPatch, repo, "/issues/{n}", "/issues/"+strconv.Itoa(number),
		map[string]any{"state": "closed", "state_reason": "completed"})
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
