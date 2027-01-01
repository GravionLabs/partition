// The update of partition itself in the web app (docs/updating.md, "Update
// partition in the web app"): POST /v1/update-partition. Here it is decided
// whether a start is taken; what is done then is in partition update, which
// runs as a process of its own and writes the end.

package dispatcher

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
	"github.com/GravionLabs/partition/internal/webauth"
)

// updateOff is why the web app offers no update without update.web.
const updateOff = "update.web of partition.yaml does not allow it"

// ownBuild is why a dispatcher without a release version is not updated.
const ownBuild = "the dispatcher is a build of its own without a release version"

// SelfUpdate is what the binary knows of its own installation.
type SelfUpdate struct {
	// Allowed is update.web of partition.yaml.
	Allowed bool
	// Auto is update.auto of partition.yaml: the dispatcher starts the update
	// by itself.
	Auto bool
	// Versions gives the version of the installed binary and of the one kept
	// beside it, see update.Versions; only Auto asks.
	Versions func(ctx context.Context) (installed, before string, err error)
	// Unsafe says why this process cannot be exchanged and put back without a
	// person, empty when it can.
	Unsafe string
	// Command is what a person runs on server for the same.
	Command func(version string) string
	// Running reports whether an update of the installation goes on, also one
	// that was started by hand.
	Running func() (bool, error)
	// Exchanging reports whether the dispatcher is asked to exchange itself.
	Exchanging func() bool
	// Start starts the process of the update with the id, which goes on when
	// this one ends. It returns once Running reports it.
	Start func(ctx context.Context, version string, id int64) error
}

// refused says why the web app cannot start an update at all, empty when it
// can.
func (u *SelfUpdate) refused() string {
	if !u.Allowed {
		return updateOff
	}
	return u.Unsafe
}

// partitionUpdates keeps the updates of partition.
type partitionUpdates interface {
	StartPartitionUpdate(ctx context.Context, version, from, by string, via store.Via) (store.PartitionUpdate, bool, error)
	EndPartitionUpdate(ctx context.Context, id int64, failure string) (ended bool, err error)
	PartitionUpdate(ctx context.Context) (store.PartitionUpdate, error)
	// HoldBackup fails with store.ErrBackupRunning while a backup runs.
	HoldBackup(ctx context.Context, wait bool) (release func(), err error)
	PartitionUpdateStarted(ctx context.Context, version string) (bool, error)
}

// mayUpdate refuses who may not start an update, and a dispatcher that cannot.
func mayUpdate(u *SelfUpdate, own string, account webauth.Account) error {
	switch {
	case !isAdmin(account):
		return refused(protocol.RefusedNoRight, "the update of partition needs the role admin")
	case u == nil || !u.Allowed:
		return refused(protocol.RefusedUpdateOff, "%s", updateOff)
	case !isRelease(own):
		return refused(protocol.RefusedNoRelease, "%s", ownBuild)
	case u.Unsafe != "":
		return refused(protocol.RefusedUpdateUnsafe, "%s", u.Unsafe)
	}
	return nil
}

// takeRelease refuses the version a browser sent unless it is the newest
// release, which is given, newer than own, signed and not withdrawn. The
// signature itself is checked at the install, before anything is run.
func takeRelease(newest update.Release, wanted, own string) error {
	switch {
	case newest.Version != wanted:
		return refused(protocol.RefusedNotNewest, "the newest release is %s now", newest.Version)
	case update.Compare(wanted, own) <= 0:
		return refused(protocol.RefusedNotNewest, "it is not newer than partition %s of the dispatcher", own)
	case newest.Withdrawn && newest.Reason == "":
		return refused(protocol.RefusedReleaseWithdrawn, "no reason is given")
	case newest.Withdrawn:
		return refused(protocol.RefusedReleaseWithdrawn, "%s", newest.Reason)
	case !newest.Signed():
		return refused(protocol.RefusedNotSigned, "release v%s has no signature", newest.Version)
	}
	return nil
}

// inTheWay refuses while a restart, an update of the installation or a backup
// goes on.
func inTheWay(ctx context.Context, updates partitionUpdates, u *SelfUpdate) error {
	if u.Exchanging() {
		return refused(protocol.RefusedRestartRuns, "the dispatcher is asked to go on as the installed version")
	}
	running, err := u.Running()
	if err != nil {
		return refused(protocol.RefusedUpdateUnsafe, "whether another update goes on is not known: %v", err)
	}
	if running {
		return refused(protocol.RefusedUpdateRuns, "an update of this installation goes on")
	}
	release, err := updates.HoldBackup(ctx, false)
	if errors.Is(err, store.ErrBackupRunning) {
		return refused(protocol.RefusedBackupRuns, "a backup of the database runs")
	}
	if err != nil {
		return err
	}
	release()
	return nil
}

// beginUpdate records the update and starts its process, unless something is in
// the way. Its caller holds the lock of the starts of this process.
func beginUpdate(ctx context.Context, updates partitionUpdates, u *SelfUpdate, wanted, own, by string, via store.Via) error {
	if err := inTheWay(ctx, updates, u); err != nil {
		return err
	}
	// From here on also when the browser is gone.
	ctx = context.WithoutCancel(ctx)
	started, ok, err := updates.StartPartitionUpdate(ctx, wanted, own, by, via)
	if err != nil {
		return err
	}
	if !ok {
		return refused(protocol.RefusedUpdateRuns, "%s started one to partition %s", started.By, started.Version)
	}
	if err := u.Start(ctx, wanted, started.ID); err != nil {
		// The process may have written its own reason, which then holds.
		_, endErr := updates.EndPartitionUpdate(ctx, started.ID, err.Error())
		return errors.Join(refused(protocol.RefusedNotStarted, "%v", err), endErr)
	}
	return nil
}

