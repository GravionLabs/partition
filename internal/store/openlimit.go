package store

import (
	"context"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// under returns the rules with the pauses that hold: one of new items is a
// limit of 0 for what it covers, whatever limit is set.
func (w InWork) under(pauses Pauses) InWork {
	w.pauses = pauses
	return w
}

// limited reports whether a limit of open items or a pause of new items may
// hold back a job of the repository. Without the rules of the items in work
// nothing is counted, and a pause still holds.
func (w InWork) limited(repo string) bool {
	if _, paused := w.pauses.CoveringNewItems(repo); paused {
		return true
	}
	_, ok := w.Limits[strings.ToLower(repo)]
	return ok && w.Accepted != ""
}

// openItemsBound returns which bound of the items in work keeps a new one from
// its start, a protocol.OpenItems code, given the steps of those in work; empty
// when it may start. An item at the step merging only waits for its merge and
// takes no place of the limit, so that all together are at most twice the
// limit. While the base is red nothing is merged and each takes a place.
func openItemsBound(limit int, steps []string, merging string, baseRed bool) string {
	places := 0
	for _, step := range steps {
		if baseRed || merging == "" || step != merging {
			places++
		}
	}
	switch {
	case places >= limit:
		return protocol.OpenItemsPlaces
	case len(steps) >= 2*limit:
		return protocol.OpenItemsAll
	}
	return ""
}

// hold says what keeps an item from its first session: a pause of new items,
// else the bound of the items in work, a protocol.OpenItems code.
type hold struct {
	paused bool
	bound  string
}

// dropAboveLimit takes the jobs a limit of open items holds back out of the
// candidates of a claim. When there may be one, claims run one at a time until
// the transaction ends, so that two that happen together do not pass the limit.
func dropAboveLimit(ctx context.Context, tx pgx.Tx, work InWork, candidates []*candidate) ([]*candidate, error) {
	items := make([]ItemRef, len(candidates))
	for i, c := range candidates {
		items[i] = c.item
	}
	if !slices.ContainsFunc(items, func(item ItemRef) bool { return work.limited(item.Repo) }) {
		return candidates, nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, claimLock); err != nil {
		return nil, err
	}
	held, err := aboveLimitTx(ctx, tx, work, items)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(candidates, func(c *candidate) bool {
		_, ok := held[c.item]
		return ok
	}), nil
}

// aboveLimitTx returns what keeps items from their first session, by the items
// that are held: issues no session was ever started of, in a repository with a
// pause of new items or at a bound of its items in work, see openItemsBound. An
// item that was started goes on.
func aboveLimitTx(ctx context.Context, tx pgx.Tx, work InWork, items []ItemRef) (map[ItemRef]hold, error) {
	var repos []string
	var numbers []int
	for _, item := range items {
		if item.Kind == KindIssue && work.limited(item.Repo) {
			repos, numbers = append(repos, item.Repo), append(numbers, item.Number)
		}
	}
	held := map[ItemRef]hold{}
	if len(repos) == 0 {
		return held, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT q.repo, q.number FROM unnest($1::text[], $2::integer[]) AS q(repo, number)
		WHERE NOT EXISTS (SELECT 1 FROM leases l
			WHERE l.item_repo = q.repo AND l.item_number = q.number AND l.item_kind = 'issue')`, repos, numbers)
	if err != nil {
		return nil, err
	}
	fresh, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ItemRef, error) {
		item := ItemRef{Kind: KindIssue}
		return item, row.Scan(&item.Repo, &item.Number)
	})
	if err != nil || len(fresh) == 0 {
		return held, err
	}
	fresh = slices.DeleteFunc(fresh, func(item ItemRef) bool {
		_, paused := work.pauses.CoveringNewItems(item.Repo)
		if paused {
			held[item] = hold{paused: true}
		}
		return paused
	})
	if len(fresh) == 0 {
		return held, nil
	}
	slices.Sort(repos)
	repos = slices.Compact(repos)
	open, err := itemsInWorkTx(ctx, tx, work, repos, false)
	if err != nil {
		return nil, err
	}
	steps := map[string][]string{}
	for _, w := range open {
		repo := strings.ToLower(w.item.Repo)
		steps[repo] = append(steps[repo], w.step)
	}
	phases, err := redPhasesTx(ctx, tx, repos)
	if err != nil {
		return nil, err
	}
	for _, item := range fresh {
		repo := strings.ToLower(item.Repo)
		if bound := openItemsBound(work.Limits[repo], steps[repo], work.Merging, phases[item.Repo] != ""); bound != "" {
			held[item] = hold{bound: bound}
		}
	}
	return held, nil
}
