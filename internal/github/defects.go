package github

// The reader records which bug issues count and which item each names as the
// cause of its fault. It reads them with REST whatever reads the candidates, so
// an unchanged list costs no quota. The text of an issue is data.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const bugLabel = "bug"

// defectPair is a bug issue and the item it names as the cause, 0 for none.
type defectPair struct{ issue, item int }

// defectState is the last thing the log says about a pair.
type defectState struct {
	standing bool
	position int64
	payload  events.Defect
}

// defects returns the last report or withdrawal of each pair of a repository.
func (s *Source) defects(ctx context.Context, repo string) (map[defectPair]defectState, error) {
	out := map[defectPair]defectState{}
	for _, typ := range []string{events.DefectReported, events.DefectWithdrawn} {
		all, err := s.log.RepoEventsSince(ctx, events.SourceGitHub, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		for _, ev := range all {
			var p events.Defect
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return nil, fmt.Errorf("github: event %s: %w", ev.Key, err)
			}
			pair := defectPair{p.Issue, p.Item}
			if p.Repo == repo && ev.Position > out[pair].position {
				out[pair] = defectState{standing: typ == events.DefectReported, position: ev.Position, payload: p}
			}
		}
	}
	return out, nil
}

// counted gives the causes a bug issue counts with, one 0 when it names none,
// and nothing when it counts no more: without the label, or closed as not
// planned or as a duplicate.
func (i issue) counted() []int {
	if i.PullRequest != nil || !i.hasLabel(bugLabel) || (i.State == "closed" && !i.completed()) {
		return nil
	}
	if causes := parseCausedBy(i.Body); len(causes) > 0 {
		return causes
	}
	return []int{0}
}

// reconcileDefects appends defect.reported and defect.withdrawn for what the
// bug issues of a repository say now.
func (s *Source) reconcileDefects(ctx context.Context, repo string) error {
	// Oldest first: a new issue changes only the last page.
	bugs, err := list[issue](ctx, s.client, repo, "/issues",
		"/issues?state=all&labels="+bugLabel+"&sort=created&direction=asc&per_page=100")
	if errors.Is(err, ErrNotFound) {
		// Issues are switched off: nothing is known, so nothing changes.
		return nil
	}
	if err != nil {
		return fmt.Errorf("bug issues: %w", err)
	}
	defer s.lock(repo, 0)()
	known, err := s.defects(ctx, repo)
	if err != nil {
		return err
	}
	listed := map[int]issue{}
	for _, i := range bugs {
		listed[i.Number] = i
	}
	// An issue the list no longer holds is read again before it is withdrawn:
	// it can move between two pages while they are read.
	var missing []int
	for pair, state := range known {
		if _, ok := listed[pair.issue]; !ok && state.standing && !slices.Contains(missing, pair.issue) {
			missing = append(missing, pair.issue)
		}
	}
	slices.Sort(missing)
	unread := map[int]bool{}
	missingErr := each(missing, func(n int) error {
		i, err := s.client.issue(ctx, repo, n)
		switch {
		case errors.Is(err, ErrNotFound):
		case err != nil:
			unread[n] = true
			return err
		// A transferred issue answers from another repository.
		case i.repo() == "" || strings.EqualFold(i.repo(), repo):
			listed[n] = i
		}
		return nil
	})
	var limit *RateLimitError
	if errors.As(missingErr, &limit) {
		return limit
	}

	order := func(a, b defectPair) int { return cmp.Or(cmp.Compare(a.issue, b.issue), cmp.Compare(a.item, b.item)) }
	for _, pair := range slices.SortedFunc(maps.Keys(known), order) {
		state := known[pair]
		if !state.standing || unread[pair.issue] || slices.Contains(listed[pair.issue].counted(), pair.item) {
			continue
		}
		position, err := s.emitAt(ctx, ViaReader, events.DefectWithdrawn,
			events.DefectWithdrawnKey(repo, pair.issue, pair.item, state.position), nil, state.payload)
		if err != nil {
			return err
		}
		known[pair] = defectState{position: position}
	}
	for _, n := range slices.Sorted(maps.Keys(listed)) {
		i := listed[n]
		for _, item := range i.counted() {
			state := known[defectPair{n, item}]
			if state.standing {
				continue
			}
			if err := s.emit(ctx, ViaReader, events.DefectReported, events.DefectKey(repo, n, item, state.position), nil,
				events.Defect{Repo: repo, Issue: n, Item: item, CreatedAt: i.CreatedAt.UTC()}); err != nil {
				return fmt.Errorf("#%d: %w", n, err)
			}
		}
	}
	return missingErr
}
