// What takes a failed task off the list of what waits for a person: a newer
// task for the same work, a release pull request that is settled, or a person
// who dismissed it (docs/flow.md, "Failed tasks").

package store

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// The flows whose tasks are about one object, and what names it in the request:
// internal/flow imports this package.
const (
	flowSync   = "sync"
	flowPlan   = "plan"
	flowRefine = "refine"
)

// workOf is what the request r of a task of the item i is about, beside its
// kind and repository: of a sync task the release pull request, which starts its
// cause, of a planning or refine task the issue of its input, else nothing. $2
// to $4 are those flows.
func workOf(i, r string) string {
	return `CASE WHEN ` + i + `.flow_name = $2 THEN split_part(` + r + `.payload->>'cause', '/', 1)
		WHEN ` + i + `.flow_name IN ($3, $4) THEN coalesce(` + r + `.payload->>'input', '')
		ELSE '' END`
}

// readSettledTx says of the failed tasks among these, by their number, why they
// ask nothing of a person anymore. Every reader is told the same: a newer task
// counts whoever may see it, and it is of the same repository.
func readSettledTx(ctx context.Context, tx pgx.Tx, tasks map[int]*TaskState) error {
	var numbers []int
	for _, n := range slices.Sorted(maps.Keys(tasks)) {
		if tasks[n].Step == "failed" {
			numbers = append(numbers, n)
		}
	}
	if len(numbers) == 0 {
		return nil
	}
	// Each query gives a task number and what it says about that task.
	each := func(name string, set func(t *TaskState, value string), query string, args ...any) error {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		var number int
		var value string
		_, err = pgx.ForEachRow(rows, []any{&number, &value}, func() error {
			if t := tasks[number]; t != nil {
				set(t, value)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}

	// A dropped task never started, so it takes over no work. A newer one that
	// failed does: it is listed in the place of this one.
	var failed error
	err := each("overtaken tasks", func(t *TaskState, by string) {
		t.OvertakenBy, failed = strconv.Atoi(by)
	}, `
		SELECT f.number, max(n.number)::text
		FROM items f
		JOIN events fr ON fr.item_repo = f.repo AND fr.item_kind = f.kind AND fr.item_number = f.number AND fr.type = 'task.requested'
		JOIN items n ON n.kind = f.kind AND lower(n.repo) = lower(f.repo) AND n.flow_name = f.flow_name
			AND n.number > f.number AND n.step <> 'dropped'
		JOIN events nr ON nr.item_repo = n.repo AND nr.item_kind = n.kind AND nr.item_number = n.number AND nr.type = 'task.requested'
		WHERE f.kind = 'task' AND f.number = ANY($1) AND `+workOf("f", "fr")+` = `+workOf("n", "nr")+`
		GROUP BY f.number`, numbers, flowSync, flowPlan, flowRefine)
	if err := errors.Join(err, failed); err != nil {
		return err
	}

	err = each("dismissed tasks", func(t *TaskState, by string) { t.DismissedBy = by }, `
		SELECT item_number, `+nameSince("events.payload->>'by'", "events.position")+` FROM events
		WHERE item_kind = 'task' AND item_number = ANY($1) AND source = $2 AND type = 'task.dismissed'`,
		numbers, SourceDispatcher)
	if err != nil {
		return err
	}

	// What the log says of the release pull request after the task was asked
	// for: merged or closed, which no later event of it takes back, or clean, so
	// that the conflict of the task is over. Merged says more than closed, and
	// both more than clean.
	return each("settled sync tasks", func(t *TaskState, typ string) {
		t.Settled = map[string]string{
			"pull_request.merged": "pull_merged", "pull_request.closed": "pull_closed", "release.clean": "pull_clean",
		}[typ]
	}, `
		SELECT DISTINCT ON (f.number) f.number, e.type
		FROM items f
		JOIN events r ON r.item_repo = f.repo AND r.item_kind = f.kind AND r.item_number = f.number AND r.type = 'task.requested'
		JOIN events e ON e.source = $3 AND e.position > r.position
			AND e.type IN ('pull_request.merged', 'pull_request.closed', 'release.clean')
			AND starts_with(lower(e.key), lower(f.repo) || '#' || split_part(r.payload->>'cause', '/', 1) || '/')
		WHERE f.kind = 'task' AND f.number = ANY($1) AND f.flow_name = $2
		ORDER BY f.number, array_position(ARRAY['pull_request.merged', 'pull_request.closed', 'release.clean'], e.type)`,
		numbers, flowSync, SourceGitHub)
}
