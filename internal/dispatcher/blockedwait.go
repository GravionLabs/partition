package dispatcher

// A handed-over item whose issue is released again and waits only for open
// blockers asks nothing of a person: its label of the handover is removed. When
// that no longer holds, the label is added again. Neither writes a comment. The
// item stays in the step handover until its issue is accepted anew.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// The prefixes of the ids of the two writes. The first one says, as the last
// label write of an item, that its label is removed for its blockers.
const (
	writeBlocked   = "write/blocked/"
	writeUnblocked = "write/unblocked/"
)

// labelWrites are the kinds of the tracker writes that set or remove the label
// of a handover.
var labelWrites = []string{flow.ActionHandover, flow.ActionResume, writeUnmark, writeMark}

// startsAnew reports whether the flow of an item starts it anew when its issue
// is accepted again after it was taken back.
func startsAnew(flows *flow.Registry, name string, version int) bool {
	f, ok := flows.Get(name, version)
	return ok && flow.Subscribed(f, flow.EventItemWithdrawn)
}

// blockedRefs are the issues that wait only for blockers, by ref in lower case.
func blockedRefs(issues []store.BlockedIssue) map[string]bool {
	refs := map[string]bool{}
	for _, i := range issues {
		refs[strings.ToLower(i.Ref.String())] = true
	}
	return refs
}

// followBlockers removes the label of each handover whose issue waits only for
// blockers, and adds it again where that has ended. A repository that was not
// read yet since the start says nothing of what ended.
func (r *waitsFollower) followBlockers(ctx context.Context) error {
	items, err := r.handedOverItems(ctx, nil, nil)
	if err != nil || len(items) == 0 {
		return err
	}
	var repos []string
	for _, i := range items {
		if !slices.Contains(repos, i.Ref.Repo) {
			repos = append(repos, i.Ref.Repo)
		}
	}
	// After the items: an issue leaves this list only once its acceptance is
	// in the log, which followBlocker reads under the lock of the item.
	issues, unread := r.blockedOf(repos)
	blocked := blockedRefs(issues)
	var failed error
	for _, i := range items {
		waits := blocked[strings.ToLower(i.Ref.String())]
		if !waits && slices.Contains(unread, i.Ref.Repo) {
			continue
		}
		if !labelChanges(r.flows, i, waits) {
			continue
		}
		if err := r.followBlocker(ctx, i.Ref, waits); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", i.Ref, err))
		}
	}
	return failed
}

func (r *waitsFollower) handedOverItems(ctx context.Context, tx store.Tx, only *store.ItemRef) ([]store.HandedOverItem, error) {
	return r.store.HandedOverItems(ctx, tx, flow.StepHandover, events.TrackerWrite,
		[]string{events.ItemAccepted, events.ItemWithdrawn, events.ItemClosed}, labelWrites, only)
}

// labelChanges says whether the label of the item is to be removed, for an
// item that waits for blockers, or added again, for one that does not. An item
// whose acceptance stands, whose issue is closed or whose flow version is gone is
// left as it is.
func labelChanges(flows *flow.Registry, i store.HandedOverItem, waits bool) bool {
	removed := strings.HasPrefix(i.LabelWrite, writeBlocked)
	return i.Intake == events.ItemWithdrawn && waits != removed && !flows.Gone(i.FlowName, i.FlowVersion) && startsAnew(flows, i.FlowName, i.FlowVersion)
}

// followBlocker asks for the one write, after another look at the item under
// its lock.
func (r *waitsFollower) followBlocker(ctx context.Context, ref store.ItemRef, waits bool) error {
	return r.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := r.store.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		items, err := r.handedOverItems(ctx, tx, &ref)
		if err != nil || len(items) == 0 || !labelChanges(r.flows, items[0], waits) {
			return err
		}
		all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		prefix, kind := writeUnblocked, writeMark
		if waits {
			prefix, kind = writeBlocked, writeUnmark
		}
		w := write{ID: fmt.Sprintf("%s%s/%d", prefix, ref, all[len(all)-1].Position), Action: flow.Action{Kind: kind}}
		body, err := json.Marshal(w)
		if err != nil {
			return err
		}
		_, _, err = r.store.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: w.ID, Type: events.TrackerWrite, Item: &ref, Payload: body,
		})
		return err
	})
}
