// The releases of partition as the web listener needs them: the version of the
// newest one, which the page of the workers shows, and whether that of the
// dispatcher is withdrawn, asked when a person starts an update of the workers.
// The start of an update of partition asks for the newest one anew, and so does
// a person who checks for updates (checkupdate.go).

package dispatcher

import (
	"context"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/update"
)

const (
	// newestEvery is the least time between two reads of the newest release.
	newestEvery = time.Hour
	// checkEvery is the least time between the last read and one a person asks
	// for, so that nobody spends the API limit of GitHub.
	checkEvery = time.Minute
	// releaseTimeout bounds one read of a release.
	releaseTimeout = 20 * time.Second
)

// Releases reads the releases of partition. One value lasts as long as the
// process, so that a server that is made anew does not ask anew.
type Releases struct {
	// find is update.Updater.Find: a release by its version, or the newest.
	find func(ctx context.Context, version string) (update.Release, error)

	// checking is held over a check, so that two at once read once.
	checking sync.Mutex

	mu     sync.Mutex
	newest protocol.ReadNewestRelease // ReadAt is zero before the first read
}

// NewReleases returns the releases find reads.
func NewReleases(find func(ctx context.Context, version string) (update.Release, error)) *Releases {
	return &Releases{find: find}
}

// refresh reads the newest release unless the last read, also one that failed,
// is less than an hour old. Of the answer only the version is kept.
func (r *Releases) refresh(ctx context.Context, now time.Time) error {
	if !r.older(now, newestEvery) {
		return nil
	}
	_, err := r.latest(ctx, now)
	return err
}

// check is refresh for a person who asks: the last read, whoever asked for it,
// counts for a minute only. The read goes on when the person goes away, as its
// outcome counts for the next one.
func (r *Releases) check(ctx context.Context, now time.Time) error {
	r.checking.Lock()
	defer r.checking.Unlock()
	if !r.older(now, checkEvery) {
		return nil
	}
	_, err := r.latest(context.WithoutCancel(ctx), now)
	return err
}

// older reports whether there was no read, or the last one is at least least old.
func (r *Releases) older(now time.Time, least time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.newest.ReadAt.IsZero() || now.Sub(r.newest.ReadAt) >= least
}

// latest asks for the newest release now, and keeps it as refresh does.
func (r *Releases) latest(ctx context.Context, now time.Time) (update.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	release, err := r.find(ctx, "")
	r.mu.Lock()
	defer r.mu.Unlock()
	r.newest.ReadAt, r.newest.Unread = now.UTC(), err != nil
	if err != nil {
		return release, err
	}
	r.newest.Version = release.Version
	if release.Withdrawn {
		// Nobody is to install it.
		r.newest.Version = ""
	}
	return release, nil
}

// read is what the state says of the newest release beside the version own, nil
// before the first read.
func (r *Releases) read(own string) *protocol.ReadNewestRelease {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	newest := r.newest
	r.mu.Unlock()
	if newest.ReadAt.IsZero() {
		return nil
	}
	newest.Newer = newest.Version != "" && update.Compare(newest.Version, own) > 0
	return &newest
}

// runReleases keeps the newest release until ctx ends. A dispatcher without the
// web app, or one that is no release, asks for none.
func (s *Server) runReleases(ctx context.Context) {
	if s.releases == nil || !isRelease(s.version) {
		return
	}
	ticker := time.NewTicker(s.expireEvery)
	defer ticker.Stop()
	for {
		if err := s.releases.refresh(ctx, s.now()); err != nil && ctx.Err() == nil {
			s.log.Warn("the newest release of partition is not read", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// isRelease reports whether a version is that of a release, not of a build of
// its own.
func isRelease(version string) bool {
	_, err := update.ParseVersion(version)
	return err == nil
}
