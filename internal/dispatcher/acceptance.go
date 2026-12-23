// What an acceptance task is given: the items merged since a time, from the
// event log.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// AcceptanceSpan is how far back an acceptance looks when none has succeeded.
const AcceptanceSpan = 7 * 24 * time.Hour

// MergedItem is an item whose merge the log has.
type MergedItem struct {
	Number int
	// Title is that of the last acceptance that carried one.
	Title string
	Pull  int
}

// AcceptanceSince is the start of the last acceptance of the repository that
// succeeded, else AcceptanceSpan before now. The start, not the end: what was
// merged while it ran was not at the head it tried.
func AcceptanceSince(ctx context.Context, s *store.Store, repo string, now time.Time) (time.Time, error) {
	at, found, err := s.LastTaskStarted(ctx, repo, flow.KindAcceptance, flow.StepDone, flow.EventTaskRequested)
	if err != nil || found {
		return at, err
	}
	return now.Add(-AcceptanceSpan), nil
}

// MergedItems returns the items of the repository merged at or after since, by
// the dispatcher or a person, without those whose merge was taken back. The
// item whose merge gave the commit is left out: since a commit means after it.
func MergedItems(ctx context.Context, s *store.Store, repo string, since time.Time, commit string) ([]MergedItem, error) {
	all, err := s.IssueEvents(ctx, repo, events.ItemAccepted, events.PullMerged, flow.EventMergeDone, events.ItemReverted)
	if err != nil {
		return nil, err
	}
	type merge struct {
		at     time.Time
		commit string
		gone   bool
	}
	type item struct {
		title  string
		merges map[int]*merge // by pull request
	}
	items := map[int]*item{}
	for _, ev := range all {
		if ev.Item == nil {
			continue
		}
		var p struct {
			Title  string `json:"title"`
			Pull   int    `json:"pull"`
			Commit string `json:"commit"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		it := items[ev.Item.Number]
		if it == nil {
			it = &item{merges: map[int]*merge{}}
			items[ev.Item.Number] = it
		}
		if ev.Type == events.ItemAccepted {
			if p.Title != "" {
				it.title = p.Title
			}
			continue
		}
		m := it.merges[p.Pull]
		if m == nil {
			// The first event of a merge dates it; a later one is it seen again.
			m = &merge{at: ev.Time}
			it.merges[p.Pull] = m
		}
		switch ev.Type {
		case events.ItemReverted:
			m.gone = true
		case flow.EventMergeDone:
			m.commit = p.Commit
		}
	}
	var out []MergedItem
	for _, number := range slices.Sorted(maps.Keys(items)) {
		it := items[number]
		for _, pull := range slices.Sorted(maps.Keys(it.merges)) {
			m := it.merges[pull]
			if m.gone || m.at.Before(since) || (commit != "" && strings.EqualFold(m.commit, commit)) {
				continue
			}
			out = append(out, MergedItem{Number: number, Title: it.title, Pull: pull})
			break
		}
	}
	return out, nil
}

// AcceptanceInput is what the prompt of an acceptance says at {input}. A title
// is data of an issue: it stays on its line.
func AcceptanceInput(since time.Time, merged []MergedItem) string {
	from := since.UTC().Format(time.RFC3339)
	if len(merged) == 0 {
		return "No item was merged since " + from + ". Try the main path of the product."
	}
	var out strings.Builder
	fmt.Fprintf(&out, "The items merged since %s:\n", from)
	for _, m := range merged {
		title := strings.Join(strings.Fields(m.Title), " ")
		if title == "" {
			title = "(the log has no title)"
		}
		fmt.Fprintf(&out, "\n- #%d %q (pull request #%d)", m.Number, title, m.Pull)
	}
	return out.String()
}
