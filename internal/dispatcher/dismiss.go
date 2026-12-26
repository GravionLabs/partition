package dispatcher

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// DismissTask dismisses a failed task for a user: it appends task.dismissed,
// and the task leaves what waits for a person. It has the rights of Resume: the
// repository is granted to the user, who is not switched off. changed is false
// for a task that was dismissed already, by whomever.
func DismissTask(ctx context.Context, s *store.Store, ref store.ItemRef, user string) (changed bool, err error) {
	return dismissTask(ctx, s, ref, taker{by: user})
}

// dismissTask is DismissTask, for who, as resume is Resume.
func dismissTask(ctx context.Context, s *store.Store, ref store.ItemRef, who taker) (changed bool, err error) {
	if ref.Kind != store.KindTask {
		return false, refused(protocol.RefusedNotFailed, "%s is not a task", ref)
	}
	err = s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		changed = false
		if err := s.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		if err := userOn(ctx, s, tx, who.by); err != nil {
			return err
		}
		if !who.every {
			granted, err := s.GrantedTx(ctx, tx, who.by, ref.Repo)
			if err != nil {
				return err
			}
			if !granted {
				return refused(protocol.RefusedNoRight, "%s is not granted to user %q", ref.Repo, who.by)
			}
		}
		item, err := s.GetItemTx(ctx, tx, ref)
		if errors.Is(err, store.ErrNotFound) {
			return refused(protocol.RefusedNoTask, "there is no task %s", ref)
		}
		if err != nil {
			return err
		}
		if who.web && !who.every && item.Owner != "" && item.Owner != who.by {
			return refused(protocol.RefusedNoRight, "%s is a task of user %q, not of %q", ref, item.Owner, who.by)
		}
		if item.Step != flow.StepFailed {
			return refused(protocol.RefusedNotFailed, "%s is not failed; its step is %s", ref, item.Step)
		}
		dismissed := flow.Dismissed{By: who.by}
		if who.web {
			dismissed.Via = flow.ViaWeb
		}
		payload, err := json.Marshal(dismissed)
		if err != nil {
			return err
		}
		_, duplicate, err := s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: "task-dismiss/" + ref.String(),
			Type: flow.EventTaskDismissed, Item: &ref, Payload: payload,
		})
		changed = !duplicate
		return err
	})
	return changed && err == nil, err
}
