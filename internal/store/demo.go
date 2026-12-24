package store

import "context"

// Unused reports whether the database holds no event, no item and no user.
func (s *Store) Unused(ctx context.Context) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var used bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM events) OR EXISTS (SELECT 1 FROM items) OR EXISTS (SELECT 1 FROM users)`).Scan(&used)
	return !used, err
}

// TouchWorkers marks every worker that is not revoked as seen now. Only the
// demo calls it: its workers are invented and report nothing.
func (s *Store) TouchWorkers(ctx context.Context) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE workers SET last_seen = $1 WHERE revoked_at IS NULL`, utc(s.now()))
	return err
}
