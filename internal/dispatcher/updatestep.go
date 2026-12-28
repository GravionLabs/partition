// What an update of the instance does next (docs/updating.md). Everything here
// takes values and does no I/O: updateworkers.go reads and writes around it.

package dispatcher

import (
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
)

// updateLimit is how long a worker may take until it reports the version. The
// download and the check of a release and the start of the new version fit into
// it; the sessions the worker may have to wait for do not count.
const updateLimit = 15 * time.Minute

// nextUpdateStep decides where the update stands next. own is the version of
// this dispatcher and running since when it runs: a worker could report nothing
// before.
func nextUpdateStep(u store.InstanceUpdate, own string, running, now time.Time) store.UpdateStep {
	if u.Version == "" || u.Stopped != "" || own != u.Version {
		return u.UpdateStep
	}
	// Also after its turn: the new version may end only once the sessions of
	// the one before did.
	for _, w := range u.Workers {
		if w.Asked && w.Refused != nil && w.Refused.Version == u.Version && notAsked(u, w) == "" {
			return store.UpdateStep{Turn: w.ID, Stopped: w.Refused.Reason}
		}
	}
	for _, w := range u.Workers {
		if w.ID != u.Turn || notAsked(u, w) != "" {
			continue
		}
		if now.After(updateDeadline(u.TurnSince, running, now, w.Sessions)) {
			return store.UpdateStep{Turn: w.ID, Stopped: fmt.Sprintf("it did not report partition %s within %d minutes",
				u.Version, int(updateLimit.Minutes()))}
		}
		return u.UpdateStep
	}
	for _, w := range u.Workers {
		if notAsked(u, w) == "" && !silent(w, now) {
			return store.UpdateStep{Turn: w.ID}
		}
	}
	return store.UpdateStep{}
}

// updateDeadline is until when the worker whose turn it is has to report the
// version. A worker without a helper reports it only after its sessions; one
// that begins a session after the limit does not follow.
func updateDeadline(turn, running, now time.Time, sessions []store.SessionTime) time.Time {
	if running.After(turn) {
		turn = running
	}
	first := turn.Add(updateLimit)
	last := first
	for _, s := range sessions {
		if s.From.After(first) {
			continue
		}
		end := now
		if s.To != nil {
			end = *s.To
		}
		if after := end.Add(updateLimit); after.After(last) {
			last = after
		}
	}
	return last
}

func silent(w store.UpdateWorker, now time.Time) bool {
	return w.LastSeen == nil || now.Sub(*w.LastSeen) > protocol.WorkerSilentAfter
}

// notAsked says why the update passes a worker over whatever happens, empty
// for one that has or gets a turn.
func notAsked(u store.InstanceUpdate, w store.UpdateWorker) string {
	switch {
	case w.Version == u.Version:
		return "it has the version"
	case w.UserDisabled:
		return "its user is switched off"
	case w.Follows == nil:
		return "it does not say whether it follows; a version before 0.17.0 has to be updated on its machine"
	case !*w.Follows:
		return "follow_version of its worker.yaml does not allow it"
	}
	if _, err := update.ParseVersion(w.Version); err != nil {
		return "it is a build of its own without a version"
	}
	if update.Compare(w.Version, u.Version) > 0 {
		return "it has a newer version; a person goes back on its machine"
	}
	return ""
}

// lacksUpdate says why a worker does not have the version yet, empty for one
// that has it.
func lacksUpdate(u store.InstanceUpdate, w store.UpdateWorker, own string, now time.Time) string {
	if w.Version == u.Version {
		return ""
	}
	if why := notAsked(u, w); why != "" {
		return why
	}
	switch {
	case u.Stopped != "" && w.ID == u.Turn:
		return "the update stopped here: " + u.Stopped
	case u.Stopped != "":
		return "the update stopped before its turn"
	case own != u.Version:
		return "the dispatcher does not have the version, so it asks no worker"
	case w.ID == u.Turn:
		return "it is asked for the version"
	case silent(w, now):
		return "it is switched off or out of reach; it is asked once it registers again"
	}
	return "it waits for its turn"
}
