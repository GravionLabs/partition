package github

// The withdrawal of a faulty release as a person asks for it: the version
// before becomes the latest one, the fault gets an issue and the release a
// mark that partition update reads. Like a revert it is written with the login
// of the person (NewPersonClient), never with the app.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
)

// NotWithdrawn says what a withdrawal does not reach.
const NotWithdrawn = "Not withdrawn: installed copies, and whatever the release workflow published elsewhere, such as packages, images and a site."

// PublishedRelease is a release of a repository, as far as a withdrawal needs
// it.
type PublishedRelease struct {
	ID         int64  `json:"id"`
	Tag        string `json:"tag_name"`
	Name       string `json:"name"`
	Body       string `json:"body"`
	URL        string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func (r PublishedRelease) withdrawn() bool {
	_, ok := update.Withdrawal(r.Body)
	return ok
}

// noted: the mark with the note of partition, not one set by hand.
func (r PublishedRelease) noted() bool {
	return r.withdrawn() && strings.Contains(r.Body, update.WithdrawnEnd)
}

// Withdrawal is what a withdrawal finds and what it would write.
type Withdrawal struct {
	Release PublishedRelease
	Version string
	Reason  string
	// Latest is the tag of the latest release now, empty when there is none.
	Latest string
	// Before is the highest release below that can be the latest one, or nil.
	Before *PublishedRelease

	// MakeLatest says that Before becomes the latest release.
	MakeLatest bool
	// MakePrerelease says that the release becomes a pre-release, as there is
	// none before it.
	MakePrerelease bool
	// Issue is the issue of the fault, 0 when one is to be opened.
	Issue int
	// Comment says that Issue gets a comment.
	Comment bool
	// Note says that the release gets the mark and the note.
	Note bool

	repo string
}

// Done reports that nothing is left to write.
func (w *Withdrawal) Done() bool { return !w.MakeLatest && !w.MakePrerelease && !w.Note }

// withdrawalMark starts the issue or comment of a withdrawal, so that a second
// call finds it.
func withdrawalMark(version string) string {
	return fmt.Sprintf("<!-- partition: withdrawal of v%s -->", version)
}

type withdrawalText struct {
	Number      int       `json:"number"`
	Body        string    `json:"body"`
	Association string    `json:"author_association"`
	PullRequest *struct{} `json:"pull_request"`
	User        *struct {
		Login string `json:"login"`
	} `json:"user"`
}

// of: anyone can write the mark, so only that of the login or of someone who
// belongs to the repository counts.
func (t withdrawalText) of(version, login string) bool {
	return strings.HasPrefix(t.Body, withdrawalMark(version)) &&
		(slices.Contains(trusted, t.Association) || (t.User != nil && strings.EqualFold(t.User.Login, login)))
}

// PlanWithdrawal reads what the withdrawal of a version would write and writes
// nothing. issue is the open issue a person names, or 0; login is that of the
// token.
func (rs *Releases) PlanWithdrawal(ctx context.Context, repo, version, reason string, issue int, login string) (*Withdrawal, error) {
	releases, err := list[PublishedRelease](ctx, rs.client, repo, "/releases", "/releases?per_page=100")
	if err != nil {
		return nil, err
	}
	w := &Withdrawal{Version: version, Reason: reason, repo: repo}
	found := false
	for _, r := range releases {
		// A draft may have the tag of a published release.
		if v, err := update.ParseVersion(r.Tag); err == nil && v == version && (!found || w.Release.Draft) {
			w.Release, found = r, true
		}
	}
	switch {
	case !found:
		return nil, fmt.Errorf("%s has no release v%s", repo, version)
	case w.Release.Draft:
		return nil, fmt.Errorf("the release v%s of %s is a draft; nobody has it", version, repo)
	// One without a release before it is a pre-release by its withdrawal.
	case w.Release.Prerelease && !w.Release.withdrawn():
		return nil, fmt.Errorf("the release v%s of %s is a pre-release, which is never the latest one", version, repo)
	}

	var before string
	for _, r := range releases {
		v, err := update.ParseVersion(r.Tag)
		if err != nil || r.Draft || r.Prerelease || r.withdrawn() || update.Compare(v, version) >= 0 {
			continue
		}
		if w.Before == nil || update.Compare(v, before) > 0 {
			w.Before, before = &r, v
		}
	}
	if w.Latest, err = rs.LatestRelease(ctx, repo); err != nil {
		return nil, err
	}
	if w.Latest == w.Release.Tag {
		w.MakeLatest, w.MakePrerelease = w.Before != nil, w.Before == nil
	}
	w.Note = !w.Release.noted()

	switch {
	case !w.Note:
	case issue != 0:
		w.Issue = issue
		item := store.ItemRef{Repo: repo, Number: issue}
		i, err := rs.client.issue(ctx, repo, issue)
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("there is no issue %s", item)
		}
		if err != nil {
			return nil, err
		}
		if _, err := showOf(item, i); err != nil {
			return nil, err
		}
		comments, err := list[withdrawalText](ctx, rs.client, repo, "/issues/{n}/comments",
			"/issues/"+strconv.Itoa(issue)+"/comments?per_page=100")
		if err != nil {
			return nil, err
		}
		w.Comment = !slices.ContainsFunc(comments, func(t withdrawalText) bool { return t.of(version, login) })
		if w.Comment && i.State != "open" {
			return nil, fmt.Errorf("the issue %s is not open", item)
		}
	default:
		// The newest ones: the one of a call that stopped is among them.
		var issues []withdrawalText
		if err := rs.client.get(ctx, repo, "/issues",
			"/issues?state=all&labels="+bugLabel+"&sort=created&direction=desc&per_page=100", &issues); err != nil {
			return nil, err
		}
		for _, t := range issues {
			if t.PullRequest == nil && t.of(version, login) {
				w.Issue = t.Number
				break
			}
		}
	}
	return w, nil
}

