// The accepted label: a person accepts an issue by setting it. The source
// records who set it and when the text last changed; the dispatcher decides,
// comments and takes the label off.

package github

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// unknownWait is how long GitHub may take to name the event of a label that is
// set, before the setting counts as one without an event.
const unknownWait = time.Minute

// observeAcceptedLabel appends accepted.labeled for an open issue, or a closed
// collecting issue, with the accepted label of its repository, once per setting of
// the label. A failed read appends nothing. The caller holds the lock of the issue.
func (s *Source) observeAcceptedLabel(ctx context.Context, via Via, repo string, number int, i issue) error {
	ctx, set := s.pin(ctx)
	label := set.AcceptedLabel(repo)
	if label == "" || !i.hasLabel(label) || i.State != "open" && !i.hasLabel(config.RefinementLabel) {
		return nil
	}
	all, err := s.client.issueEvents(ctx, repo, number)
	if err != nil {
		return err
	}
	setting, after := settingOf(all, label)
	// The configured spelling, which the key goes by.
	if name, ok := set.Name(repo); ok {
		repo = name
	}
	out := events.AcceptedLabel{Repo: repo, Issue: number, Label: label, Collecting: i.hasLabel(config.RefinementLabel)}
	if setting == nil {
		out.After = after
	} else {
		out.LabelEvent, out.At = setting.ID, setting.CreatedAt.UTC()
	}
	key := events.AcceptedLabelKey(repo, number, out.LabelEvent, out.After)
	if logged, err := s.log.EventByKey(ctx, events.SourceGitHub, key); err != nil || logged != nil {
		return err
	}
	if setting == nil {
		if !s.staysUnknown(key) {
			return nil
		}
		return s.emit(ctx, via, events.AcceptedLabeled, key, nil, out)
	}
	if out.By, out.ByKind = setter(*setting); out.ByKind == events.SetByPerson {
		if out.WriteAccess, err = s.client.mayWrite(ctx, repo, out.By); err != nil {
			return err
		}
	}
	text, err := s.client.editedText(ctx, repo, number)
	if err != nil {
		return err
	}
	out.TextSHA256, out.BodySHA256 = textHash(text.issue), bodyHash(text.issue.Body)
	out.EditedAt, out.RenamedAt = text.edited.UTC(), text.renamed.UTC()
	return s.emit(ctx, via, events.AcceptedLabeled, key, nil, out)
}

// listAccepted adds to numbers the issues observeAcceptedLabel looks at: the open
// ones with the label, and the closed collecting issues with it.
func (s *Source) listAccepted(ctx context.Context, repo, label string, numbers map[int]bool) error {
	labeled, err := s.listLabeled(ctx, repo, label)
	if err != nil {
		return err
	}
	maps.Copy(numbers, labeled)
	// GitHub lists the issues that have all labels it is asked for.
	over, err := s.client.labeled(ctx, repo, label+","+config.RefinementLabel, "closed")
	if err != nil {
		return err
	}
	for _, i := range over {
		numbers[i.Number] = true
	}
	return nil
}

// staysUnknown reports whether the setting with the key has had no event for
// unknownWait.
func (s *Source) staysUnknown(key string) bool {
	now := s.client.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	since, seen := s.unknownSettings[key]
	if !seen {
		s.unknownSettings[key] = now
		return false
	}
	if now.Sub(since) < unknownWait {
		return false
	}
	delete(s.unknownSettings, key)
	return true
}

// settingOf returns the event since which the issue has had the label, nil when
// none of the events, the oldest first, says so, and the id of the one that last
// took it off.
func settingOf(all []issueEvent, name string) (set *issueEvent, off int64) {
	for _, e := range all {
		if e.Label == nil || !strings.EqualFold(e.Label.Name, name) {
			continue
		}
		switch e.Event {
		case "labeled":
			set = &e
		case "unlabeled":
			set, off = nil, e.ID
		}
	}
	return set, off
}

