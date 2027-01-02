// What released issues wait for. The dispatcher reads it of GitHub and keeps it
// in memory only, so it writes each change to the log, where an observation and
// the command that starts one can read it.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// EventIssueWaiting records what a released issue waits for, of no item; an
// event without blockers says that it waits no more.
const EventIssueWaiting = "issue.waiting"

// The states of a blocker.
const (
	blockerHandedOver  = "handed over"
	blockerNotReleased = "not released"
	blockerMergedOpen  = "merged but still open"
	blockerInWork      = "in work"
	blockerBlocked     = "released, waits for blockers itself"
)

type issueWait struct {
	Repo     string    `json:"repo"`
	Number   int       `json:"number"`
	Blockers []blocker `json:"blockers"`
	// position is that of the event that said it.
	position int64
}

type blocker struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	State  string `json:"state"`
}

func waitKey(repo string, number int) string {
	return strings.ToLower(repo) + "#" + strconv.Itoa(number)
}

// waitStore is what the routine of the waits needs of the store.
type waitStore interface {
	repoEventStore
	appendStore
	GetItem(ctx context.Context, ref store.ItemRef) (store.Item, error)
	InTx(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error
	LockItem(ctx context.Context, tx store.Tx, ref store.ItemRef) error
	// HandedOverItems returns the items in the step with their last event of the
	// types in intake and their last write of the kinds; tx may be nil.
	HandedOverItems(ctx context.Context, tx store.Tx, step, writeType string, intake, kinds []string,
		only *store.ItemRef) ([]store.HandedOverItem, error)
	EventsAfterTx(ctx context.Context, tx store.Tx, item store.ItemRef, position int64) ([]store.Event, error)
	AppendEventTx(ctx context.Context, tx store.Tx, ev store.NewEvent) (position int64, duplicate bool, err error)
}

// waitSettings name the repositories whose issues may wait.
type waitSettings interface{ Repositories() []string }

// waitsFollower is the routine of the released issues that wait for blockers.
type waitsFollower struct {
	store    waitStore
	settings func() waitSettings
	flows    *flow.Registry
	// blockedOf is RoutineOptions.BlockedOf, nil without it.
	blockedOf func(repos []string) ([]store.BlockedIssue, []string)
	// waits is what the log last said of each of them, by ref in lower case; nil
	// before it was read.
	waits map[string]issueWait
}

// routine notes the waits and then sets the labels of the handovers that wait or
// no longer do.
func (r *waitsFollower) routine(every time.Duration) routine {
	return routine{name: "waits", every: every, onEvent: true, run: func(ctx context.Context) error {
		if r.blockedOf == nil {
			return nil
		}
		return errors.Join(r.noteWaits(ctx), r.followBlockers(ctx))
	}}
}

// noteWaits writes what changed of the released issues that wait for blockers.
// A repository that was not read yet says nothing of what ended.
func (r *waitsFollower) noteWaits(ctx context.Context) error {
	issues, unread := r.blockedOf(r.settings().Repositories())
	if r.waits == nil {
		logged, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, EventIssueWaiting, time.Time{})
		if err != nil {
			return err
		}
		waits := map[string]issueWait{}
		for _, ev := range logged {
			var w issueWait
			if err := json.Unmarshal(ev.Payload, &w); err != nil {
				return fmt.Errorf("event %d: %w", ev.Position, err)
			}
			w.position = ev.Position
			waits[waitKey(w.Repo, w.Number)] = w
		}
		r.waits = waits
	}
	var next []issueWait
	current := map[string]bool{}
	blocked := blockedRefs(issues)
	for _, i := range issues {
		w := issueWait{Repo: i.Ref.Repo, Number: i.Ref.Number, Blockers: []blocker{}}
		for _, ref := range i.Blockers {
			repo, after, ok := strings.Cut(ref, "#")
			number, err := strconv.Atoi(after)
			if !ok || err != nil {
				continue
			}
			state := blockerBlocked
			if !blocked[strings.ToLower(ref)] {
				if state, err = r.blockerState(ctx, store.ItemRef{Repo: repo, Number: number}); err != nil {
					return err
				}
			}
			w.Blockers = append(w.Blockers, blocker{Repo: repo, Number: number, State: state})
		}
		current[waitKey(w.Repo, w.Number)] = true
		next = append(next, w)
	}
	for key, w := range r.waits {
		unreadRepo := slices.ContainsFunc(unread, func(repo string) bool { return strings.EqualFold(repo, w.Repo) })
		if !current[key] && len(w.Blockers) > 0 && !unreadRepo {
			next = append(next, issueWait{Repo: w.Repo, Number: w.Number, Blockers: []blocker{}})
		}
	}
	for _, w := range next {
		key := waitKey(w.Repo, w.Number)
		last, known := r.waits[key]
		if known && slices.Equal(last.Blockers, w.Blockers) {
			continue
		}
		payload, err := json.Marshal(w)
		if err != nil {
			return err
		}
		// The position of the one before makes a change one event.
		position, _, err := r.store.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Type: EventIssueWaiting, Payload: payload,
			Key: fmt.Sprintf("waiting/%s/%d", key, last.position),
		})
		if err != nil {
			return err
		}
		w.position = position
		r.waits[key] = w
	}
	return nil
}

