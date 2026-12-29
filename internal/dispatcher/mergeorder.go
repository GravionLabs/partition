// The order of merges after a conflict. While the conflict of an item is
// solved, reviewed and checked, a merge of the same files would make a new one
// and all of that would start again. So the item goes first: another merge of
// its repository that changes one of its files waits, for a bounded time.

package dispatcher

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	keyMergeWaits = "waits/"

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

// mergeOrderStore is what the order of merges needs of the store.
type mergeOrderStore interface {
	// ConflictedItems returns the issues of the repository in work with an
	// event of the type conflict since their acceptance, the earliest first
	// conflict first.
	ConflictedItems(ctx context.Context, repo, conflict string, work store.InWork) ([]store.ConflictedItem, error)
}

// mergeOrder holds a merge back behind the item whose conflict it would renew.
type mergeOrder struct {
	store mergeOrderStore
	host  CodeHost
	flows *flow.Registry
	gate  fullGate
	now   func() time.Time
	log   *slog.Logger
	// waiting holds the merges that wait, by the key of their request, under mu.
	mu      *sync.Mutex
	waiting map[string]mergeWait
}

// goFirst returns the items of the repository whose merge comes before that of
// the item.
func (o mergeOrder) goFirst(ctx context.Context, ref store.ItemRef) ([]store.ConflictedItem, error) {
	if ref.Kind != store.KindIssue {
		return nil, nil
	}
	work := InWork()
	work.Oldest = o.flows.Oldest()
	all, err := o.store.ConflictedItems(ctx, ref.Repo, flow.EventConflictSession, work)
	if err != nil {
		return nil, err
	}
	return mergedBefore(all, ref, o.now()), nil
}

// mergedBefore are those of the items, in the order of their first conflict,
// whose merge comes before that of the item: those with a conflict in the last
// conflictFirst. An item with a conflict of its own waits only for those whose
// first conflict was earlier, so no two items wait for each other.
func mergedBefore(all []store.ConflictedItem, ref store.ItemRef, now time.Time) []store.ConflictedItem {
	var before []store.ConflictedItem
	since := now.Add(-conflictFirst)
	for _, c := range all {
		if c.Item == ref {
			break
		}
		if c.Last.After(since) {
			before = append(before, c)
		}
	}
	return before
}

// due returns the merge requests of the item that are to be tried now and
// the items that go first. A request whose issue was taken back, as withdrawn
// says for its position, waits for none: it is refused.
func (o mergeOrder) due(ctx context.Context, ref store.ItemRef, merges []pendingMerge,
	withdrawn func(ctx context.Context, position int64) (bool, error)) ([]pendingMerge, []store.ConflictedItem, error) {
	if len(merges) == 0 {
		return nil, nil, nil
	}
	first, err := o.goFirst(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range merges {
		if len(first) == 0 {
			break
		}
		back, err := withdrawn(ctx, m.Request)
		if err != nil {
			return nil, nil, err
		}
		if back {
			first = nil
		}
	}
	return slices.DeleteFunc(merges, func(m pendingMerge) bool { return o.stillWaits(m.key, first) || o.gate.stillWaits(m.key) }), first, nil
}

// waitsAt reports whether a merge that waited is not to be tried at the time:
// its last read was for the same items, and is recent.
func (w mergeWait) waitsAt(now time.Time, first []store.ConflictedItem) bool {
	return now.Before(w.until) && slices.EqualFunc(w.first, first, func(a, b store.ConflictedItem) bool {
		return a.Item == b.Item && a.Pull == b.Pull && a.Last.Equal(b.Last)
	})
}

// stillWaits is waitsAt of the merge with the key, which it forgets when it is
// to be tried.
func (o mergeOrder) stillWaits(key string, first []store.ConflictedItem) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if w, ok := o.waiting[key]; ok && w.waitsAt(o.now(), first) {
		return true
	}
	delete(o.waiting, key)
	return false
}

// waitsFor returns the first of the items whose pull request changes a file the
// pull request with these facts changes too, nil when none does. What cannot be
// read holds nothing back.
func (o mergeOrder) waitsFor(ctx context.Context, key string, repo string, pull int, facts events.PullState, first []store.ConflictedItem) *store.ConflictedItem {
	if len(first) == 0 {
		return nil
	}
	own, err := o.filesOf(ctx, repo, pull, facts)
	if err != nil {
		o.log.Warn("reading the files of a merge failed", "repo", repo, "pull", pull, "error", err)
		return nil
	}
	for i, c := range first {
		state, err := o.host.PullFacts(ctx, repo, c.Pull)
		if err == nil && state.State != events.StateOpen {
			continue
		}
		var files []string
		if err == nil {
			files, err = o.filesOf(ctx, repo, c.Pull, state)
		}
		if err != nil {
			o.log.Warn("reading the files of a merge failed", "repo", repo, "pull", c.Pull, "error", err)
			continue
		}
		if slices.ContainsFunc(own, func(name string) bool { return slices.Contains(files, name) }) {
			o.mu.Lock()
			o.waiting[key] = mergeWait{first: first, until: o.now().Add(mergeWaitRead)}
			o.mu.Unlock()
			return &first[i]
		}
	}
	return nil
}

func (o mergeOrder) filesOf(ctx context.Context, repo string, pull int, facts events.PullState) ([]string, error) {
	files, _, why, err := o.host.PullFiles(ctx, repo, pull, facts)
	if err == nil && why != "" {
		err = fmt.Errorf("no whole list of files: %s", why)
	}
	return files, err
}
