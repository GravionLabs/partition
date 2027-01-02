package github

// The ready mark as a person sets it, and the answer to whether an issue would
// be accepted. Both use the checks of the reader (tracker.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/store"
)

// ErrChanged says that the issue is no longer the one that was shown.
var ErrChanged = errors.New("github: the title or the text of the issue changed since it was shown; nothing was written")

// Shown is an issue as a person reads it before they mark it.
type Shown struct {
	Title, Body, State string
	Labels             []string
}

func (s Shown) hasLabel(name string) bool {
	return slices.ContainsFunc(s.Labels, func(l string) bool { return strings.EqualFold(l, name) })
}

// SkipLabels returns the labels of the issue that keep it from being accepted:
// the skip labels, and always that of a collecting issue.
func (s Shown) SkipLabels(labels config.Labels) []string {
	all := append(slices.Clone(labels.Skip), config.RefinementLabel)
	return slices.DeleteFunc(all, func(l string) bool { return !s.hasLabel(l) })
}

// Touches returns the paths of the Touches: lines of the issue, as its
// acceptance records them.
func (s Shown) Touches() []string { return parseTouches(s.Body) }

// Marked says what SetReady wrote.
type Marked struct {
	// Comment is "added", "edited", or empty when a mark holds already.
	Comment string
	// Label says that the accept label was added.
	Label bool
}

// Show reads an issue. A pull request and an issue that moved to another
// repository are refused.
func (is *Issues) Show(ctx context.Context, item store.ItemRef) (Shown, error) {
	i, err := is.client.issue(ctx, item.Repo, item.Number)
	if err != nil {
		return Shown{}, err
	}
	return showOf(item, i)
}

func showOf(item store.ItemRef, i issue) (Shown, error) {
	if i.PullRequest != nil {
		return Shown{}, fmt.Errorf("github: %s is a pull request, not an issue", item)
	}
	if i.repo() != "" && !strings.EqualFold(i.repo(), item.Repo) {
		return Shown{}, fmt.Errorf("github: %s moved to %s", item, i.repo())
	}
	return Shown{Title: i.Title, Body: i.Body, State: i.State, Labels: i.labelNames()}, nil
}