func (r *waitsFollower) blockerState(ctx context.Context, ref store.ItemRef) (string, error) {
	item, err := r.store.GetItem(ctx, ref)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return blockerNotReleased, nil
	case err != nil:
		return "", err
	}
	switch item.Step {
	case flow.StepHandover:
		return blockerHandedOver, nil
	case flow.StepMerged:
		return blockerMergedOpen, nil
	case flow.StepClosed, flow.StepDone:
		return blockerNotReleased, nil
	}
	return blockerInWork, nil
}

// idleLines are the idle times of the instance that reach into the period, with
// the positions of their events, as an observation of repo is told them.
func idleLines(ctx context.Context, s *store.Store, repo string, since, now time.Time) ([]string, error) {
	var all []store.Event
	for _, typ := range []string{store.EventIdleStarted, store.EventIdleEnded} {
		found, err := s.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	slices.SortFunc(all, func(a, b store.Event) int { return int(a.Position - b.Position) })
	var out []string
	var open *store.Event
	var idle store.Idle
	line := func(end string) {
		// The idle time is of the instance: an item of another repository,
		// which may be another user's, is not named.
		holds := "no item"
		switch {
		case idle.Repo != "" && !strings.EqualFold(idle.Repo, repo):
			holds = "an item of another repository"
		case idle.Repo != "":
			holds = fmt.Sprintf("%s#%d", idle.Repo, idle.Number)
		}
		out = append(out, fmt.Sprintf("- event %d, idle from %s %s; %s held up the most", open.Position,
			idle.Since.UTC().Format(time.RFC3339), end, holds))
	}
	for i := range all {
		ev := &all[i]
		switch ev.Type {
		case store.EventIdleStarted:
			open = ev
			idle = store.Idle{}
			if err := json.Unmarshal(ev.Payload, &idle); err != nil {
				return nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
		case store.EventIdleEnded:
			if open != nil && !ev.Time.Before(since) {
				line(fmt.Sprintf("to %s (event %d)", ev.Time.UTC().Format(time.RFC3339), ev.Position))
			}
			open = nil
		}
	}
	if open != nil && idle.Since.Before(now) {
		line("and still")
	}
	return out, nil
}

// waitingLines are the released issues of a repository that waited for a
// blocker in the period, each with what the log said of its blockers.
func waitingLines(ctx context.Context, s *store.Store, repo string, since, now time.Time) ([]string, error) {
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventIssueWaiting, time.Time{})
	if err != nil {
		return nil, err
	}
	// Of what was said before the period, only the last one of an issue counts,
	// while it still waits.
	before := map[int]string{}
	var within []string
	for _, ev := range all {
		var w issueWait
		if err := json.Unmarshal(ev.Payload, &w); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if !strings.EqualFold(w.Repo, repo) || ev.Time.After(now) {
			continue
		}
		var blockers []string
		for _, b := range w.Blockers {
			blockers = append(blockers, fmt.Sprintf("%s#%d (%s)", b.Repo, b.Number, b.State))
		}
		what := "waits no more"
		if len(blockers) > 0 {
			what = "waits for " + strings.Join(blockers, ", ")
		}
		line := fmt.Sprintf("- event %d, %s, %s#%d %s", ev.Position, ev.Time.UTC().Format(time.RFC3339), w.Repo, w.Number, what)
		switch {
		case !ev.Time.Before(since):
			within = append(within, line)
		case len(blockers) > 0:
			before[w.Number] = line
		default:
			delete(before, w.Number)
		}
	}
	var out []string
	for _, number := range slices.Sorted(maps.Keys(before)) {
		out = append(out, before[number])
	}
	return append(out, within...), nil
}
