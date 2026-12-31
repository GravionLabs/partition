// Whom an item belongs to: each item.accepted says it anew.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// giveToReleaser sets the user of an item at its item.accepted: the one the
// event names, while that user is on and has a grant for the repository, else
// that of the repository. When the item had another user before, its sessions
// are stopped and their late results refused, on a flow that hears of it.
func (r *Reactor) giveToReleaser(ctx context.Context, tx store.Tx, f flow.Flow, policy flow.Policy,
	item *store.Item, before string, ev *store.Event,
) error {
	var accepted events.Item
	if err := json.Unmarshal(ev.Payload, &accepted); err != nil {
		return fmt.Errorf("event %d: %w", ev.Position, err)
	}
	owner := policy.User
	if accepted.User != "" {
		user, why, err := r.store.ReleaserTx(ctx, tx, item.Ref.Repo, accepted.User, store.ReleasedByUser, ev.Position)
		switch {
		case err != nil:
			return err
		case why != "":
			r.log.Warn("the item gets the user of the repository", "item", item.Ref.String(), "releaser", accepted.User, "reason", why)
		default:
			owner = user
		}
	}
	if owner == "" {
		return nil
	}
	item.Owner = owner
	if before == "" || before == owner || !flow.Subscribed(f, flow.EventJobDropped) {
		return nil
	}
	return r.store.CancelJobsTx(ctx, tx, item.Ref)
}
