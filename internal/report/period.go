// The totals, the trends and the report of the same period and reader are built
// from one read of the log.

package report

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// repoTypes are the events of a repository on GitHub a report reads.
var repoTypes = []string{events.BaseRed, events.BaseGreen, events.CheckFlaky}

// Period is one read of the log of a period, for one reader. Its methods leave
// what was read as it is, so they may be called at the same time.
type Period struct {
	records   store.Records
	visible   map[store.ItemRef]bool
	reader    store.Reader
	repoUsers map[string]string
	repo      string
	since     time.Time
	// end is where the figures end: the end of the period, or the time of the
	// read when that is earlier.
	end time.Time
	// ReadAt is the time of the read.
	ReadAt time.Time
}

// ReadPeriod reads what the figures of a period are built from; an empty repo
// means every repository. now is the time of the read: nothing after it is
// counted, so a base that is still red counts up to it.
func ReadPeriod(ctx context.Context, s *store.Store, reader store.Reader, repoUsers map[string]string,
	since, until, now time.Time, repo string) (*Period, error) {
	end := periodEnd(since, until, now)
	visible, err := s.VisibleItems(ctx, reader, repoUsers)
	if err != nil {
		return nil, err
	}
	records, err := s.Records(ctx, since, end, repo, eventTypes,
		events.SourceGitHub, repoTypes, taskTypes, reviewQuery)
	if err != nil {
		return nil, err
	}
	return &Period{
		records: records, visible: visible, reader: reader, repoUsers: repoUsers, repo: repo, since: since, end: end,
		ReadAt: now,
	}, nil
}

// checkPeriod refuses a period that does not end after its start.
func checkPeriod(since, until time.Time) error {
	if !until.After(since) {
		return fmt.Errorf("the period ends at %s, not after its start %s", stamp(until), stamp(since))
	}
	return nil
}

// periodEnd is where the figures of a period that is read at now end.
func periodEnd(since, until, now time.Time) time.Time {
	// What happens at now is in the period; the store keeps microseconds.
	end := now.Add(time.Microsecond)
	if until.Before(end) {
		end = until
	}
	// A period that has not begun has no day and no figure; the workers are
	// still named.
	if end.Before(since) {
		end = since
	}
	return end
}

// Totals are the totals of the items the reader may see.
func (p *Period) Totals() (Totals, error) {
	r, err := build(ofItems(p.records, p.visible), p.since, p.end, p.repo)
	return r.Totals, err
}

// Trends are the figures per day of location, per repository and per worker,
// of the items and workers the reader may see. No day that begins after the
// time of the read is in them.
func (p *Period) Trends(location *time.Location) (Trends, error) {
	return buildTrends(p.records, p.reader, p.visible, p.since, p.end, location, p.repo)
}

// Report is the report of what the reader may see only: the figures, items, red
// bases, flaky checks, bug issues and releases. Who sees all gets the report of Read.
func (p *Period) Report() (Report, error) {
	records := p.records
	if !p.reader.All {
		var err error
		records, err = ofReader(records, p.visible, func(name string) bool { return p.reader.SeesRepo(p.repoUsers, name) })
		if err != nil {
			return Report{}, err
		}
		records.Releases = releasesOf(records.Releases, p.reader, p.repoUsers)
	}
	return build(records, p.since, p.end, p.repo)
}

// releasesOf keeps the releases the reader sees in the state: as their owner,
// and without one by the map of repositories to users. It leaves the given
// ones as they are.
func releasesOf(releases []store.ReleaseRecord, reader store.Reader, repoUsers map[string]string) []store.ReleaseRecord {
	return slices.DeleteFunc(slices.Clone(releases), func(r store.ReleaseRecord) bool {
		if r.Owner != "" {
			return r.Owner != reader.User
		}
		return !reader.SeesRepo(repoUsers, r.Ref.Repo)
	})
}
