// The place of a waiting job is its turn among the jobs of its user a worker
// can take once a slot is free: the order successive claims of a worker that can
// take every one of them would take them in, as long as nothing else starts,
// ends or arrives. It is worked out by the functions of the claim, without its
// locks.

package store

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// place is the turn of a waiting job.
type place struct {
	number int
	// overlaps is the item in work, or at an earlier place, whose overlap put a
	// later job before this one; nil when none did.
	overlaps *ItemRef
}

// placesTx returns the places of the jobs, which the caller knows a worker can
// take once a slot is free. A job of an item with a lease has none: it waits for
// that session, not for a slot.
func placesTx(ctx context.Context, tx pgx.Tx, work InWork, jobs []int64) (map[int64]place, error) {
	out := map[int64]place{}
	if len(jobs) == 0 {
		return out, nil
	}
	queued, err := queuedTx(ctx, tx, `j.id = ANY(@ids) AND NOT `+jobItemLeased, pgx.NamedArgs{"ids": jobs})
	if err != nil {
		return nil, err
	}
	var items []workItem
	if repos := overlapRepos(work, queued); len(repos) > 0 {
		if items, err = itemsInWorkTx(ctx, tx, work, repos, true); err != nil {
			return nil, err
		}
	}
	// A claim orders the jobs of one user.
	byUser := map[string][]*candidate{}
	for _, c := range queued {
		byUser[c.user] = append(byUser[c.user], c)
	}
	for _, queue := range byUser {
		placeQueue(queue, items, out)
	}
	return out, nil
}

// placeQueue gives the jobs of one user their places: it takes the one a claim
// would take, lets its item join the items in work, and goes on with the rest.
// The queue is in the order of queuedTx.
func placeQueue(queue []*candidate, items []workItem, out map[int64]place) {
	joining := map[ItemRef]workItem{}
	for _, w := range items {
		if !w.started {
			joining[w.item] = w
			continue
		}
		for _, c := range queue {
			c.weigh(w)
		}
	}
	for number := 1; len(queue) > 0; number++ {
		// The first of the least, as the stable sort of the claim has it.
		next := slices.MinFunc(queue, compareWithOverlap)
		for _, c := range queue[:slices.Index(queue, next)] {
			c.passed = true
		}
		p := place{number: number}
		if next.passed {
			p.overlaps = &next.overlaps
		}
		out[next.job] = p
		// Another job of the item waits for the session of this one.
		queue = slices.DeleteFunc(queue, func(c *candidate) bool { return c.item == next.item })
		if w, ok := joining[next.item]; ok {
			for _, c := range queue {
				c.weigh(w)
			}
		}
	}
}
