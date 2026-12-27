package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ItemPull is the pull request of an item.
type ItemPull struct {
	Repo string
	Pull int
}

// HandoverPulls returns the pull request of each issue in the step handover:
// that of the state of the item, else that of its last pull_request event.
// Whether it is still open is for the caller to judge. An item without one is
// left out.
func (s *Store) HandoverPulls(ctx context.Context) ([]ItemPull, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	// The step is flow.StepHandover.
	rows, err := s.pool.Query(ctx, `
		SELECT repo, pull FROM (
			SELECT i.repo, i.number, coalesce(
				nullif((i.state->>'pull')::int, 0),
				(SELECT (e.payload->>'pull')::int FROM events e
					WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind
						AND e.source = $1 AND starts_with(e.type, 'pull_request.')
					ORDER BY e.position DESC LIMIT 1),
				0) AS pull
			FROM items i
			WHERE i.kind = 'issue' AND i.step = 'handover') handed
		WHERE pull > 0
		ORDER BY repo, number`, SourceGitHub)
	if err != nil {
		return nil, fmt.Errorf("store: pull requests of handovers: %w", err)
	}
	pulls, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ItemPull])
	if err != nil {
		return nil, fmt.Errorf("store: pull requests of handovers: %w", err)
	}
	return pulls, nil
}
