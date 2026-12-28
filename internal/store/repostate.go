// What the state says of a repository beside its items: a red base, and a
// release pull request that needs a person nobody could tell.

package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// RedBase is the base of a repository whose newest base event says it is red.
type RedBase struct {
	Repo, Branch, Commit string
	// Since is when the base was seen red.
	Since time.Time
	// URL is that of the first failed check; empty when it has none.
	URL string
}

// UntoldRelease is an open release pull request that needs a person, whose
// comment about it the code host refused for good.
type UntoldRelease struct {
	Repo string
	Pull int
	// Code is that of an events.CommentDropped, Text what the comment would
	// have said.
	Code, Text string
	// Since is when partition stopped to try.
	Since time.Time
}

// The types of the events of a base, events.BaseRed and events.BaseGreen: that
// package imports this one.
const (
	eventBaseRed   = "base.red"
	eventBaseGreen = "base.green"
)

// The type and the code of a comment that was owed to a pull request that is
// closed, events.SyncCommentDropped and events.DroppedClosed.
const (
	eventSyncCommentDropped = "release.sync_comment_dropped"
	droppedClosed           = "closed"
)

// readRepoStateTx reads what the state says of the reader's repositories.
func readRepoStateTx(ctx context.Context, tx pgx.Tx, reader Reader, repoUsers map[string]string, state *State) (err error) {
	var repos []string
	for repo, user := range repoUsers {
		if reader.All || user == reader.User {
			repos = append(repos, repo)
		}
	}
	slices.Sort(repos)
	if state.RedBases, err = readRedBasesTx(ctx, tx, repos); err != nil {
		return err
	}
	markRedBaseWaits(state)
	state.UntoldReleases, err = readUntoldReleasesTx(ctx, tx, repos)
	return err
}

// readRedBasesTx reads which bases of the repositories are red: the newest base
// event of each says it, as LatestPerSubject finds it at subject 0.
func readRedBasesTx(ctx context.Context, tx pgx.Tx, repos []string) ([]RedBase, error) {
	rows, err := tx.Query(ctx, `
		SELECT r.repo, e.payload->>'branch', e.payload->>'commit', e.created_at,
			coalesce(e.payload->'failed_checks'->0->>'url', '')
		FROM unnest($1::text[]) WITH ORDINALITY r(repo, nth)
		CROSS JOIN LATERAL (
			SELECT type, payload, created_at FROM events
			WHERE source = $2 AND item_repo IS NULL AND type IN ($3, $4) AND starts_with(key, r.repo || '#0/')
			ORDER BY position DESC LIMIT 1
		) e
		WHERE e.type = $3
		ORDER BY r.nth`, repos, SourceGitHub, eventBaseRed, eventBaseGreen)
	if err != nil {
		return nil, fmt.Errorf("red bases: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RedBase])
}

// markRedBaseWaits keeps the wait of an item only while the base of its
// repository is red: after base.green the merge is asked for again later.
func markRedBaseWaits(state *State) {
	for n := range state.Items {
		i := &state.Items[n]
		i.WaitsForRedBase = i.WaitsForRedBase && i.Inactive == "" &&
			slices.ContainsFunc(state.RedBases, func(b RedBase) bool { return strings.EqualFold(b.Repo, i.Ref.Repo) })
	}
}

// readUntoldReleasesTx reads the newest dropped comment of each release pull
// request of the repositories. One that was merged, closed or clean since asks
// nothing of a person any more, as for a failed sync task (readSettledTx).
func readUntoldReleasesTx(ctx context.Context, tx pgx.Tx, repos []string) ([]UntoldRelease, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (r.nth, d.pull) r.repo, d.pull, d.code, d.text, d.created_at
		FROM unnest($1::text[]) WITH ORDINALITY r(repo, nth)
		JOIN (
			SELECT position, created_at, lower(payload->>'repo') AS repo, (payload->>'pull')::integer AS pull,
				payload->>'code' AS code, payload->>'text' AS text
			FROM events WHERE source = $2 AND item_repo IS NULL AND type = $3
		) d ON d.repo = lower(r.repo) AND d.code <> $4
		WHERE NOT EXISTS (
			SELECT 1 FROM events e WHERE e.source = $5 AND e.position > d.position
				AND e.type IN ('pull_request.merged', 'pull_request.closed', 'release.clean')
				AND starts_with(lower(e.key), d.repo || '#' || d.pull || '/'))
		ORDER BY r.nth, d.pull, d.position DESC`,
		repos, SourceDispatcher, eventSyncCommentDropped, droppedClosed, SourceGitHub)
	if err != nil {
		return nil, fmt.Errorf("untold releases: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UntoldRelease])
}
