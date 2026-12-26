package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// HandedOverItem is an item in the step handover, with what the log says of
// its issue and of its handover label.
type HandedOverItem struct {
	Ref         ItemRef
	FlowName    string
	FlowVersion int
	// Intake is the type of the last event of GitHub among those asked for,
	// empty without one.
	Intake string
	// LabelWrite is the key of the last tracker write of one of the kinds
	// asked for, empty without one.
	LabelWrite string
}

// HandedOverItems returns the items of issues in the step, each with the last
// of the intake events of GitHub and the last tracker write of the dispatcher
// of one of the kinds. With only set, that item alone.
func (s *Store) HandedOverItems(ctx context.Context, tx Tx, step, writeType string, intake, kinds []string,
	only *ItemRef) ([]HandedOverItem, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var repo *string
	var number *int
	if only != nil {
		repo, number = &only.Repo, &only.Number
	}
	query := `
		SELECT i.repo, i.number, i.flow_name, i.flow_version,
			coalesce((SELECT e.type FROM events e
				WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind
					AND e.source = $2 AND e.type = ANY($4::text[])
				ORDER BY e.position DESC LIMIT 1), ''),
			coalesce((SELECT e.key FROM events e
				WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind
					AND e.source = $3 AND e.type = $5 AND e.payload->'action'->>'kind' = ANY($6::text[])
				ORDER BY e.position DESC LIMIT 1), '')
		FROM items i
		WHERE i.kind = 'issue' AND i.step = $1
			AND ($7::text IS NULL OR (i.repo = $7 AND i.number = $8))
		ORDER BY i.repo, i.number`
	args := []any{step, SourceGitHub, SourceDispatcher, intake, writeType, kinds, repo, number}
	var rows pgx.Rows
	var err error
	if tx != nil {
		rows, err = tx.Query(ctx, query, args...)
	} else {
		rows, err = s.pool.Query(ctx, query, args...)
	}
	if err != nil {
		return nil, fmt.Errorf("store: handed over items: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (HandedOverItem, error) {
		i := HandedOverItem{Ref: ItemRef{Kind: KindIssue}}
		err := row.Scan(&i.Ref.Repo, &i.Ref.Number, &i.FlowName, &i.FlowVersion, &i.Intake, &i.LabelWrite)
		return i, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: handed over items: %w", err)
	}
	return items, nil
}