// setter is who set a label. What a person did through an app counts as done by
// the app.
func setter(e issueEvent) (login, kind string) {
	if e.Actor != nil {
		login = e.Actor.Login
	}
	switch {
	case e.App != nil:
		return login, events.SetByApp
	case login == "" || e.Actor.Type != "User":
		return login, events.SetByBot
	}
	return login, events.SetByPerson
}

// mayWrite reports whether the person with the login may write to the
// repository.
func (c *Client) mayWrite(ctx context.Context, repo, login string) (bool, error) {
	var answer struct {
		Permission string `json:"permission"`
	}
	err := c.get(ctx, repo, "/collaborators/{login}/permission",
		"/collaborators/"+url.PathEscape(login)+"/permission", &answer)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return answer.Permission == "write" || answer.Permission == "admin", nil
}

// editedText is the title and text of an issue and when each was last changed,
// zero for never.
type editedText struct {
	issue           issue
	edited, renamed time.Time
}

const editedTextQuery = `query($owner:String!,$name:String!,$number:Int!){
repository(owner:$owner,name:$name){issue(number:$number){title body lastEditedAt
timelineItems(last:1,itemTypes:[RENAMED_TITLE_EVENT]){nodes{... on RenamedTitleEvent{createdAt}}}}}}`

// editedText reads all of it at once, so that no change lies between a text and
// its time.
func (c *Client) editedText(ctx context.Context, repo string, number int) (editedText, error) {
	var data struct {
		Repository struct {
			Issue *struct {
				Title        string     `json:"title"`
				Body         string     `json:"body"`
				LastEditedAt *time.Time `json:"lastEditedAt"`
				Renames      *struct {
					Nodes []struct {
						CreatedAt time.Time `json:"createdAt"`
					} `json:"nodes"`
				} `json:"timelineItems"`
			} `json:"issue"`
		} `json:"repository"`
	}
	owner, name, _ := strings.Cut(repo, "/")
	if err := c.graphql(ctx, repo, "editedText", editedTextQuery,
		map[string]any{"owner": owner, "name": name, "number": number}, &data); err != nil {
		return editedText{}, err
	}
	i := data.Repository.Issue
	if i == nil || i.Renames == nil {
		return editedText{}, fmt.Errorf("github: graphql editedText: no issue %s#%d in the answer", repo, number)
	}
	out := editedText{issue: issue{Title: i.Title, Body: i.Body}}
	if i.LastEditedAt != nil {
		out.edited = *i.LastEditedAt
	}
	for _, r := range i.Renames.Nodes {
		out.renamed = r.CreatedAt
	}
	return out, nil
}

// SayOfLabel writes a comment whose first line is mark, unless the app wrote one
// with it. An issue that is gone is no error.
func (c *Client) SayOfLabel(ctx context.Context, item store.ItemRef, mark, text string) error {
	comments, err := c.comments(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if said, err := c.ownComment(ctx, comments, mark); err != nil || said {
		return err
	}
	return c.post(ctx, item.Repo, "/issues/{n}/comments", "/issues/"+strconv.Itoa(item.Number)+"/comments",
		map[string]any{"body": mark + "\n" + text})
}

// RemoveAcceptedLabel takes the accepted label off an issue that still has it
// from the label event, 0 for a setting GitHub names no event of: one set anew
// since stays. An issue or label that is gone is no error.
func (c *Client) RemoveAcceptedLabel(ctx context.Context, item store.ItemRef, label string, labelEvent int64) error {
	i, err := c.issue(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil || !i.hasLabel(label) {
		return err
	}
	all, err := c.issueEvents(ctx, item.Repo, item.Number)
	if err != nil {
		return err
	}
	now := int64(0)
	if setting, _ := settingOf(all, label); setting != nil {
		now = setting.ID
	}
	if now != labelEvent {
		return nil
	}
	_, err = c.removeLabels(ctx, item, i, []string{label})
	return err
}
