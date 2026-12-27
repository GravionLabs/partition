// The lock that lets one backup.command run at a time on a database, whoever
// starts it.

package store

import (
	"context"
	"errors"
	"fmt"
)

// backupLock is the name of the advisory lock of a run of backup.command.
const backupLock = "backup"

// ErrBackupRunning says that another one holds the lock of the backups.
var ErrBackupRunning = errors.New("another backup of this database runs")

// HoldBackup takes the lock of the backups on a connection of its own and
// holds it until release is called. With wait it waits for another holder
// until ctx ends, else it returns ErrBackupRunning at once.
func (s *Store) HoldBackup(ctx context.Context, wait bool) (release func(), err error) {
	pooled, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: lock of the backups: %w", err)
	}
	// A run may take an hour: the connection leaves the pool, so that it takes
	// none of its places from what goes on serving.
	conn := pooled.Hijack()
	held := true
	if wait {
		_, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, backupLock)
	} else {
		tryCtx, cancel := s.bound(ctx)
		defer cancel()
		err = conn.QueryRow(tryCtx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, backupLock).Scan(&held)
	}
	closeConn := func() {
		closeCtx, cancel := s.bound(context.Background())
		defer cancel()
		_ = conn.Close(closeCtx)
	}
	if err != nil {
		closeConn()
		return nil, fmt.Errorf("store: lock of the backups: %w", err)
	}
	if !held {
		closeConn()
		return nil, ErrBackupRunning
	}
	return func() {
		// Also when the context of the run has ended. Unlocked before the
		// close, which the server may see only later; a failed unlock is made
		// good by the close.
		unlockCtx, cancel := s.bound(context.Background())
		defer cancel()
		_, _ = conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, backupLock)
		closeConn()
	}, nil
}
