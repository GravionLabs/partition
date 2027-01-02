// The idle instance (docs/watching.md#idle-instance): nothing runs, workers have
// free slots, and what is released waits for a person or for a blocker. The
// dispatcher looks with its expiry, records the begin and the end in the log,
// and names in the state what holds up the most.

package dispatcher

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// idleAfter is how long the instance is quiet before it counts as idle.
const idleAfter = 15 * time.Minute

// idleStore is what the idle time reads and records; *store.Store is one.
type idleStore interface {
	SessionActivity(ctx context.Context) (store.SessionActivity, error)
	OpenIdle(ctx context.Context) (*store.Idle, error)
	StartIdle(ctx context.Context, idle store.Idle) error
	EndIdle(ctx context.Context, since time.Time) error
	ReadState(ctx context.Context, reader store.Reader, repoUsers map[string]string, work store.InWork) (store.State, error)
}

// idleTime notices when the instance is idle and says so in the state.
type idleTime struct {
	store        idleStore
	repositories func() ReadRepositories
	flows        *flow.Registry
	blocked      blockedReads
	now          func() time.Time
	// started is when the server was made.
	started time.Time

	// quietSince is when the conditions began to hold; zero while they do not.
	// Only followIdle uses it.
	quietSince time.Time

	// mu guards what the state reads too: the open idle time, nil for none,
	// once it is loaded.
	mu     sync.Mutex
	loaded bool
	open   *store.Idle
}

// openIdle is the idle time that is open, read from the log once per server.
func (i *idleTime) openIdle(ctx context.Context) (*store.Idle, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.loaded {
		open, err := i.store.OpenIdle(ctx)
		if err != nil {
			return nil, err
		}
		i.open, i.loaded = open, true
	}
	return i.open, nil
}

func (i *idleTime) setIdle(open *store.Idle) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.open = open
}

func (i *idleTime) endIdle(ctx context.Context) error {
	open, err := i.openIdle(ctx)
	if err != nil || open == nil {
		return err
	}
	if err := i.store.EndIdle(ctx, open.Since); err != nil {
		return err
	}
	i.setIdle(nil)
	return nil
}

// followIdle looks whether the instance is idle and records the begin or the
// end of an idle time.
func (i *idleTime) followIdle(ctx context.Context) error {
	// Before anything else: a session that runs ends an idle time and needs no
	// more reads.
	activity, err := i.store.SessionActivity(ctx)
	if err != nil {
		return err
	}
	if activity.Busy {
		i.quietSince = time.Time{}
		return i.endIdle(ctx)
	}
	open, err := i.openIdle(ctx)
	if err != nil {
		return err
	}
	// A session ran since it began, between two looks.
	if open != nil && activity.LastEnded.After(open.Since) {
		if err := i.endIdle(ctx); err != nil {
			return err
		}
		open = nil
	}
	state, err := i.everything(ctx)
	if err != nil {
		return err
	}
	now := i.now()
	judged := judgeIdle(state, now)
	switch {
	case judged.holds:
	case judged.unknown(state, now.Sub(i.started)):
		// Right after a start the workers were not seen and the repositories
		// not read yet: that ends no idle time and begins none.
		return nil
	default:
		i.quietSince = time.Time{}
		return i.endIdle(ctx)
	}
	if i.quietSince.IsZero() {
		i.quietSince = now
	}
	if activity.LastEnded.After(i.quietSince) {
		i.quietSince = activity.LastEnded
	}
	if open != nil || now.Sub(i.quietSince) < idleAfter {
		return nil
	}
	idle := store.Idle{Since: i.quietSince.UTC(), Session: activity.LastSession}
	idle.Repo, idle.Number = judged.most(state)
	idle.HoldsMost = holdsMost(idleHolders(state))
	if err := i.store.StartIdle(ctx, idle); err != nil {
		return err
	}
	i.setIdle(&idle)
	return nil
}

// everything is the state of all repositories, with the blocked issues.
func (i *idleTime) everything(ctx context.Context) (protocol.ReadState, error) {
	set := i.repositories()
	all := store.Reader{All: true}
	read, err := i.store.ReadState(ctx, all, set.Users(), inWorkOf(set, i.flows))
	if err != nil {
		return protocol.ReadState{}, err
	}
	out := readState(read, i.now())
	i.blocked.addTo(&out, all, set, set.Users())
	return out, nil
}

type idleJudgement struct {
	// holds says that all conditions hold now; waits that something released
	// waits, worker that a free slot was seen.
	holds, waits, worker, stopped bool
}

// judgeIdle judges a state of all repositories in which nothing runs and no
// job waits.
func judgeIdle(state protocol.ReadState, now time.Time) idleJudgement {
	var j idleJudgement
	paused := map[string]bool{}
	for _, p := range state.Pauses {
		paused[strings.ToLower(p.Repo)] = true
	}
	j.stopped = paused[""] || (state.CostLimit != nil && state.CostLimit.State == protocol.CostReached)
	for _, w := range state.Workers {
		if w.Free > 0 && !w.UserDisabled && w.LastSeen != nil && now.Sub(*w.LastSeen) <= protocol.WorkerSilentAfter {
			j.worker = true
		}
	}
	for _, i := range state.BlockedIssues {
		j.waits = j.waits || !paused[strings.ToLower(i.Repo)]
	}
	for _, i := range state.Items {
		j.waits = j.waits || (waitsForPerson(i) && !paused[strings.ToLower(i.Repo)])
	}
	j.holds = !j.stopped && j.worker && j.waits
	return j
}

