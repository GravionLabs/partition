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

// idleState is what the server keeps about the idle time. Only followIdle
// writes it; the state reads open.
type idleState struct {
	// quietSince is when the conditions began to hold; zero while they do not.
	quietSince time.Time

	mu     sync.Mutex
	loaded bool
	open   *store.Idle
}

// openIdle is the idle time that is open, read from the log once per server.
func (s *Server) openIdle(ctx context.Context) (*store.Idle, error) {
	s.idle.mu.Lock()
	defer s.idle.mu.Unlock()
	if !s.idle.loaded {
		open, err := s.store.OpenIdle(ctx)
		if err != nil {
			return nil, err
		}
		s.idle.open, s.idle.loaded = open, true
	}
	return s.idle.open, nil
}

func (s *Server) setIdle(open *store.Idle) {
	s.idle.mu.Lock()
	defer s.idle.mu.Unlock()
	s.idle.open = open
}

func (s *Server) endIdle(ctx context.Context) error {
	open, err := s.openIdle(ctx)
	if err != nil || open == nil {
		return err
	}
	if err := s.store.EndIdle(ctx, open.Since); err != nil {
		return err
	}
	s.setIdle(nil)
	return nil
}

// followIdle looks whether the instance is idle and records the begin or the
// end of an idle time.
func (s *Server) followIdle(ctx context.Context) error {
	// Before anything else: a session that runs ends an idle time and needs no
	// more reads.
	activity, err := s.store.SessionActivity(ctx)
	if err != nil {
		return err
	}
	if activity.Busy {
		s.idle.quietSince = time.Time{}
		return s.endIdle(ctx)
	}
	open, err := s.openIdle(ctx)
	if err != nil {
		return err
	}
	// A session ran since it began, between two looks.
	if open != nil && activity.LastEnded.After(open.Since) {
		if err := s.endIdle(ctx); err != nil {
			return err
		}
		open = nil
	}
	state, err := s.everything(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	judged := judgeIdle(state, now)
	switch {
	case judged.holds:
	case judged.unknown(state, now.Sub(s.started)):
		// Right after a start the workers were not seen and the repositories
		// not read yet: that ends no idle time and begins none.
		return nil
	default:
		s.idle.quietSince = time.Time{}
		return s.endIdle(ctx)
	}
	if s.idle.quietSince.IsZero() {
		s.idle.quietSince = now
	}
	if activity.LastEnded.After(s.idle.quietSince) {
		s.idle.quietSince = activity.LastEnded
	}
	if open != nil || now.Sub(s.idle.quietSince) < idleAfter {
		return nil
	}
	idle := store.Idle{Since: s.idle.quietSince.UTC(), Session: activity.LastSession}
	idle.Repo, idle.Number = judged.most(state)
	idle.HoldsMost = holdsMost(idleHolders(state))
	if err := s.store.StartIdle(ctx, idle); err != nil {
		return err
	}
	s.setIdle(&idle)
	return nil
}

// everything is the state of all repositories, with the blocked issues.
func (s *Server) everything(ctx context.Context) (protocol.ReadState, error) {
	set := s.repositories()
	all := store.Reader{All: true}
	read, err := s.store.ReadState(ctx, all, set.Users(), inWorkOf(set, s.flows))
	if err != nil {
		return protocol.ReadState{}, err
	}
	out := readState(read, s.now())
	s.addBlocked(&out, all, set, set.Users())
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
func (s *Server) addIdle(ctx context.Context, out *protocol.ReadState, reader store.Reader, users map[string]string) error {
	open, err := s.openIdle(ctx)
	if err != nil || open == nil {
		return err
	}
	all := *out
	if !reader.All {
		if all, err = s.everything(ctx); err != nil {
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
