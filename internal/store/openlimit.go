package store

import (
	"context"
	"slices"
	"strings"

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
	return slices.DeleteFunc(candidates, func(c *candidate) bool { return held[c.item] }), nil
}

// aboveLimitTx returns which of the items the limit of open items of their
// repository or a pause of new items keeps from their first session: issues no
// session was ever started of, in a repository that is paused so or has as many
// items in work as its limit or more. An item that was started goes on.
func aboveLimitTx(ctx context.Context, tx pgx.Tx, work InWork, items []ItemRef) (map[ItemRef]bool, error) {
	var repos []string
	var numbers []int
	for _, item := range items {
		if item.Kind == KindIssue && work.limited(item.Repo) {
			repos, numbers = append(repos, item.Repo), append(numbers, item.Number)
		}
	}
	held := map[ItemRef]bool{}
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
			held[item] = true
		}
		return paused
	})
	if len(fresh) == 0 {
		return held, nil
	}
	slices.Sort(repos)
	open, err := itemsInWorkTx(ctx, tx, work, slices.Compact(repos), false)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, w := range open {
		count[strings.ToLower(w.item.Repo)]++
	}
	for _, item := range fresh {
		repo := strings.ToLower(item.Repo)
		held[item] = count[repo] >= work.Limits[repo]
	}
	return held, nil
}
