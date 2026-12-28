package dispatcher

// What the event log knows and records about a merge that a person takes back
// with partition item revert. The command writes to GitHub with their login.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// ReadyLabel is the label of a ready mark, which a revert takes off besides
// the accept labels: it is the default one.
const ReadyLabel = "ready"

// Merged is the last merge of an item as the log has it.
type Merged struct {
	// Pull is the merged pull request, 0 when no merge stands.
	Pull int
	// position is that of the standing merge, or of the one Reverted took
	// back.
	position int64
	// Reverted is the last revert of the item when no merge came after it.
	Reverted *events.Reverted
}

// LastMerge finds the merge of an item in the log. A merge that was taken back
// does not come back with an event that is seen late.
func LastMerge(ctx context.Context, s *store.Store, ref store.ItemRef) (Merged, error) {
	var out Merged
	all, err := s.EventsAfter(ctx, ref, 0)
	if err != nil {
		return out, err
	}
	takenBack := map[int]bool{}
	mergedAt := map[int]int64{}
	for _, ev := range all {
		github := ev.Source == events.SourceGitHub && ev.Type == events.PullMerged
		dispatcher := ev.Source == store.SourceDispatcher && ev.Type == flow.EventMergeDone
		reverted := ev.Source == store.SourceDispatcher && ev.Type == events.ItemReverted
		switch {
		case github || dispatcher:
			var p struct {
				Pull int `json:"pull"`
			}
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return out, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			if _, seen := mergedAt[p.Pull]; !seen {
				mergedAt[p.Pull] = ev.Position
			}
			if !takenBack[p.Pull] && p.Pull != out.Pull {
				out = Merged{Pull: p.Pull, position: ev.Position}
			}
		case reverted:
			var p events.Reverted
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return out, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			takenBack[p.Pull] = true
			out = Merged{Reverted: &p, position: mergedAt[p.Pull]}
		}
	}
	return out, nil
}

// SharedMerge is an item merged later whose issue names files of the same
// paths.
type SharedMerge struct {
	Item  store.ItemRef
	Pull  int
	Paths []string
}

// MergedSince returns the items of the repository merged after m whose
// Touches: paths are among those of the item, the oldest merge first. An item
// that names no paths shares none.
func MergedSince(ctx context.Context, s *store.Store, ref store.ItemRef, m Merged) ([]SharedMerge, error) {
	own, err := pathsOf(ctx, s, ref)
	if err != nil || len(own) == 0 {
		return nil, err
	}
	merged, err := s.LatestPerSubject(ctx, events.SourceGitHub, ref.Repo, events.PullMerged)
	if err != nil {
		return nil, err
	}
	pulls := make([]int, 0, len(merged))
	for pull, ev := range merged {
		if ev.Position > m.position && ev.Item != nil && *ev.Item != ref {
			pulls = append(pulls, pull)
		}
	}
	slices.SortFunc(pulls, func(a, b int) int { return int(merged[a].Position - merged[b].Position) })
	var out []SharedMerge
	for _, pull := range pulls {
		other := *merged[pull].Item
		paths, err := pathsOf(ctx, s, other)
		if err != nil {
			return nil, err
		}
		if shared := store.SharedPaths(own, paths); len(shared) > 0 {
			out = append(out, SharedMerge{Item: other, Pull: pull, Paths: shared})
		}
	}
	return out, nil
}

// pathsOf are the paths of the last acceptance of an item.
func pathsOf(ctx context.Context, s *store.Store, ref store.ItemRef) ([]string, error) {
	all, err := s.EventsAfter(ctx, ref, 0)
	if err != nil {
		return nil, err
	}
	for _, ev := range slices.Backward(all) {
		if ev.Type != events.ItemAccepted {
			continue
		}
		var p events.Item
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		return p.Paths, nil
	}
	return nil, nil
}

// CanRevert refuses while a session of the item runs or waits: its result
// would be taken for that of a session of the item started anew.
func CanRevert(ctx context.Context, s *store.Store, ref store.ItemRef) error {
	return s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		open, err := s.HasOpenJobTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if open {
			return fmt.Errorf("a session of %s still runs; wait for its end", ref)
		}
		return nil
	})
}

// DropClose ends every close of the issue that is not done, so the dispatcher
// does not close the issue the revert opens again. It comes before that.
func DropClose(ctx context.Context, s *store.Store, ref store.ItemRef) error {
	return s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := s.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		all, err := s.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		var open []string
		for _, ev := range all {
			if ev.Source != store.SourceDispatcher || (ev.Type != events.TrackerWrite && ev.Type != events.TrackerWriteDone) {
				continue
			}
			var w struct {
				ID     string      `json:"id"`
				Kind   string      `json:"kind"`
				Action flow.Action `json:"action"`
			}
			if err := json.Unmarshal(ev.Payload, &w); err != nil {
				return fmt.Errorf("event %d: %w", ev.Position, err)
			}
			switch {
			case ev.Type == events.TrackerWriteDone:
				open = slices.DeleteFunc(open, func(id string) bool { return id == w.ID })
			case w.Action.Kind == writeClose:
				open = append(open, w.ID)
			}
		}
		for _, id := range open {
			payload, err := json.Marshal(map[string]any{"id": id, "kind": writeClose, "dropped": "the merge is taken back"})
			if err != nil {
				return err
			}
			if _, _, err := s.AppendEventTx(ctx, tx, store.NewEvent{
				Source: store.SourceDispatcher, Key: keyWriteDone + id, Type: events.TrackerWriteDone, Item: &ref, Payload: payload,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// RecordRevert appends item.reverted, after which the item starts anew with
// its next acceptance. A standing acceptance is withdrawn first: the reader
// would else accept nothing for the same text, when the issue is released
// again before it read the issue without its labels. A second record of the
// same revert changes nothing.
func RecordRevert(ctx context.Context, s *store.Store, ref store.ItemRef, reverted events.Reverted) error {
	if reverted.Pull <= 0 || reverted.Revert <= 0 {
		return errors.New("a revert needs both pull requests")
	}
	return s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := s.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		all, err := s.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		key := events.RevertedKey(ref, reverted.Revert)
		if slices.ContainsFunc(all, func(e store.Event) bool { return e.Source == store.SourceDispatcher && e.Key == key }) {
			return nil
		}
		for _, ev := range slices.Backward(all) {
			if ev.Source != events.SourceGitHub || (ev.Type != events.ItemAccepted && ev.Type != events.ItemWithdrawn) {
				continue
			}
			if ev.Type == events.ItemAccepted {
				var p events.Item
				if err := json.Unmarshal(ev.Payload, &p); err != nil {
					return fmt.Errorf("event %d: %w", ev.Position, err)
				}
				payload, err := json.Marshal(events.Item{Number: ref.Number, BodySHA256: p.BodySHA256})
				if err != nil {
					return err
				}
				if _, _, err := s.AppendEventTx(ctx, tx, store.NewEvent{
					Source: events.SourceGitHub, Key: events.WithdrawalOf(ev.Key), Type: events.ItemWithdrawn,
					Item: &ref, Payload: payload,
				}); err != nil {
					return err
				}
			}
			break
		}
		payload, err := json.Marshal(reverted)
		if err != nil {
			return err
		}
		_, _, err = s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: key, Type: events.ItemReverted, Item: &ref, Payload: payload,
		})
		return err
	})
}
