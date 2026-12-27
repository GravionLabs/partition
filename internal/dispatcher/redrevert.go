// A merge that turned the base red is taken back when its repair takes too long
// (docs/flow.md#a-merge-that-is-taken-back). The dispatcher proves the cause
// from the checks of the commits of the base, never from what a session says.
// Everything follows from the log, so a restart repeats nothing.

package dispatcher

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// RedRevertHost is what the revert of a merge asks of the code host.
type RedRevertHost interface {
	// CommitChecks reads the checks of a commit of the base.
	CommitChecks(ctx context.Context, repo, commit string) (events.CommitChecks, error)
	// RevertSource reads a merged pull request.
	RevertSource(ctx context.Context, repo string, pull int) (events.RevertSource, error)
	// OpenRevert opens the pull request that takes pull back, or returns the
	// one the app opened before. It wraps events.ErrRevertImpossible when
	// GitHub refuses it, as for a conflict.
	OpenRevert(ctx context.Context, repo string, pull int, item store.ItemRef, reason string) (number int, url string, err error)
	PullFacts(ctx context.Context, repo string, number int) (events.PullState, error)
	PullFiles(ctx context.Context, repo string, number int, facts events.PullState) (files, gone []string, why string, err error)
	// RequiredChecks is the conclusion of the required checks of the head.
	RequiredChecks(ctx context.Context, repo string, number int, head string) (string, error)
	// MergeRevert merges the revert at head and returns the merge commit. It
	// wraps events.ErrRevertImpossible when GitHub refuses the merge.
	MergeRevert(ctx context.Context, repo string, number int, head, method string) (string, error)
	// PutBackReverted takes the labels off the issue, opens it and says why.
	PutBackReverted(ctx context.Context, item store.ItemRef, labels []string, revert int, url, reason string) error
}

const (
	// redRevertChecksWait is how much longer the revert waits while the pull
	// request of the repair waits only for its checks.
	redRevertChecksWait = 30 * time.Minute
	// redRevertFollowed is how long a revert a person was asked about is
	// looked at, so its issue is put back when a person merges it.
	redRevertFollowed = 14 * 24 * time.Hour
)

// ReadyLabel is the label of a ready mark, which a revert takes off besides
// the accept labels: it is the default one.
const ReadyLabel = "ready"

// redRevertsDue goes on with the revert of each repository that has the setting.
func (r *Reactor) redRevertsDue(ctx context.Context) error {
	if r.redReverts == nil || r.tracker == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	var failed error
	for _, repo := range set.RedBaseRevertRepositories() {
		if err := r.redRevert(ctx, repo); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the revert for the red base of %s: %w", repo, err))
		}
	}
	return failed
}

// redRevertRecords are the events of the reverts of a repository, by phase and
// type, and askedAt when a person was asked, by phase.
func (r *Reactor) redRevertRecords(ctx context.Context, repo string) (
	out map[string]map[string]events.RedRevert, askedAt map[string]time.Time, err error) {
	out, askedAt = map[string]map[string]events.RedRevert{}, map[string]time.Time{}
	for _, typ := range []string{events.RedRevertOpened, events.RedRevertMerged, events.RedRevertDone, events.RedRevertAsked} {
		all, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
		if err != nil {
			return nil, nil, err
		}
		for _, ev := range all {
			var p events.RedRevert
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			if !strings.EqualFold(p.Repo, repo) {
				continue
			}
			if out[p.Phase] == nil {
				out[p.Phase] = map[string]events.RedRevert{}
			}
			out[p.Phase][typ] = p
			if typ == events.RedRevertAsked {
				askedAt[p.Phase] = ev.Time
			}
		}
	}
	return out, askedAt, nil
}