// CanWrite reports whether the login of the client may write to the repository.
func (is *Issues) CanWrite(ctx context.Context, repo string) (bool, error) {
	var answer struct {
		Permissions struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	err := is.client.get(ctx, repo, "", "", &answer)
	return answer.Permissions.Push, err
}

// SetReady marks the shown text as ready and adds the accept label, the first of
// accept, unless the issue has it under one of these names. The hash is
// that of the shown text; when the issue has another title or text by now,
// nothing is written and the error is ErrChanged. login is that of the token:
// its own marker comment is edited, unless a marker of somebody else counts
// after it, which an edit would not outrank. What holds already is not written.
func (is *Issues) SetReady(ctx context.Context, item store.ItemRef, shown Shown, accept []string, login string, at time.Time) (Marked, error) {
	var done Marked
	now, err := is.Show(ctx, item)
	if err != nil {
		return done, err
	}
	if now.Title != shown.Title || now.Body != shown.Body {
		return done, ErrChanged
	}
	comments, err := is.client.comments(ctx, item.Repo, item.Number)
	if err != nil {
		return done, err
	}
	counting, err := is.countingMark(ctx, item.Repo, comments, nil)
	if err != nil {
		return done, err
	}
	hash := bodyHash(shown.Body)
	// A later mark of an app with another hash may count for the dispatcher,
	// so only a new comment after it is sure to be the last.
	app := -1
	for i, co := range comments {
		if i > counting && appMark(co) && markedHash(co.Body) != hash {
			app = i
		}
	}
	own := -1
	for i, co := range comments {
		if markedHash(co.Body) != "" && co.User != nil && strings.EqualFold(co.User.Login, login) {
			own = i
		}
	}
	n := strconv.Itoa(item.Number)
	body := map[string]any{"body": fmt.Sprintf("<!-- ready: sha256=%s -->\nReady: accepted on %s with `partition issue ready`.",
		hash, at.UTC().Format(time.DateOnly))}
	switch {
	case app < 0 && counting >= 0 && markedHash(comments[counting].Body) == hash:
	case app < 0 && own >= 0 && own >= counting && markedHash(comments[own].Body) == hash:
		// Written already, and GitHub does not count it: writing it again
		// changes nothing.
	case own > app && own >= counting:
		id := strconv.FormatInt(comments[own].ID, 10)
		if err := is.client.write(ctx, http.MethodPatch, item.Repo, "/issues/comments/{id}", "/issues/comments/"+id, body); err != nil {
			return done, err
		}
		done.Comment = "edited"
	default:
		if err := is.client.post(ctx, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments", body); err != nil {
			return done, err
		}
		done.Comment = "added"
	}
	if label := accept[0]; !slices.ContainsFunc(accept, now.hasLabel) {
		if err := is.client.post(ctx, item.Repo, "/issues/{n}/labels", "/issues/"+n+"/labels",
			map[string]any{"labels": []string{label}}); err != nil {
			return done, err
		}
		done.Label = true
	}
	holds, err := is.markHolds(ctx, item.Repo, item.Number, hash, nil)
	if err != nil {
		return done, err
	}
	if !holds {
		return done, fmt.Errorf("github: the mark of %s on %s does not count: its author must be an owner, member or collaborator with write access", login, item)
	}
	return done, nil
}

// Login returns the login of the token of a person client.
func (is *Issues) Login(ctx context.Context) (string, error) {
	a, err := is.client.send(ctx, request{
		method: http.MethodGet, route: "/user", url: is.client.apiURL + "/user",
		bearer: is.client.person, tokenName: "person", quota: "person/core",
	})
	if err != nil {
		return "", err
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(a.body, &user); err != nil || user.Login == "" {
		return "", errors.New("github: /user: no login in the answer")
	}
	return user.Login, nil
}

// ReasonAppMark is the reason of Readiness that is no verdict: whether a mark
// of an app counts is in the log of the dispatcher, which a person's client
// does not have.
const ReasonAppMark = "mark: the mark for the current text depends on one of an app, which only the dispatcher can judge"

// appMark reports whether the comment is a ready mark of some app.
func appMark(co comment) bool {
	return marker.MatchString(co.Body) && co.User != nil && co.User.Type == "Bot"
}

// markReason says why no mark holds the hash, empty when one of a person does.
func (is *Issues) markReason(ctx context.Context, item store.ItemRef, hash string) (string, error) {
	comments, err := is.client.comments(ctx, item.Repo, item.Number)
	if err != nil {
		return "", err
	}
	i, err := is.countingMark(ctx, item.Repo, comments, nil)
	if err != nil {
		return "", err
	}
	holds := i >= 0 && markedHash(comments[i].Body) == hash
	// A later mark of an app changes the answer if it counts.
	for _, co := range comments[i+1:] {
		if appMark(co) && (markedHash(co.Body) == hash) != holds {
			return ReasonAppMark, nil
		}
	}
	if !holds {
		return "mark: no ready mark holds for the current text", nil
	}
	return "", nil
}

// Readiness returns why the dispatcher would not accept the issue with these
// labels, all reasons at once; none means it would. missing are the parts the
// text lacks, see MissingParts, and uncovered the paths of its tests that
// Touches: leaves out, see UncoveredTests; neither is a reason.
func (is *Issues) Readiness(ctx context.Context, item store.ItemRef, labels config.Labels) (reasons, missing, uncovered []string, err error) {
	i, err := is.client.issue(ctx, item.Repo, item.Number)
	if err != nil {
		return nil, nil, nil, err
	}
	shown, err := showOf(item, i)
	if err != nil {
		return nil, nil, nil, err
	}
	if shown.State != "open" {
		reasons = append(reasons, "closed: the issue is not open")
	}
	if !slices.ContainsFunc(labels.Accepts(), shown.hasLabel) {
		reasons = append(reasons, fmt.Sprintf("label: the accept label %q is missing", labels.Accept))
	}
	for _, l := range shown.SkipLabels(labels) {
		reasons = append(reasons, fmt.Sprintf("skip label: the issue has %q", l))
	}
	mark, err := is.markReason(ctx, item, bodyHash(shown.Body))
	if err != nil {
		return nil, nil, nil, err
	}
	if mark != "" {
		reasons = append(reasons, mark)
	}
	blockers, err := is.openBlockers(ctx, item.Repo, item.Number)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(blockers) > 0 {
		reasons = append(reasons, "blocker: open issues block it: "+strings.Join(blockerRefs(item.Repo, blockers), ", "))
	}
	met, err := is.requirements.requiresMet(ctx, item.Repo, i)
	if err != nil {
		return nil, nil, nil, err
	}
	if !met {
		reasons = append(reasons, "Requires: a Requires: line of the issue or its Feature is not met")
	}
	return reasons, MissingParts(shown.Body), UncoveredTests(shown.Body), nil
}
