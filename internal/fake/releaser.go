package fake

import (
	"context"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// AcceptFor appends item.accepted for an item of the user of who released it;
// an empty user names nobody, as an event of before does.
func (t *Tracker) AcceptFor(ctx context.Context, item store.ItemRef, user string) error {
	return t.accept(ctx, item, events.Item{User: user})
}