// LatestRelease returns the tag of the latest release, empty when there is none.
func (rs *Releases) LatestRelease(ctx context.Context, repo string) (string, error) {
	var latest PublishedRelease
	err := rs.client.get(ctx, repo, "/releases/latest", "/releases/latest", &latest)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return latest.Tag, err
}

// Withdraw writes what w says is missing: first the latest release, then the
// issue, then the release itself. So a release with its note is withdrawn in
// full, and a call that stopped before is finished by a new plan. It sets
// w.Issue when it opens one.
func (rs *Releases) Withdraw(ctx context.Context, w *Withdrawal) error {
	release := func(r PublishedRelease, body map[string]any) error {
		return rs.client.write(ctx, http.MethodPatch, w.repo, "/releases/{id}", "/releases/"+strconv.FormatInt(r.ID, 10), body)
	}
	if w.MakeLatest {
		if err := release(*w.Before, map[string]any{"make_latest": "true"}); err != nil {
			return fmt.Errorf("making %s the latest release: %w", w.Before.Tag, err)
		}
	}
	if w.Note {
		if err := rs.fileWithdrawal(ctx, w); err != nil {
			return fmt.Errorf("writing the issue: %w", err)
		}
	}
	change := map[string]any{}
	if w.Note {
		change["body"] = w.note()
	}
	if w.MakePrerelease {
		change["prerelease"] = true
	}
	if len(change) == 0 {
		return nil
	}
	// Without it GitHub may make the edited release the latest one.
	change["make_latest"] = "false"
	if err := release(w.Release, change); err != nil {
		if w.Issue != 0 {
			return fmt.Errorf("marking the release (a second call with --issue %d finishes): %w", w.Issue, err)
		}
		return fmt.Errorf("marking the release: %w", err)
	}
	return nil
}

func (rs *Releases) fileWithdrawal(ctx context.Context, w *Withdrawal) error {
	if w.Issue != 0 && !w.Comment {
		return nil
	}
	text := fmt.Sprintf("%s\nThe release v%s is withdrawn as faulty: %s\n\n%s\n\n%s\n\n%s\n",
		withdrawalMark(w.Version), w.Version, w.Release.URL, update.ReasonHeading, quoted(w.Reason), NotWithdrawn)
	if w.Issue != 0 {
		return rs.client.post(ctx, w.repo, "/issues/{n}/comments", "/issues/"+strconv.Itoa(w.Issue)+"/comments",
			map[string]any{"body": text})
	}
	data, err := rs.client.writeAnswer(ctx, http.MethodPost, w.repo, "/issues", "/issues", map[string]any{
		"title": fmt.Sprintf("fix: the release v%s is faulty", w.Version), "body": text, "labels": []string{bugLabel},
	})
	if err != nil {
		return err
	}
	var opened struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(data.body, &opened); err != nil || opened.Number == 0 {
		return errors.New("github: /repos/{repo}/issues answered without an issue")
	}
	w.Issue = opened.Number
	return nil
}

// note is the new text of the release: the mark, the note and the text it had.
func (w *Withdrawal) note() string {
	advice := "Do not install it. Whoever has it takes the release with the correction once it is there."
	if w.Before != nil {
		// A code span: a tag is not to link anything.
		advice = fmt.Sprintf("Do not install it. Whoever has it goes back to `%s`, or takes the release with the correction once it is there.", w.Before.Tag)
	}
	old := w.Release.Body
	// A mark set by hand is replaced.
	if rest, ok := strings.CutPrefix(old, update.WithdrawnMark); ok {
		old = strings.TrimLeft(rest, "\r\n")
	}
	return fmt.Sprintf("%s\n**This release is withdrawn as faulty.** %s\nThe fault: %s\n\n%s\n\n%s\n\n%s\n\n%s",
		update.WithdrawnMark, advice, issueURL(store.ItemRef{Repo: w.repo, Number: w.Issue}),
		update.ReasonHeading, quoted(w.Reason), update.WithdrawnEnd, old)
}
