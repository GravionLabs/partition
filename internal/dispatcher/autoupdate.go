// The update of partition that the dispatcher starts by itself with
// update.auto of partition.yaml (docs/updating.md, "Update partition by
// itself"). It is the start of the web app (selfupdate.go) with nobody who
// asks, and with what a person would have looked at before.

package dispatcher

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
)

const (
	// autoEvery is the time between two looks for a newer release.
	autoEvery = 30 * time.Minute
	// autoRetry is how soon it looks again while something is in the way.
	autoRetry = time.Minute
)

// autoRefused says why this dispatcher cannot update itself although
// update.auto asks for it, empty when it can or is not asked to.
func autoRefused(u *SelfUpdate, own string) string {
	switch {
	case u == nil || !u.Auto:
		return ""
	case !isRelease(own):
		return ownBuild
	}
	return u.Unsafe
}

// autoStart starts the update to the newest release, which is given, when it is
// newer than own, may be taken and was not tried before. Its caller holds the
// lock of the starts of this process.
func autoStart(ctx context.Context, updates partitionUpdates, u *SelfUpdate, newest update.Release, own string) (started bool, err error) {
	if update.Compare(newest.Version, own) <= 0 {
		return false, nil
	}
	if err := takeRelease(newest, newest.Version, own); err != nil {
		return false, err
	}
	if err := inTheWay(ctx, updates, u); err != nil {
		return false, err
	}
	installed, before, err := u.Versions(ctx)
	switch {
	case err != nil:
		return false, err
	case installed != own:
		return false, refused(protocol.RefusedNotStarted, "partition %s is installed in the place of this dispatcher, "+
			"which is partition %s: a person restarts it first", installed, own)
	// The one kept beside the binary is newer only after a way back, also one
	// a person took at a shell, which has no event.
	case before == newest.Version:
		return false, refused(protocol.RefusedNotStarted, "partition %s was taken back and is not started again by itself", before)
	}
	last, err := updates.PartitionUpdate(ctx)
	if err != nil {
		return false, err
	}
	if last.Open() {
		return false, refused(protocol.RefusedUpdateRuns, "%s started one to partition %s", last.By, last.Version)
	}
	tried, err := updates.PartitionUpdateStarted(ctx, newest.Version)
	if err != nil {
		return false, err
	}
	if tried {
		return false, refused(protocol.RefusedNotStarted, "an update to partition %s was started before and is not "+
			"started again by itself", newest.Version)
	}
	if err := beginUpdate(ctx, updates, u, newest.Version, own, store.ByDispatcher, store.ViaDispatcher); err != nil {
		return false, err
	}
	return true, nil
}

// autoUpdate looks once. It returns when to look again and why nothing was
// started, nil also when there is nothing newer.
func (s *Server) autoUpdate(ctx context.Context) (wait time.Duration, err error) {
	// Before GitHub is asked: what is in the way is looked at every minute.
	if err := inTheWay(ctx, s.store, s.selfUpdate); err != nil {
		return autoRetry, err
	}
	newest, err := s.releases.latest(ctx, s.now())
	if err != nil {
		return autoEvery, errors.Join(errReleaseUnread, err)
	}
	s.selfUpdateMu.Lock()
	defer s.selfUpdateMu.Unlock()
	started, err := autoStart(ctx, s.store, s.selfUpdate, newest, s.version)
	if started {
		s.log.Info("the update of partition is started by the dispatcher itself", "version", newest.Version, "from", s.version)
	}
	return autoEvery, err
}

// runPartitionUpdates settles the updates of partition and starts those of
// update.auto until ctx ends.
func (s *Server) runPartitionUpdates(ctx context.Context) {
	var both sync.WaitGroup
	both.Go(func() { s.runSettle(ctx) })
	both.Go(func() { s.runAutoUpdate(ctx) })
	both.Wait()
}

// runAutoUpdate looks for a newer release until ctx ends, with update.auto
// only. A reason is logged once, until another one takes its place.
func (s *Server) runAutoUpdate(ctx context.Context) {
	if s.selfUpdate == nil || !s.selfUpdate.Auto {
		return
	}
	if why := autoRefused(s.selfUpdate, s.version); why != "" {
		s.log.Warn("partition does not update itself", "reason", why)
		return
	}
	if s.releases == nil {
		return
	}
	ticker := time.NewTicker(s.expireEvery)
	defer ticker.Stop()
	said := ""
	var next time.Time
	for {
		if now := s.now(); !now.Before(next) {
			wait, err := s.autoUpdate(ctx)
			next = now.Add(wait)
			why := ""
			if err != nil {
				why = err.Error()
			}
			if why != "" && why != said && ctx.Err() == nil {
				s.log.Warn("partition does not update itself now", "reason", why)
			}
			said = why
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
