package store

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// InWork says how a claim finds the items in work: those of issues that have
// started a session, are in none of the Ended steps and whose last event of the
// two types is Accepted. The store knows neither the steps of a flow nor the
// events of a source, so the caller names them.
type InWork struct {
	// Accepted is the type of the event whose payload has the paths of an item
	// in "paths", Withdrawn the type of the one that takes it back.
	Accepted, Withdrawn string
	// Ended are the steps of an item that is done or with a person.
	Ended []string
}

// candidate is a job a claim may take.
type candidate struct {
	job      int64
	priority int
	// old marks a job in the queue for waitingLongest or longer.
	old   bool
	item  ItemRef
	paths []string
	// overlap is that of paths with the items in work.
	overlap int
}

func scanCandidate(row pgx.CollectableRow) (*candidate, error) {
	c := &candidate{}
	err := row.Scan(&c.job, &c.priority, &c.old, &c.item.Repo, &c.item.Number, &c.item.Kind, &c.paths)
	return c, err
}

// The ranks of the candidates, by which they are compared: twice the job's
// priority, so that the implement jobs of high and of low issues have places of
// their own.
const (
	implementPriority = 3
	highRank          = 2*implementPriority - 1
	lowRank           = 2*taskPriority + 2
)

// orderByPriority turns the priority of each candidate into its rank and orders
// them by it, keeping the order within one rank.
func orderByPriority(ctx context.Context, tx pgx.Tx, candidates []*candidate) error {
	if len(candidates) == 0 {
		return nil
	}
	priorities, err := prioritiesTx(ctx, tx)
	if err != nil {
		return err
	}
	of := map[issueKey]Priority{}
	for _, p := range priorities {
		of[keyOf(p.Ref)] = p.Priority
	}
	for _, c := range candidates {
		implement := c.priority == implementPriority && c.item.Kind == KindIssue
		c.priority *= 2
		if implement {
			switch of[keyOf(c.item)] {
			case PriorityHigh:
				c.priority = highRank
			case PriorityLow:
				c.priority = lowRank
			}
		}
	}
	slices.SortStableFunc(candidates, func(a, b *candidate) int { return cmp.Compare(a.priority, b.priority) })
	return nil
}

// claimLock is the advisory lock of the claims that compare paths.
const claimLock = "claim"

// orderByOverlap puts, among the jobs of one priority that have not waited for
// waitingLongest, those that overlap least with the items in work first. The
// order is otherwise kept. It is computed at the claim because the items in
// work change while a job waits. When a job names paths, claims run one at a
// time until the transaction ends, so two that happen together see each other.
func orderByOverlap(ctx context.Context, tx pgx.Tx, work InWork, candidates []*candidate) error {
	var repos []string
	for _, c := range candidates {
		if len(c.paths) > 0 && !slices.Contains(repos, c.item.Repo) {
			repos = append(repos, c.item.Repo)
		}
	}
	if work.Accepted == "" || len(repos) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, claimLock); err != nil {
		return err
	}
	ended := work.Ended
	if ended == nil {
		ended = []string{}
	}
	rows, err := tx.Query(ctx, `
		SELECT i.repo, i.number, coalesce(a.payload->'paths', '[]')
		FROM items i
		CROSS JOIN LATERAL (
			SELECT e.type, e.payload FROM events e
			WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.type IN ($3, $4)
			ORDER BY e.position DESC LIMIT 1) a
		WHERE i.kind = 'issue' AND i.repo = ANY($1) AND i.step <> ALL($2) AND a.type = $3
		  AND EXISTS (SELECT 1 FROM leases l WHERE l.item_repo = i.repo AND l.item_number = i.number AND l.item_kind = i.kind)`,
		repos, ended, work.Accepted, work.Withdrawn)
	if err != nil {
		return err
	}
	type busy struct {
		item  ItemRef
		paths []string
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (busy, error) {
		var b busy
		err := row.Scan(&b.item.Repo, &b.item.Number, &b.paths)
		return b, err
	})
	if err != nil {
		return err
	}
	for _, c := range candidates {
		for _, b := range items {
			if b.item.Repo == c.item.Repo && b.item != c.item {
				c.overlap = max(c.overlap, overlapOf(c.paths, b.paths))
			}
		}
	}
	weight := func(c *candidate) int {
		if c.old {
			return 0
		}
		return c.overlap
	}
	age := func(c *candidate) int {
		if c.old {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(candidates, func(a, b *candidate) int {
		return cmp.Or(cmp.Compare(a.priority, b.priority), cmp.Compare(age(a), age(b)), cmp.Compare(weight(a), weight(b)))
	})
	return nil
}

// overlapOf is the greatest weight of a pair of paths of the two lists. A pair
// overlaps when one path equals the other or is a folder above it; its weight
// is the number of segments of the shorter one, so a named file or a deep
// folder counts more than a shared one.
func overlapOf(a, b []string) int {
	weight := 0
	for _, x := range a {
		for _, y := range b {
			short, long := segments(x), segments(y)
			if len(short) > len(long) {
				short, long = long, short
			}
			if slices.Equal(short, long[:len(short)]) {
				weight = max(weight, len(short))
			}
		}
	}
	return weight
}

func segments(path string) []string {
	return slices.DeleteFunc(strings.Split(path, "/"), func(s string) bool { return s == "" || s == "." })
}

// SharedPaths returns the paths of a that equal a path of b, are a folder
// above one or lie below one, in the order of a.
func SharedPaths(a, b []string) []string {
	var out []string
	for _, path := range a {
		if overlapOf([]string{path}, b) > 0 {
			out = append(out, path)
		}
	}
	return out
}
