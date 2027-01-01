package github

// The plan label: an open issue that has it asks for a plan (#154). The event
// only says so; the dispatcher starts the task and takes the label back.

import (
	"cmp"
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

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// textHash is the hash of the title and text of an issue.
func textHash(i issue) string { return protocol.TextSHA256(i.Title, i.Body) }

// observePlan appends plan.requested for an open issue with the plan label of
// its repository, under any of its names, unless the last request of the issue
// has the same text and label event. The caller holds the lock of the issue.
func (s *Source) observePlan(ctx context.Context, via Via, repo string, number int, i issue) error {
	ctx, set := s.pin(ctx)
	names := set.PlanLabels(repo)
	at := slices.IndexFunc(names, i.hasLabel)
	if at < 0 || i.State != "open" {
		return nil
	}
	label := names[at]
	// The history goes by both names, also once the old one no longer counts.
	event, _, err := s.client.labelEvent(ctx, repo, number, config.LabelNames(label, false))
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

// swapWindow is how long after a person took one name of a label off an issue
// the adding of another name still goes on with it.
const swapWindow = 10 * time.Minute

// issueEvent is an event of an issue, as far as its labels need it.
type issueEvent struct {
	ID        int64     `json:"id"`
	Event     string    `json:"event"`
	Label     *label    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
	Actor     *author   `json:"actor"`
	App       *viaApp   `json:"performed_via_github_app"`
}

// issueEvents returns the events of an issue, the oldest first.
func (c *Client) issueEvents(ctx context.Context, repo string, number int) ([]issueEvent, error) {
	all, err := list[issueEvent](ctx, c, repo, "/issues/{n}/events", "/issues/"+strconv.Itoa(number)+"/events?per_page=100")
	slices.SortStableFunc(all, func(a, b issueEvent) int { return cmp.Compare(a.ID, b.ID) })
	return all, err
}

// labelEvent returns the id and time of the event of the issue that set the
// label under one of its names and since which the issue has had it, 0 when GitHub names
// none. Adding another name to the label, or exchanging one name for another, is
// the same setting; setting a name again that was taken off is a new one. A
// label renamed on GitHub has no event and its older events keep the old name,
// so a name taken off that no event set is that of the setting so far.
func (c *Client) labelEvent(ctx context.Context, repo string, number int, names []string) (int64, time.Time, error) {
	all, err := c.issueEvents(ctx, repo, number)
	if err != nil {
		return 0, time.Time{}, err
	}
	set := int64(0)
	var setAt time.Time
	on := map[string]bool{}
	// gone is the name a person took off last, while the issue has none.
	var gone string
	var goneAt time.Time
	for _, e := range all {
		if e.Label == nil {
			continue
		}
		name := strings.ToLower(e.Label.Name)
		if !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) }) {
			continue
		}
		switch e.Event {
		case "labeled":
			beside := len(on) > 1 || (len(on) == 1 && !on[name])
			swapped := len(on) == 0 && gone != "" && gone != name && e.CreatedAt.Sub(goneAt) <= swapWindow
			if !beside && !swapped {
				set, setAt = e.ID, e.CreatedAt
			}
			on[name], gone = true, ""
		case "unlabeled":
			if !on[name] {
				clear(on)
			}
			delete(on, name)
			// partition takes the label off once it has planned: what comes
			// after asks anew.
			gone = ""
			if len(on) == 0 {
				own, err := c.own(ctx, e.Actor, e.App)
				if err != nil {
					return 0, time.Time{}, err
				}
				if !own {
					gone, goneAt = name, e.CreatedAt
				}
			}
		}
	}
	return set, setAt, nil
}

// RemovePlanLabel takes the plan label off an issue whose title and text still
// have the hash, under every name the issue has it, and reports whether it did.
// A changed text keeps the label, so the next read asks for a plan of it. An
// issue or label that is gone is no error.
func (c *Client) RemovePlanLabel(ctx context.Context, item store.ItemRef, name, textSHA256 string) (bool, error) {
	i, err := c.issue(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if textHash(i) != textSHA256 {
		return false, nil
	}
	return c.removeLabels(ctx, item, i, config.LabelNames(name, false))
}

// removeLabels takes those of the names off an issue that it has, and reports
// whether it took one off. A label that is gone is no error.
func (c *Client) removeLabels(ctx context.Context, item store.ItemRef, i issue, names []string) (bool, error) {
	removed := false
	for _, name := range names {
		if !i.hasLabel(name) {
			continue
		}
		_, err := c.installation(ctx, item.Repo, "core", request{
			method: http.MethodDelete, route: "/repos/{repo}/issues/{n}/labels/{name}",
			url:   c.apiURL + "/repos/" + item.Repo + "/issues/" + strconv.Itoa(item.Number) + "/labels/" + url.PathEscape(name),
			scope: scopeIssues,
		})
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		removed = true
	}
	return removed, nil
}