func (r *Reactor) redRevert(ctx context.Context, repo string) error {
	ctx, set := r.pin(ctx)
	after, on := set.RedBaseRevert(repo)
	if !on || !set.Accepting(repo) {
		return nil
	}
	// A pause holds the revert back as it holds the merges.
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	if _, paused := pauses.Covering(repo); paused {
		return nil
	}
	latest, err := r.store.LatestPerSubject(ctx, events.SourceGitHub, repo, events.BaseRed, events.BaseGreen)
	if err != nil {
		return err
	}
	last := latest[0]
	current := ""
	if last.Type == events.BaseRed {
		current = last.Key
	}
	records, askedAt, err := r.redRevertRecords(ctx, repo)
	if err != nil {
		return err
	}
	// A revert that is open goes on, also when its phase is over: it may have
	// been merged, and then its issue is still to be put back.
	for phase, of := range records {
		opened, ok := of[events.RedRevertOpened]
		if !ok {
			continue
		}
		if _, done := of[events.RedRevertDone]; done {
			if phase == current {
				if err := r.stillRed(ctx, of); err != nil {
					return err
				}
			}
			continue
		}
		if _, asked := of[events.RedRevertAsked]; asked {
			if r.now().Sub(askedAt[phase]) > redRevertFollowed {
				continue
			}
			// A person may merge the revert: the issue is put back then too.
			facts, err := r.redReverts.PullFacts(ctx, repo, opened.Revert)
			if err != nil {
				return err
			}
			if facts.State != pullMergedState {
				continue
			}
		}
		if err := r.goOnRevert(ctx, repo, of, phase == current); err != nil {
			return err
		}
	}
	if current == "" || records[current] != nil || r.now().Sub(last.Time) < after {
		return nil
	}
	if r.now().Sub(last.Time) < after+redRevertChecksWait {
		waits, err := r.repairWaitsForChecks(ctx, repo, current)
		if err != nil || waits {
			return err
		}
	}
	return r.startRevert(ctx, repo, last)
}

// pullMergedState is events.PullState.State of a merged pull request.
const pullMergedState = "MERGED"

// stillRed asks a person when the base stays red after the one revert of its
// phase.
func (r *Reactor) stillRed(ctx context.Context, of map[string]events.RedRevert) error {
	done := of[events.RedRevertDone]
	if _, asked := of[events.RedRevertAsked]; asked || done.MergeCommit == "" {
		return nil
	}
	checks, err := r.redReverts.CommitChecks(ctx, done.Repo, done.MergeCommit)
	if err != nil || checks.Conclusion != events.ConclusionFailure {
		return err
	}
	return r.askRevert(ctx, done, "the base is still red after the one revert of this red phase")
}

// repairWaitsForChecks says whether the pull request of a repair of the phase
// waits only for its checks, or is merged and the base not green yet.
func (r *Reactor) repairWaitsForChecks(ctx context.Context, repo, phase string) (bool, error) {
	named, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, store.EventBaseRepair, time.Time{})
	if err != nil {
		return false, err
	}
	for _, ev := range named {
		var p events.BaseRepaired
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return false, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if p.Phase != phase || !strings.EqualFold(p.Repo, repo) {
			continue
		}
		item, err := r.store.GetItem(ctx, store.ItemRef{Repo: p.Repo, Number: p.Number, Kind: store.KindIssue})
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		// A merged one waits for the checks of the base.
		if item.Step == flow.StepChecks || item.Step == flow.StepMerge || item.Step == flow.StepMerged {
			return true, nil
		}
	}
	return false, nil
}

// provenCause returns the one merge of the red phase that turned a check from
// passing to failing: the first red commit after the last green one, with every
// commit before it finished and green. Without that the cause is unknown and ok
// is false. A check known as flaky proves nothing.
func (r *Reactor) provenCause(ctx context.Context, repo string, red events.RedBase) (cause events.BaseMerge, check events.FailedCheck, ok bool, err error) {
	if red.GreenUnknown || red.LastGreen == "" {
		return cause, check, false, nil
	}
	flaky, err := r.flakyChecks(ctx, repo)
	if err != nil {
		return cause, check, false, err
	}
	before, err := r.redReverts.CommitChecks(ctx, repo, red.LastGreen)
	if err != nil || before.Conclusion != events.ConclusionSuccess {
		return cause, check, false, err
	}
	for _, m := range red.Merges {
		checks, err := r.redReverts.CommitChecks(ctx, repo, m.Commit)
		if err != nil {
			return cause, check, false, err
		}
		switch checks.Conclusion {
		case events.ConclusionSuccess:
			before = checks
		case events.ConclusionFailure:
			// The check fails on the merge, passed right before it and is one
			// of those the base is red with.
			i := slices.IndexFunc(checks.Failed, func(f events.FailedCheck) bool {
				return !flaky[f.Name] && slices.Contains(before.Passed, f.Name) &&
					slices.ContainsFunc(red.Failed, func(h events.FailedCheck) bool { return h.Name == f.Name })
			})
			if i < 0 {
				return cause, check, false, nil
			}
			return m, checks.Failed[i], true, nil
		default:
			return cause, check, false, nil
		}
	}
	return cause, check, false, nil
}

