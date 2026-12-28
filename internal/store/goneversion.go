package store

// The items on a version of their flow that partition has no longer. The caller
// says which one is the oldest it still has.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// VersionedItem is an item with its step and the version of its flow.
type VersionedItem struct {
	Ref         ItemRef
	FlowName    string
	FlowVersion int
	Step        string
}

// ItemsBelow returns the items of the repositories, compared without case, that
// are on an earlier version of their flow than the one in oldest, which is by
// the name of the flow. A flow without an entry has none.
func (s *Store) ItemsBelow(ctx context.Context, repos []string, oldest map[string]int) ([]VersionedItem, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	lower := make([]string, len(repos))
	for i, repo := range repos {
		lower[i] = strings.ToLower(repo)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT repo, number, kind, flow_name, flow_version, step FROM items
		WHERE lower(repo) = ANY($1) AND flow_version < ($2::jsonb->>flow_name)::integer
		ORDER BY repo, number, kind`, lower, oldest)
	if err != nil {
		return nil, fmt.Errorf("store: items below a version: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (VersionedItem, error) {
		var i VersionedItem
		err := row.Scan(&i.Ref.Repo, &i.Ref.Number, &i.Ref.Kind, &i.FlowName, &i.FlowVersion, &i.Step)
		return i, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: items below a version: %w", err)
	}
	return items, nil
}

// belowTx returns which of the items are on an earlier version of their flow
// than the oldest one that is worked on.
func (w InWork) belowTx(ctx context.Context, tx pgx.Tx, items []ItemRef) (map[ItemRef]bool, error) {
	below := map[ItemRef]bool{}
	if len(w.Oldest) == 0 || len(items) == 0 {
		return below, nil
	}
	repos, numbers, kinds := make([]string, len(items)), make([]int, len(items)), make([]Kind, len(items))
	for i, item := range items {
		repos[i], numbers[i], kinds[i] = item.Repo, item.Number, item.Kind
	}
	rows, err := tx.Query(ctx, `
		SELECT i.repo, i.number, i.kind FROM items i
		JOIN unnest($1::text[], $2::integer[], $3::text[]) AS q(repo, number, kind)
			ON i.repo = q.repo AND i.number = q.number AND i.kind = q.kind
		WHERE i.flow_version < ($4::jsonb->>i.flow_name)::integer`, repos, numbers, kinds, w.Oldest)
	if err != nil {
		return nil, err
	}
	refs, err := pgx.CollectRows(rows, scanRef)
	for _, ref := range refs {
		below[ref] = true
	}
	return below, err
}

// dropBelow takes the jobs of those items out of the candidates of a claim.
func dropBelow(ctx context.Context, tx pgx.Tx, work InWork, candidates []*candidate) ([]*candidate, error) {
	items := make([]ItemRef, len(candidates))
	for i, c := range candidates {
		items[i] = c.item
	}
	below, err := work.belowTx(ctx, tx, items)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(candidates, func(c *candidate) bool { return below[c.item] }), nil
}

// holdBelowTx says of the waiting jobs of those items that no worker can take
// them.
func holdBelowTx(ctx context.Context, tx pgx.Tx, work InWork, jobs []WaitingJob) error {
	items := make([]ItemRef, len(jobs))
	for i, j := range jobs {
		items[i] = j.Item
	}
	below, err := work.belowTx(ctx, tx, items)
	for i := range jobs {
		jobs[i].takeable = jobs[i].takeable && !below[jobs[i].Item]
	}
	return err
}
