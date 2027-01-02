// Who released the text an acceptance is of: the item belongs to their user.

package github

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// Releasers says whom an item of a releaser belongs to; *store.Store is one.
type Releasers interface {
	// Releaser returns the user of the person by, or why there is none, see
	// store.Store.ReleaserTx; at is the position of the event that names by.
	Releaser(ctx context.Context, repo, by, kind string, at int64) (user, why string, err error)
}

// UseReleasers makes item.accepted name the user of who released the text.
// Without it an item belongs to the user of its repository. It is called
// before the first observation.
func (s *Source) UseReleasers(releasers Releasers) { s.releasers = releasers }

// releaser fills in who released the text with the hash of the item, whose
// counting mark is mark, and whom it therefore belongs to. A failed read is an
// error, never "nobody released it".
func (s *Source) releaser(ctx context.Context, set Repositories, repo, hash string, mark comment, item *events.Item) error {
	record, at, open, err := s.releaseRecord(ctx, repo, item.Number, hash)
	if err != nil {
		return err
	}
	var partition bool
	switch {
	// A release whose write is under way is newer than the mark that stands:
	// its label is written before its mark.
	case open || (mark.User != nil && mark.User.Type == "Bot"):
		if record != nil {
			item.ReleasedBy, item.ReleasedByKind, partition = record.By, record.ByKind, record.Kind != ""
		}
	case mark.User != nil:
		item.ReleasedBy, item.ReleasedByKind = mark.User.Login, events.ByGitHub
	}
	switch {
	case s.releasers == nil:
	case !set.ItemsOfReleaser(repo):
		item.UserReason = store.WhyRepositoryRule
	case partition:
		item.UserReason = store.WhyPartition
	default:
		item.User, item.UserReason, err = s.releasers.Releaser(ctx, repo, item.ReleasedBy, item.ReleasedByKind, at)
		if err != nil {
			return fmt.Errorf("github: the user of %q: %w", item.ReleasedBy, err)
		}
		// The event is newer than a rename the record does not know.
		if item.ReleasedByKind == events.ByUser && item.User != "" {
			item.ReleasedBy = item.User
		}
	}
	return nil
}

// releaseRecord returns the newest record of a release of the text that was
// not ended with the position of its event, nil without one; open says that it
// is not written yet.
func (s *Source) releaseRecord(ctx context.Context, repo string, number int, hash string) (newest *events.Release, at int64, open bool, err error) {
	key := events.ReleaseKey(repo, number, hash)
	for {
		record, err := s.log.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil || record == nil {
			return newest, at, false, err
		}
		outcome, err := s.log.EventByKey(ctx, store.SourceDispatcher, events.ReleaseOutcomeKey(key))
		if err != nil {
			return nil, 0, false, err
		}
		if outcome == nil || outcome.Type != events.IssueReleaseEnded {
			var release events.Release
			if err := json.Unmarshal(record.Payload, &release); err != nil {
				return nil, 0, false, fmt.Errorf("github: event %s: %w", key, err)
			}
			newest, at = &release, record.Position
		}
		if outcome == nil {
			return newest, at, true, nil
		}
		key = events.ReleaseAgainKey(repo, number, hash, outcome.Position)
	}
}

// mark returns the hash of the ready marker that counts, empty without one. A
// failed read is an error, never "no mark": a withdrawal cannot be taken back.
func (is *Issues) mark(ctx context.Context, repo string, number int, released releases) (string, error) {
	hash, _, err := is.markBy(ctx, repo, number, released)
	return hash, err
}

// markBy is mark with the comment that counts, the zero one without one.
func (is *Issues) markBy(ctx context.Context, repo string, number int, released releases) (string, comment, error) {
	comments, err := is.client.comments(ctx, repo, number)
	if err != nil {
		return "", comment{}, err
	}
	i, err := is.countingMark(ctx, repo, comments, released)
	if err != nil || i < 0 {
		return "", comment{}, err
	}
	return markedHash(comments[i].Body), comments[i], nil
}
