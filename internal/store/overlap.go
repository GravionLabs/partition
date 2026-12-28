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
	// Merging is the step of an item that only waits for its merge: it takes no
	// place of Limits, see openItemsBound. Empty when there is none.
	Merging string
	// Oldest is, by name of a flow, the lowest version that is worked on. An
	// item on an earlier one is not in work, and none of its jobs is given out.
	Oldest map[string]int
	// Limits is, by repository in lower case, how many items may be in work,
	// without those at Merging, before no session of a new one is given out; 0
	// starts none. All in work are at most twice as many. A repository without an
	// entry has no limit.
	Limits map[string]int
	// pauses are those that hold, see under.
	pauses Pauses
}

// candidate is a job a claim may take.
type candidate struct {
	job      int64
	user     string
	priority int
	// old marks a job in the queue for overlapLongest or longer.
	old   bool
	item  ItemRef
	paths []string
	// overlap is that of paths with the items in work, and overlaps the first
	// item it has that weight with.
	overlap  int
	overlaps ItemRef
	// split holds paths as segments.
	split pathSet
	// passed says that the overlap put a later job before this one.
	passed bool
}

func scanCandidate(row pgx.CollectableRow) (*candidate, error) {
	c := &candidate{}
	err := row.Scan(&c.job, &c.user, &c.priority, &c.old, &c.item.Repo, &c.item.Number, &c.item.Kind, &c.paths)
	c.split = splitPaths(c.paths)
	return c, err
}

// queuedTx returns the waiting jobs that match the condition on j, in the order
// without the overlap: the sessions that try a release candidate first, then
// those of the repair of a red base, then by
// their rank and, within one, by whether they waited for
// waitingLongest, how many issues wait for them and their age. The claim and the
// places of the read side both order the jobs with it.
func queuedTx(ctx context.Context, tx pgx.Tx, where string, args pgx.NamedArgs) ([]*candidate, error) {
	args["kind"], args["longest"], args["task"], args["aged"] = JobKind, waitingLongest, taskPriority, agedTaskPriority
	args["overlap_longest"] = overlapLongest
	args["candidate_role"], args["ahead"] = candidateRole, candidatePriority
	rows, err := tx.Query(ctx, `
		SELECT j.id, j.args->>'user',
			CASE WHEN j.args->'session'->>'role' = @candidate_role AND `+jobItemKind+` = 'task' THEN @ahead::smallint
				WHEN j.priority = @task AND `+jobItemKind+` = 'task' AND j.scheduled_at <= now() - @longest::interval
				THEN @aged::smallint ELSE j.priority END AS priority,
			-- The queue time is that of the database, which River sets too.
			j.scheduled_at <= now() - @overlap_longest::interval,
			j.args->>'repo', (j.args->>'number')::integer, `+jobItemKind+`,
			coalesce(j.args->'paths', '[]')
		FROM river_job j
		WHERE j.kind = @kind AND j.state = 'available' AND `+where+`
		ORDER BY priority,
			CASE WHEN j.scheduled_at <= now() - @longest::interval THEN 0 ELSE 1 END,
			CASE WHEN j.scheduled_at <= now() - @longest::interval THEN 0
				ELSE coalesce((j.args->>'waiting')::integer, 0) END DESC,
			j.scheduled_at, j.id`, args)
	if err != nil {
		return nil, err
	}
	candidates, err := pgx.CollectRows(rows, scanCandidate)
	if err != nil {
		return nil, err
	}
	return candidates, orderByPriority(ctx, tx, candidates)
}

// The ranks of the candidates, by which they are compared: twice the job's
// priority, so that the implement jobs of high and of low issues have places of
// their own. The session that tries a release candidate has the rank 0, before
// all of them, and every session of the repair of a red base the rank 1.
const (
	implementPriority = 3
	repairRank        = 2*candidatePriority + 1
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
	var repos []string
	for _, c := range candidates {
		if c.item.Kind == KindIssue && !slices.Contains(repos, c.item.Repo) {
			repos = append(repos, c.item.Repo)
		}
	}
	repairs, err := redRepairsTx(ctx, tx, repos)
	if err != nil {
		return err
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
		if c.item.Kind == KindIssue && repairs[keyOf(c.item)] {
			c.priority = repairRank
		}
	}
	slices.SortStableFunc(candidates, func(a, b *candidate) int { return cmp.Compare(a.priority, b.priority) })
	return nil
}

// claimLock is the advisory lock of the claims that compare paths.
const claimLock = "claim"