// revertRefusal says why a person has to take back a merge with these files,
// empty when the dispatcher may. The Touches: line of an item permits its merge,
// not a revert without a review.
func revertRefusal(repo string, pull int, files, gone, listed []string, why string) string {
	if why != "" {
		return why
	}
	if i := slices.IndexFunc(files, func(f string) bool { return strings.HasPrefix(f, ".github/workflows/") }); i >= 0 {
		return fmt.Sprintf("pull request #%d changes the workflow file %s", pull, events.Code(files[i]))
	}
	own := strings.EqualFold(repo, ownRepo)
	return protectedChanges(pull, protectedFiles(files, gone, nil, own, listed), own)
}

// bringsMigration says whether one of the files is a migration.
func bringsMigration(files []string) bool {
	return slices.ContainsFunc(files, func(f string) bool {
		parts := strings.Split(strings.ToLower(f), "/")
		return slices.ContainsFunc(parts[:len(parts)-1], func(p string) bool {
			return p == "migrations" || p == "migrate" || p == "migration"
		})
	})
}

// startRevert opens the revert of the merge that is proven to be the cause.
func (r *Reactor) startRevert(ctx context.Context, repo string, red store.Event) error {
	ctx, set := r.pin(ctx)
	var base events.RedBase
	if err := json.Unmarshal(red.Payload, &base); err != nil {
		return fmt.Errorf("event %d: %w", red.Position, err)
	}
	cause, check, ok, err := r.provenCause(ctx, repo, base)
	if err != nil || !ok {
		return err
	}
	rec := events.RedRevert{Repo: repo, Phase: red.Key, Pull: cause.Pull, Item: cause.Item, Commit: cause.Commit,
		Check: check, Number: cause.Pull}
	if cause.Pull == 0 {
		return r.askRevert(ctx, rec, "the cause is a commit that was pushed without a pull request")
	}
	if cause.Item == 0 {
		return r.askRevert(ctx, rec, "the cause is a pull request of no item")
	}
	item := store.ItemRef{Repo: repo, Number: cause.Item, Kind: store.KindIssue}
	source, err := r.redReverts.RevertSource(ctx, repo, cause.Pull)
	if err != nil {
		return err
	}
	records, _, err := r.redRevertRecords(ctx, repo)
	if err != nil {
		return err
	}
	ofRevert := source.IsRevert
	for _, of := range records {
		ofRevert = ofRevert || of[events.RedRevertOpened].Revert == cause.Pull
	}
	merged, err := LastMerge(ctx, r.store, item)
	if err != nil {
		return err
	}
	switch {
	case ofRevert:
		return r.askRevert(ctx, rec, "the cause is a revert, and a revert is never taken back by itself")
	case !source.Merged || merged.Pull != cause.Pull:
		return r.askRevert(ctx, rec, "the event log does not have this pull request as the standing merge of its issue")
	case bringsMigration(source.Files):
		return r.askRevert(ctx, rec, "the merge brought a migration")
	}
	if why := revertRefusal(repo, cause.Pull, source.Files, source.Gone, set.ProtectedPaths(repo), source.Why); why != "" {
		return r.askRevert(ctx, rec, why)
	}
	// A session of the item still runs: its result is waited for.
	if CanRevert(ctx, r.store, item) != nil {
		return nil
	}
	rec.Revert, rec.URL, err = r.redReverts.OpenRevert(ctx, repo, cause.Pull, item, revertReason(rec))
	if errors.Is(err, events.ErrRevertImpossible) {
		return r.askRevert(ctx, rec, "the revert cannot be opened: "+err.Error())
	}
	if err != nil {
		return err
	}
	facts, err := r.redReverts.PullFacts(ctx, repo, rec.Revert)
	if err != nil {
		return err
	}
	rec.Head = facts.Head
	r.log.Info("revert of a merge that turned the base red", "repo", repo, "pull", cause.Pull, "revert", rec.Revert)
	return r.appendRedRevert(ctx, events.RedRevertOpened, rec)
}

func revertReason(rec events.RedRevert) string {
	reason := fmt.Sprintf("the base turned red with the merge of pull request %d: the check %s failed on it and passed before",
		rec.Pull, events.Code(rec.Check.Name))
	if rec.Check.URL != "" {
		reason += " (" + rec.Check.URL + ")"
	}
	return reason
}

