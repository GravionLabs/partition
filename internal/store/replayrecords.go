// What a report reads of the items of replay runs (docs/report.md): the report
// of a period leaves them out, the comparison of two runs reads them.

package store

import (
	"context"
	"time"
)

// withoutReplays is the condition of a row that the report of a period counts:
// one that is not of an issue of a replay run. With all it holds for every row.
// repo, number and kind name the columns of the row, with their table: inside
// the condition a bare name could be a column of the replay tables.
func withoutReplays(all bool, repo, number, kind string) string {
	if all {
		return `true`
	}
	return `NOT (` + kind + ` = 'issue' AND ` + ofReplay(repo, number) + `)`
}

// withoutReplayPayload is withoutReplays for an event of no item, whose payload
// names the repository in "repo" and may name an issue in "item".
func withoutReplayPayload(all bool) string {
	if all {
		return `true`
	}
	return `NOT EXISTS (SELECT 1 FROM replay_items ri JOIN replay_runs rr ON rr.name = ri.run
		WHERE lower(rr.repo) = lower(events.payload->>'repo') AND to_jsonb(ri.issue) = events.payload->'item')`
}

// RecordsWithReplays is Records with the items of the replay runs, from which the
// comparison of two runs takes those of each.
func (s *Store) RecordsWithReplays(ctx context.Context, since, until time.Time, repo string, types []string,
	repoSource string, repoTypes, taskTypes []string, reviews ReviewQuery) (Records, error) {
	return s.records(ctx, true, since, until, repo, types, repoSource, repoTypes, taskTypes, reviews)
}