// orderByOverlap puts, among the jobs of one priority that have not waited for
// overlapLongest, those that overlap least with the items in work first. The
// order is otherwise kept. It is computed at the claim because the items in
// work change while a job waits. When a job names paths, claims run one at a
// time until the transaction ends, so two that happen together see each other.
func orderByOverlap(ctx context.Context, tx pgx.Tx, work InWork, candidates []*candidate) error {
	repos := overlapRepos(work, candidates)
	if len(repos) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, claimLock); err != nil {
		return err
	}
	items, err := itemsInWorkTx(ctx, tx, work, repos, false)
	if err != nil {
		return err
	}
	for _, c := range candidates {
		for _, item := range items {
			c.weigh(item)
		}
	}
	slices.SortStableFunc(candidates, compareWithOverlap)
	return nil
}

// overlapRepos returns the repositories in which paths are compared: those of
// the candidates that name paths, none without the rules of the items in work.
func overlapRepos(work InWork, candidates []*candidate) []string {
	var repos []string
	for _, c := range candidates {
		if work.Accepted != "" && len(c.paths) > 0 && !slices.Contains(repos, c.item.Repo) {
			repos = append(repos, c.item.Repo)
		}
	}
	return repos
}

// workItem is an item with paths that is in work, or, not yet started, would
// be with its first lease.
type workItem struct {
	item    ItemRef
	step    string
	paths   pathSet
	started bool
}

// itemsInWorkTx returns the items in work of the repositories, ordered by
// repository and number; with unstarted also those no session was started of.
func itemsInWorkTx(ctx context.Context, tx pgx.Tx, work InWork, repos []string, unstarted bool) ([]workItem, error) {
	ended := work.Ended
	if ended == nil {
		ended = []string{}
	}
	const leased = `EXISTS (SELECT 1 FROM leases l WHERE l.item_repo = i.repo AND l.item_number = i.number AND l.item_kind = i.kind)`
	rows, err := tx.Query(ctx, `
		SELECT i.repo, i.number, i.step, coalesce(a.payload->'paths', '[]'), `+leased+`
		FROM items i
		CROSS JOIN LATERAL (
			SELECT e.type, e.payload FROM events e
			WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.type IN ($3, $4)
			ORDER BY e.position DESC LIMIT 1) a
		WHERE i.kind = 'issue' AND i.repo = ANY($1) AND i.step <> ALL($2) AND a.type = $3
		  AND i.flow_version >= coalesce(($6::jsonb->>i.flow_name)::integer, 0)
		  AND ($5 OR `+leased+`)
		ORDER BY i.repo, i.number`,
		repos, ended, work.Accepted, work.Withdrawn, unstarted, work.Oldest)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (workItem, error) {
		var w workItem
		var paths []string
		err := row.Scan(&w.item.Repo, &w.item.Number, &w.step, &paths, &w.started)
		w.paths = splitPaths(paths)
		return w, err
	})
}

// weigh raises the overlap of the candidate to that with an item in work.
func (c *candidate) weigh(w workItem) {
	if w.item.Repo != c.item.Repo || w.item == c.item {
		return
	}
	if weight := c.split.overlap(w.paths); weight > c.overlap {
		c.overlap, c.overlaps = weight, w.item
	}
}

// compareWithOverlap orders two candidates of which the overlap is weighed: by
// rank, then those that waited for overlapLongest, then the lesser overlap,
// which does not count for those.
func compareWithOverlap(a, b *candidate) int {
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
	return cmp.Or(cmp.Compare(a.priority, b.priority), cmp.Compare(age(a), age(b)), cmp.Compare(weight(a), weight(b)))
}

// overlapOf is the greatest weight of a pair of paths of the two lists. A pair
// overlaps when one path equals the other or is a folder above it; its weight
// is the number of segments of the shorter one, so a named file or a deep
// folder counts more than a shared one.
func overlapOf(a, b []string) int {
	return splitPaths(a).overlap(splitPaths(b))
}

// pathSet is a list of paths, each split into its segments, so that many
// comparisons split each path once.
type pathSet [][]string

func splitPaths(paths []string) pathSet {
	set := make(pathSet, len(paths))
	for i, path := range paths {
		set[i] = segments(path)
	}
	return set
}

// overlap is overlapOf of two split lists.
func (a pathSet) overlap(b pathSet) int {
	weight := 0
	for _, x := range a {
		for _, y := range b {
			short, long := x, y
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