// unknown says that the conditions fail only for what a dispatcher that has
// run for up does not know yet.
func (j idleJudgement) unknown(state protocol.ReadState, up time.Duration) bool {
	if j.stopped {
		return false
	}
	noWorkerYet := !j.worker && up < protocol.WorkerSilentAfter
	unread := !j.waits && len(state.UnreadRepos) > 0
	return (j.worker || noWorkerYet) && (j.waits || unread)
}

// most is what the message of the idle time links to: what holds up the most,
// or, when all blockers are in work, the first released issue that waits.
func (j idleJudgement) most(state protocol.ReadState) (string, int) {
	if holders := idleHolders(state); len(holders) > 0 {
		return holders[0].Repo, holders[0].Number
	}
	if len(state.BlockedIssues) > 0 {
		return state.BlockedIssues[0].Repo, state.BlockedIssues[0].Number
	}
	return "", 0
}

// holdsMost is the repository whose holders hold up the most released issues
// together, the first by name of equal ones; empty when none holds one up.
func holdsMost(holders []protocol.ReadIdleHolder) string {
	sums := map[string]int{}
	for _, h := range holders {
		sums[h.Repo] += h.Holds
	}
	best := ""
	for _, repo := range slices.Sorted(maps.Keys(sums)) {
		if sums[repo] > sums[best] {
			best = repo
		}
	}
	return best
}

// waitsForPerson says that the item waits for a person: handed over, not inactive,
// and not released again to wait for blockers only.
func waitsForPerson(i protocol.ReadItem) bool {
	return i.Step == flow.StepHandover && i.Inactive == "" && len(i.WaitsForBlockers) == 0
}

// idleHolders are the items that hold up released issues, those that hold up
// the most first: the ends of the chains of blockers, over any number of
// steps, and every handed-over item. A blocker that is in work holds no one up
// for a reason a person can act on, and is left out.
func idleHolders(state protocol.ReadState) []protocol.ReadIdleHolder {
	key := func(repo string, number int) string { return strings.ToLower(repo) + "#" + strconv.Itoa(number) }
	items := map[string]protocol.ReadItem{}
	holds := map[string]int{}
	found := map[string]protocol.ReadIdleHolder{}
	for _, i := range state.Items {
		k := key(i.Repo, i.Number)
		items[k] = i
		if waitsForPerson(i) {
			found[k] = protocol.ReadIdleHolder{Repo: i.Repo, Number: i.Number, Title: i.Title, Reason: protocol.HolderHandedOver}
		}
	}
	blockers := map[string][]string{}
	for _, b := range state.BlockedIssues {
		blockers[key(b.Repo, b.Number)] = b.Blockers
	}
	for _, b := range state.BlockedIssues {
		// Each blocker once, so a circle ends and no issue counts twice.
		seen := map[string]bool{key(b.Repo, b.Number): true}
		next := slices.Clone(b.Blockers)
		for len(next) > 0 {
			ref := next[0]
			next = next[1:]
			repo, after, ok := strings.Cut(ref, "#")
			number, err := strconv.Atoi(after)
			if !ok || err != nil {
				continue
			}
			k := key(repo, number)
			if seen[k] {
				continue
			}
			seen[k] = true
			if further, blocked := blockers[k]; blocked {
				next = append(next, further...)
				continue
			}
			holder := protocol.ReadIdleHolder{Repo: repo, Number: number, Reason: protocol.HolderNotReleased}
			if item, known := items[k]; known {
				holder.Title = item.Title
				switch {
				case waitsForPerson(item):
					holder.Reason = protocol.HolderHandedOver
				case item.Step == flow.StepMerged:
					holder.Reason = protocol.HolderMergedOpen
				case item.Inactive == "" && item.Step != flow.StepClosed && item.Step != flow.StepDone:
					continue
				}
			}
			found[k] = holder
			holds[k]++
		}
	}
	out := []protocol.ReadIdleHolder{}
	for k, holder := range found {
		holder.Holds = holds[k]
		out = append(out, holder)
	}
	slices.SortFunc(out, func(a, b protocol.ReadIdleHolder) int {
		return cmp.Or(cmp.Compare(b.Holds, a.Holds), strings.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
	})
	return out
}

// addIdle adds to the state since when the instance is idle and what holds up
// released issues. A reader gets of the holders those of its repositories and
// the direct blockers of the blocked issues it sees, which it is shown anyway.
func (i *idleTime) addIdle(ctx context.Context, out *protocol.ReadState, reader store.Reader, users map[string]string) error {
	open, err := i.openIdle(ctx)
	if err != nil || open == nil {
		return err
	}
	all := *out
	if !reader.All {
		if all, err = i.everything(ctx); err != nil {
			return err
		}
	}
	shown := map[string]bool{}
	for _, b := range out.BlockedIssues {
		for _, ref := range b.Blockers {
			shown[strings.ToLower(ref)] = true
		}
	}
	idle := &protocol.ReadIdle{Since: open.Since.UTC(), Holders: []protocol.ReadIdleHolder{}}
	for _, h := range idleHolders(all) {
		if !reader.SeesRepo(users, h.Repo) {
			if !shown[strings.ToLower(h.Repo)+"#"+strconv.Itoa(h.Number)] {
				continue
			}
			h.Title = ""
		}
		idle.Holders = append(idle.Holders, h)
	}
	out.Idle = idle
	return nil
}