// goOnRevert merges the open revert once its required checks are green, and
// puts the issue back once it is merged. current says that its red phase lasts.
func (r *Reactor) goOnRevert(ctx context.Context, repo string, of map[string]events.RedRevert, current bool) error {
	ctx, set := r.pin(ctx)
	rec := of[events.RedRevertOpened]
	if merged, ok := of[events.RedRevertMerged]; ok {
		return r.finishRevert(ctx, merged)
	}
	facts, err := r.redReverts.PullFacts(ctx, repo, rec.Revert)
	if err != nil {
		return err
	}
	switch {
	case facts.State == pullMergedState:
		// Its commit is needed to see whether the base stays red.
		source, err := r.redReverts.RevertSource(ctx, repo, rec.Revert)
		if err != nil {
			return err
		}
		rec.MergeCommit = source.Commit
		if err := r.appendRedRevert(ctx, events.RedRevertMerged, rec); err != nil {
			return err
		}
		return r.finishRevert(ctx, rec)
	case facts.State != "OPEN":
		return r.askRevert(ctx, rec, "the pull request of the revert was closed")
	case !current:
		return r.askRevert(ctx, rec, "the base is green again, so the revert is not merged; close its pull request")
	case facts.Head != rec.Head:
		return r.askRevert(ctx, rec, "the branch of the revert was changed, so it is not merged without a review")
	case facts.Mergeable == "CONFLICTING":
		return r.askRevert(ctx, rec, "the revert conflicts with its base")
	}
	files, gone, why, err := r.redReverts.PullFiles(ctx, repo, rec.Revert, facts)
	if err != nil {
		return err
	}
	if why = revertRefusal(repo, rec.Revert, files, gone, set.ProtectedPaths(repo), why); why != "" {
		return r.askRevert(ctx, rec, why)
	}
	checks, err := r.redReverts.RequiredChecks(ctx, repo, rec.Revert, rec.Head)
	if err != nil {
		return err
	}
	switch checks {
	case events.ConclusionFailure:
		return r.askRevert(ctx, rec, "the checks of the revert are red")
	case events.ConclusionSuccess:
	default:
		return nil
	}
	_, _, policy, err := set.Route(repo, nil)
	if err != nil {
		return err
	}
	rec.MergeCommit, err = r.redReverts.MergeRevert(ctx, repo, rec.Revert, rec.Head, cmp.Or(policy.MergeMethod, flow.DefaultMergeMethod))
	if errors.Is(err, events.ErrRevertImpossible) {
		return r.askRevert(ctx, rec, "the revert cannot be merged: "+err.Error())
	}
	if err != nil {
		return err
	}
	if err := r.appendRedRevert(ctx, events.RedRevertMerged, rec); err != nil {
		return err
	}
	return r.finishRevert(ctx, rec)
}

// finishRevert opens the issue again, hands it over and records the revert. A
// repeat after a failure finds what is done already, but for the comment of the
// handover, which is written again when the record failed.
func (r *Reactor) finishRevert(ctx context.Context, rec events.RedRevert) error {
	ctx, set := r.pin(ctx)
	item := store.ItemRef{Repo: rec.Repo, Number: rec.Item, Kind: store.KindIssue}
	merged, err := LastMerge(ctx, r.store, item)
	if err != nil {
		return err
	}
	// Recorded already, or a person took the merge back meanwhile.
	if merged.Pull == rec.Pull {
		if err := CanRevert(ctx, r.store, item); err != nil {
			return err
		}
		reason := revertReason(rec)
		if err := DropClose(ctx, r.store, item); err != nil {
			return err
		}
		labels := set.Labels(rec.Repo).Accepts()
		if !slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, ReadyLabel) }) {
			labels = append(labels, ReadyLabel)
		}
		if err := r.redReverts.PutBackReverted(ctx, item, labels, rec.Revert, rec.URL, reason); err != nil {
			return err
		}
		if err := r.tracker.Handover(ctx, item, reason+"; the merge is taken back"); err != nil {
			return err
		}
		if err := RecordRevert(ctx, r.store, item, events.Reverted{
			Pull: rec.Pull, Commit: rec.Commit, Revert: rec.Revert, Reason: reason, By: store.ByDispatcher,
		}); err != nil {
			return err
		}
	}
	rec.Number = rec.Item
	return r.appendRedRevert(ctx, events.RedRevertDone, rec)
}

func (r *Reactor) askRevert(ctx context.Context, rec events.RedRevert, reason string) error {
	rec.Reason = reason
	if rec.Revert != 0 {
		rec.Number = rec.Revert
	}
	r.log.Warn("a person is asked about the red base", "repo", rec.Repo, "pull", rec.Pull, "reason", reason)
	return r.appendRedRevert(ctx, events.RedRevertAsked, rec)
}

func (r *Reactor) appendRedRevert(ctx context.Context, typ string, rec events.RedRevert) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: events.RedRevertKey(rec.Phase, typ), Type: typ, Payload: data,
	})
	return err
}
