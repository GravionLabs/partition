// The order of merges after a conflict. While the conflict of an item is
// solved, reviewed and checked, a merge of the same files would make a new one
// and all of that would start again. So the item goes first: another merge of
// its repository that changes one of its files waits, for a bounded time.

package dispatcher

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// EventMergeWaits records that a merge that was asked for waits for that
	// of another item; the request stays open.
	EventMergeWaits = "item.merge_waits"
	keyMergeWaits   = "waits/"

	// conflictFirst is how long after its last conflict an item goes first.
	conflictFirst = 30 * time.Minute
	// mergeWaitRead is how long a merge that waits asks GitHub nothing, unless
	// the items that go first change.
	mergeWaitRead = 2 * time.Minute
)

// mergeWait is a merge that waits for that of another item.
type mergeWait struct {
	first []store.ConflictedItem
	until time.Time
}

// mergeWaits is the payload of item.merge_waits.
type mergeWaits struct {
	Request int64  `json:"request"`
	Pull    int    `json:"pull"`
	Head    string `json:"head"`
	// Behind is the item it waits for, as owner/name#number.
	Behind string `json:"behind"`
}

// goFirst returns the items of the repository whose merge comes before that of
// the item: those with a conflict in the last conflictFirst. An item with a
// conflict of its own waits only for those whose first conflict was earlier, so
// no two items wait for each other.
func (r *Reactor) goFirst(ctx context.Context, ref store.ItemRef) ([]store.ConflictedItem, error) {
	if ref.Kind != store.KindIssue {
		return nil, nil
	}
	all, err := r.store.ConflictedItems(ctx, ref.Repo, flow.EventConflictSession, InWork())
	if err != nil {
		return nil, err
	}
	// They are in the order of their first conflict.
	if own := slices.IndexFunc(all, func(c store.ConflictedItem) bool { return c.Item == ref }); own >= 0 {
		all = all[:own]
	}
	since := r.now().Add(-conflictFirst)
	return slices.DeleteFunc(all, func(c store.ConflictedItem) bool { return !c.Last.After(since) }), nil
}

// dueMerges returns the merge requests of the item that are to be tried now and
// the items that go first. A request whose issue was taken back waits for none:
// it is refused.
func (r *Reactor) dueMerges(ctx context.Context, held store.Held, ref store.ItemRef, merges []pendingMerge) ([]pendingMerge, []store.ConflictedItem, error) {
	if len(merges) == 0 {
		return nil, nil, nil
	}
	first, err := r.goFirst(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range merges {
		if len(first) == 0 {
			break
		}
		withdrawn, err := r.withdrawnSince(ctx, held, ref, m.Request)
		if err != nil {
			return nil, nil, err
		}
		if withdrawn {
			first = nil
		}
	}
	return slices.DeleteFunc(merges, func(m pendingMerge) bool { return r.stillWaits(m.key, first) }), first, nil
}

// stillWaits reports whether the merge waited at its last read, for the same
// items, and that read is recent.
func (r *Reactor) stillWaits(key string, first []store.ConflictedItem) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.mergeWaits[key]
	if ok && r.now().Before(w.until) && slices.EqualFunc(w.first, first, func(a, b store.ConflictedItem) bool {
		return a.Item == b.Item && a.Pull == b.Pull && a.Last.Equal(b.Last)
	}) {
		return true
	}
	delete(r.mergeWaits, key)
	return false
}

// waitsFor returns the first of the items whose pull request changes a file the
// pull request with these facts changes too, nil when none does. What cannot be
// read holds nothing back.
func (r *Reactor) waitsFor(ctx context.Context, key string, repo string, pull int, facts events.PullState, first []store.ConflictedItem) *store.ConflictedItem {
	if len(first) == 0 {
		return nil
	}
	own, err := r.filesOf(ctx, repo, pull, facts)
	if err != nil {
		r.log.Warn("reading the files of a merge failed", "repo", repo, "pull", pull, "error", err)
		return nil
	}
	for i, c := range first {
		state, err := r.host.PullFacts(ctx, repo, c.Pull)
		if err == nil && state.State != events.StateOpen {
			continue
		}
		var files []string
		if err == nil {
			files, err = r.filesOf(ctx, repo, c.Pull, state)
		}
		if err != nil {
			r.log.Warn("reading the files of a merge failed", "repo", repo, "pull", c.Pull, "error", err)
			continue
		}
		if slices.ContainsFunc(own, func(name string) bool { return slices.Contains(files, name) }) {
			r.mu.Lock()
			r.mergeWaits[key] = mergeWait{first: first, until: r.now().Add(mergeWaitRead)}
			r.mu.Unlock()
			return &first[i]
		}
	}
	return nil
}

func (r *Reactor) filesOf(ctx context.Context, repo string, pull int, facts events.PullState) ([]string, error) {
	files, _, why, err := r.host.PullFiles(ctx, repo, pull, facts)
	if err == nil && why != "" {
		err = fmt.Errorf("no whole list of files: %s", why)
	}
	return files, err
}
