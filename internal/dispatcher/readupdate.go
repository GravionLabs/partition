// What the state says about the update of the workers. It takes values and does
// no I/O; the words of why a worker lacks a version are those of updatestep.go.

package dispatcher

import (
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// noRelease is why a dispatcher that is a build of its own starts no update.
const noRelease = "the dispatcher is a build of its own without a release version, so it asks no worker"

// readUpdate is the update u as the reader sees it, nil when there was none.
func readUpdate(u store.InstanceUpdate, reader store.Reader, own string, now time.Time) *protocol.ReadUpdate {
	if u.Version == "" {
		return nil
	}
	out := &protocol.ReadUpdate{Version: u.Version, By: u.By, Since: u.Since, State: updateState(u, own),
		Stopped: u.Stopped != "", Lacking: []protocol.ReadLacking{}}
	if reader.All {
		// Also when the token of the worker was revoked since.
		out.Reason = u.Stopped
	}
	for _, w := range u.Workers {
		if !mayReadWorker(reader, w.User) {
			continue
		}
		why := lacksUpdate(u, w, own, now)
		if why != "" {
			out.Lacking = append(out.Lacking, protocol.ReadLacking{User: w.User, Name: w.Name, Reason: why})
		}
		// The turn of a worker that has the version is over, though the next
		// step is not decided yet.
		if w.ID == u.Turn && (u.Stopped != "" || out.State == protocol.UpdateGoesOn && notAsked(u, w) == "") {
			out.Turn, out.Reason = &protocol.ReadWorkerRef{User: w.User, Name: w.Name}, u.Stopped
		}
	}
	if b := u.Before; b != nil {
		out.Before = &protocol.ReadStoppedUpdate{Version: b.Version, By: b.By, Since: b.Since}
		if mayReadWorker(reader, b.User) {
			out.Before.Reason = b.Reason
			if b.Worker != "" {
				out.Before.Turn = &protocol.ReadWorkerRef{User: b.User, Name: b.Worker}
			}
		}
	}
	return out
}

func mayReadWorker(reader store.Reader, user string) bool { return reader.All || user == reader.User }

// updateState says where an update stands, for a dispatcher of the version own.
func updateState(u store.InstanceUpdate, own string) string {
	switch {
	case u.Stopped != "":
		return protocol.UpdateStopped
	case own != u.Version:
		return protocol.UpdateHeld
	}
	for _, w := range u.Workers {
		if notAsked(u, w) == "" {
			return protocol.UpdateGoesOn
		}
	}
	return protocol.UpdateDone
}

// readWorkersUpdate says which of the reader's workers lack the version own of
// this dispatcher, and whether an update can be started for them. u is the last
// update, to whichever version.
func readWorkersUpdate(u store.InstanceUpdate, reader store.Reader, own string, now time.Time) *protocol.ReadWorkersUpdate {
	if own == "" {
		return nil
	}
	out := &protocol.ReadWorkersUpdate{Lacking: []protocol.ReadBehind{}}
	if !isRelease(own) {
		out.Refused = noRelease
	}
	for _, w := range u.Workers {
		if w.Version == own || !mayReadWorker(reader, w.User) {
			continue
		}
		why, asked := out.Refused, false
		if out.Refused == "" {
			why, asked = lacksOwn(u, w, own, now)
		}
		out.Lacking = append(out.Lacking, protocol.ReadBehind{
			ReadLacking: protocol.ReadLacking{User: w.User, Name: w.Name, Reason: why}, Asked: asked,
		})
		// One that goes on asks by itself.
		out.Offered = out.Offered || asked && (u.Version != own || u.Stopped != "")
	}
	return out
}

// lacksOwn says why a worker lacks the version own of this dispatcher, and
// whether an update to it asks the worker.
func lacksOwn(u store.InstanceUpdate, w store.UpdateWorker, own string, now time.Time) (why string, asked bool) {
	started := u.Version == own
	if !started {
		u = store.InstanceUpdate{Version: own}
	}
	if why := notAsked(u, w); why != "" {
		return why, false
	}
	if !started {
		return "no update to the version was started", true
	}
	return lacksUpdate(u, w, own, now), true
}
