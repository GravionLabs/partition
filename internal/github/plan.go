package github

// The plan label: an open issue that has it asks for a plan (#154). The event
// only says so; the dispatcher starts the task and takes the label back.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// textHash is the hash of the title and text of an issue.
func textHash(i issue) string { return protocol.TextSHA256(i.Title, i.Body) }

// observePlan appends plan.requested for an open issue with the plan label of
// its repository, unless the last request of the issue has the same text and
// label event. The caller holds the lock of the issue.
func (s *Source) observePlan(ctx context.Context, via Via, repo string, number int, i issue) error {
	ctx, set := s.pin(ctx)
	label := set.PlanLabel(repo)
	if label == "" || i.State != "open" || !i.hasLabel(label) {
		return nil
	}
	event, err := s.client.labelEvent(ctx, repo, number, label)
	if err != nil {
		return err
	}
	latest, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.PlanRequested)
	if err != nil {
		return err
	}
	// The configured spelling, which the key goes by.
	if name, ok := set.Name(repo); ok {
		repo = name
	}
	plan := events.Plan{Repo: repo, Issue: number, Label: label, TextSHA256: textHash(i), LabelEvent: event}
	after := int64(0)
	if last, ok := latest[number]; ok {
		var before events.Plan
		if err := json.Unmarshal(last.Payload, &before); err != nil {
			return fmt.Errorf("github: event %s: %w", last.Key, err)
		}
		if before.TextSHA256 == plan.TextSHA256 && before.LabelEvent == plan.LabelEvent {
			return nil
		}
		after = last.Position
	}
	return s.emit(ctx, via, events.PlanRequested,
		events.PlanKey(repo, number, plan.TextSHA256, event, after), nil, plan)
}

// labelEvent returns the id of the latest event of the issue that set the
// label, 0 when GitHub names none.
func (c *Client) labelEvent(ctx context.Context, repo string, number int, name string) (int64, error) {
	all, err := list[struct {
		ID    int64  `json:"id"`
		Event string `json:"event"`
		Label *label `json:"label"`
	}](ctx, c, repo, "/issues/{n}/events", "/issues/"+strconv.Itoa(number)+"/events?per_page=100")
	if err != nil {
		return 0, err
	}
	latest := int64(0)
	for _, e := range all {
		if e.Event == "labeled" && e.Label != nil && strings.EqualFold(e.Label.Name, name) {
			latest = max(latest, e.ID)
		}
	}
	return latest, nil
}

// RemovePlanLabel takes the plan label off an issue whose title and text still
// have the hash, and reports whether it did. A changed text keeps the label, so
// the next read asks for a plan of it. An issue or label that is gone is no
// error.
func (c *Client) RemovePlanLabel(ctx context.Context, item store.ItemRef, name, textSHA256 string) (bool, error) {
	i, err := c.issue(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if textHash(i) != textSHA256 || !i.hasLabel(name) {
		return false, nil
	}
	_, err = c.installation(ctx, item.Repo, "core", request{
		method: http.MethodDelete, route: "/repos/{repo}/issues/{n}/labels/{name}",
		url:   c.apiURL + "/repos/" + item.Repo + "/issues/" + strconv.Itoa(item.Number) + "/labels/" + url.PathEscape(name),
		scope: scopeIssues,
	})
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
