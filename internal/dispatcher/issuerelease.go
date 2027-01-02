// The release of an issue with the app (ADR 0009): a person released a text,
// the dispatcher records that and then writes the ready mark and the accept
// label. The record comes first, so that the reader accepts the mark, and an
// open record is written later.

package dispatcher

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// MarkTracker writes the ready mark of a recorded release.
type MarkTracker interface {
	// WriteReleaseMark writes the mark and the accept label; a repeated call
	// of one record repeats nothing. events.ErrReleaseEnded says that they
	// can never be written.
	WriteReleaseMark(ctx context.Context, item store.ItemRef, bodySHA256 string, accept []string, record int64) error
}

// ReleaseIssue records that the person by released the text with the SHA-256
// of the issue, for the reason, and then writes the ready mark and the accept
// label with the app. A release of the same text that is still open is finished
// instead. When the write fails, the record stays and the routine accept writes
// it later; events.ErrReleaseEnded says that nothing will be written.
//
// Calling it releases a text: the caller must know that a person did, or be
// the release of the repair of a red base (ADR 0017).
func (r *Reactor) ReleaseIssue(ctx context.Context, release events.Release) error {
	if err := r.checkRelease(release); err != nil {
		return err
	}
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	return r.releaseLocked(ctx, release)
}

// releaseOnce is ReleaseIssue for what released the text before, after the
// position: finishReleases may have written that record since the caller read
// its state, and a second release would mark the issue again.
// events.ErrRefineRefused says that the record ended.
func (r *Reactor) releaseOnce(ctx context.Context, release events.Release, after int64) error {
	if err := r.checkRelease(release); err != nil {
		return err
	}
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	if _, marked, err := r.releaseState(ctx, release.Repo, release.Issue, release.BodySHA256, after); err != nil || marked {
		return err
	}
	return r.releaseLocked(ctx, release)
}

// checkRelease says what a release lacks.
func (r *Reactor) checkRelease(release events.Release) error {
	if r.marks == nil {
		return errors.New("dispatcher: no tracker writes ready marks")
	}
	sum, err := hex.DecodeString(release.BodySHA256)
	if err != nil || len(sum) != 32 || release.BodySHA256 != strings.ToLower(release.BodySHA256) {
		return errors.New("dispatcher: a release needs the SHA-256 of the text, in lower case")
	}
	if release.Repo == "" || release.Issue <= 0 || release.By == "" || release.Reason == "" {
		return errors.New("dispatcher: a release needs an issue, the person who released it and a reason")
	}
	return nil
}

// releaseLocked is ReleaseIssue of a checked release. The caller holds
// releaseMu.
func (r *Reactor) releaseLocked(ctx context.Context, release events.Release) error {
	release.Ended = ""
	record, err := r.recordRelease(ctx, release)
	if err != nil {
		return err
	}
	return r.writeRelease(ctx, record)
}

// recordRelease returns the open record of the text of the issue, else it
// appends one.
func (r *Reactor) recordRelease(ctx context.Context, release events.Release) (store.Event, error) {
	key := events.ReleaseKey(release.Repo, release.Issue, release.BodySHA256)
	for {
		record, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil {
			return store.Event{}, err
		}
		if record == nil {
			break
		}
		outcome, err := r.store.EventByKey(ctx, store.SourceDispatcher, events.ReleaseOutcomeKey(key))
		if err != nil {
			return store.Event{}, err
		}
		if outcome == nil {
			return *record, nil
		}
		key = events.ReleaseAgainKey(release.Repo, release.Issue, release.BodySHA256, outcome.Position)
	}
	data, err := json.Marshal(release)
	if err != nil {
		return store.Event{}, err
	}
	position, _, err := r.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: events.IssueReleased, Payload: data,
	})
	if err != nil {
		return store.Event{}, err
	}
	return store.Event{Position: position, Key: key, Type: events.IssueReleased, Payload: data}, nil
}

// writeRelease writes the mark of an open record and records the outcome. The
// caller holds releaseMu.
func (r *Reactor) writeRelease(ctx context.Context, record store.Event) error {
	var release events.Release
	if err := json.Unmarshal(record.Payload, &release); err != nil {
		return fmt.Errorf("dispatcher: event %d: %w", record.Position, err)
	}
	ctx, set := r.pin(ctx)
	item := store.ItemRef{Repo: release.Repo, Number: release.Issue}
	accept := set.Labels(release.Repo).Accepts()
	if release.NoAccept {
		accept = nil
	}
	written := r.textStands(ctx, item, release.TextSHA256)
	if written == nil {
		written = r.marks.WriteReleaseMark(ctx, item, release.BodySHA256, accept, record.Position)
	}
	outcome := events.IssueReleaseMarked
	if errors.Is(written, events.ErrReleaseEnded) {
		outcome, release.Ended = events.IssueReleaseEnded, written.Error()
	} else if written != nil {
		r.mu.Lock()
		wait := min(max(2*r.markRetries[record.Key].wait, closeRetry), closeRetryMax)
		r.markRetries[record.Key] = retry{at: r.now().Add(wait), wait: wait}
		r.mu.Unlock()
		return fmt.Errorf("the ready mark of %s: %w", item, written)
	}
	data, err := json.Marshal(release)
	if err != nil {
		return err
	}
	if _, _, err := r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: events.ReleaseOutcomeKey(record.Key), Type: outcome, Payload: data,
	}); err != nil {
		return err
	}
	r.mu.Lock()
	delete(r.markRetries, record.Key)
	r.mu.Unlock()
	return written
}

// textStands is events.ErrReleaseEnded when the issue has another title or text
// than the one with the hash; without a hash only WriteReleaseMark looks.
func (r *Reactor) textStands(ctx context.Context, item store.ItemRef, textSHA256 string) error {
	if textSHA256 == "" {
		return nil
	}
	if r.writes == nil {
		return errors.New("dispatcher: nothing reads the title of an issue")
	}
	i, err := r.writes.RefineIssue(ctx, item.Repo, item.Number)
	switch {
	case errors.Is(err, github.ErrNotFound):
		return fmt.Errorf("%w: the issue is gone", events.ErrReleaseEnded)
	case err != nil:
		return err
	case protocol.TextSHA256(i.Title, i.Body) != textSHA256:
		return fmt.Errorf("%w: the title or the text changed", events.ErrReleaseEnded)
	}
	return nil
}

// finishReleases writes the marks of the releases that have no outcome, after a
// stop or a failed write.
func (r *Reactor) finishReleases(ctx context.Context) error {
	if r.marks == nil {
		return nil
	}
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	open, err := r.store.OpenRecords(ctx, events.IssueReleased, events.ReleaseOutcomePrefix)
	if err != nil {
		return err
	}
	var failed error
	for _, record := range open {
		r.mu.Lock()
		wait := r.markRetries[record.Key]
		r.mu.Unlock()
		if r.now().Before(wait.at) {
			continue
		}
		if err := r.writeRelease(ctx, record); err != nil && !errors.Is(err, events.ErrReleaseEnded) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}