// settleUpdate records the end of an update whose process is gone without a
// word, as after a restart of the machine; ended is the update then.
func settleUpdate(ctx context.Context, updates partitionUpdates, u *SelfUpdate, own string) (ended store.PartitionUpdate, err error) {
	last, err := updates.PartitionUpdate(ctx)
	if err != nil || !last.Open() {
		return ended, err
	}
	if running, err := u.Running(); err != nil || running {
		return ended, err
	}
	why := "the process of the update ended without a word; the log of the dispatcher has its output"
	if own == last.Version {
		why = "the process of the update ended once the dispatcher had the version, so the workers may not have been asked for it"
	}
	ok, err := updates.EndPartitionUpdate(ctx, last.ID, why)
	if err != nil || !ok {
		return ended, err
	}
	last.Reason = why
	return last, nil
}

// readPartitionUpdate is what the state says of the update of partition.
func readPartitionUpdate(last store.PartitionUpdate, u *SelfUpdate, newest *protocol.ReadNewestRelease, reader store.Reader) *protocol.ReadPartitionUpdate {
	out := &protocol.ReadPartitionUpdate{}
	if newest != nil && newest.Newer {
		why := u.refused()
		out.Offered = why == "" && !last.Open()
		if why != "" && reader.All {
			out.Refused, out.Command = why, u.Command(newest.Version)
		}
	}
	if last.ID == 0 {
		return out
	}
	run := &protocol.ReadPartitionUpdateRun{Version: last.Version, From: last.From, By: last.By, Since: last.Since, State: protocol.UpdateGoesOn}
	if !last.Open() {
		run.State, run.Ended = last.Result, &last.Ended
	}
	if reader.All {
		run.Reason = last.Reason
	}
	out.Last = run
	return out
}

// updatePartitionHandler serves POST /v1/update-partition to an admin.
func (s *Server) updatePartitionHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
		if !ok {
			return
		}
		req, ok := decodeBody(q, protocol.DecodeUpdatePartition)
		if !ok {
			return
		}
		err := s.startUpdate(r.Context(), req.Version, q.reader.User, q.account)
		var refusal *takeRefusal
		switch {
		case errors.As(err, &refusal) && refusal.code == protocol.RefusedNoRight:
			q.refuse(http.StatusForbidden, refusal.code)
		case errors.As(err, &refusal):
			recordOf(r.Context()).set(func(r *record) { r.outcome = refusal.code })
			s.log.Warn("the update of partition is not started", "version", req.Version, "by", q.reader.User, "error", err)
			answer := map[string]string{"error": refusal.code, "message": refusal.message}
			if refusal.code == protocol.RefusedUpdateOff || refusal.code == protocol.RefusedUpdateUnsafe {
				if s.selfUpdate != nil {
					answer["command"] = s.selfUpdate.Command(req.Version)
				}
			}
			writeJSON(w, http.StatusConflict, answer)
		case errors.Is(err, errReleaseUnread):
			s.log.Error("the update of partition is not started", "error", err)
			q.refuse(http.StatusBadGateway, protocol.RefusedGitHubRead)
		case err != nil:
			s.internal(w, r, err)
		default:
			s.log.Info("the update of partition is started", "version", req.Version, "from", s.version, "by", q.reader.User)
			q.done("", protocol.UpdatePartitionResponse{Version: protocol.ReadVersion, WantedVersion: req.Version})
		}
	}
}

// startUpdate starts the update to the version for a person with an account.
func (s *Server) startUpdate(ctx context.Context, wanted, by string, account webauth.Account) error {
	if err := mayUpdate(s.selfUpdate, s.version, account); err != nil {
		return err
	}
	if s.releases == nil {
		return errReleaseUnread
	}
	newest, err := s.releases.latest(ctx, s.now())
	if err != nil {
		return errors.Join(errReleaseUnread, err)
	}
	if err := takeRelease(newest, wanted, s.version); err != nil {
		return err
	}
	s.selfUpdateMu.Lock()
	defer s.selfUpdateMu.Unlock()
	return beginUpdate(ctx, s.store, s.selfUpdate, wanted, s.version, by, store.ViaWeb)
}

// refuseDuringUpdate refuses an update of the workers while one of partition
// goes on, which asks them itself.
func (s *Server) refuseDuringUpdate(ctx context.Context) error {
	if s.selfUpdate == nil {
		return nil
	}
	last, err := s.store.PartitionUpdate(ctx)
	if err == nil && last.Open() {
		return refused(protocol.RefusedUpdateRuns, "the update of partition to %s goes on and asks the workers itself", last.Version)
	}
	return err
}

// runSettle looks for an update that ended without a word until ctx ends. An
// update is not looked at while it is being started.
func (s *Server) runSettle(ctx context.Context) {
	if s.selfUpdate == nil {
		return
	}
	ticker := time.NewTicker(s.expireEvery)
	defer ticker.Stop()
	for {
		s.selfUpdateMu.Lock()
		ended, err := settleUpdate(ctx, s.store, s.selfUpdate, s.version)
		s.selfUpdateMu.Unlock()
		switch {
		case err != nil && ctx.Err() == nil:
			s.log.Error("whether an update of partition ended is not known", "error", err)
		case ended.ID != 0:
			s.log.Warn("the update of partition ended", "version", ended.Version, "reason", ended.Reason)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
