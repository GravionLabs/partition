// The clean-up of an ended replay run (docs/replay.md): what the run itself
// wrote is closed and deleted. Each item is recorded once it is done, and every
// write is harmless to repeat, so a stop or a failure is made up later.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// cleanReplays cleans up every ended run that has something left open. A pause
// holds it back. A failed write is recorded with the run and made again; it is
// logged and is no failure of the routine, as it may last.
func (r replayRuns) cleanReplays(ctx context.Context) error {
	if r.host == nil {
		return nil
	}
	runs, err := r.store.UncleanedReplays(ctx)
	if err != nil || len(runs) == 0 {
		return err
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, run := range runs {
		if _, paused := pauses.Covering(run.Repo); paused {
			continue
		}
		if err := r.cleanReplay(ctx, run.ReplayRun); err != nil {
			failed = errors.Join(failed, fmt.Errorf("clean-up of the replay run %s: %w", run.Name, err))
		}
	}
	return failed
}

func (r replayRuns) cleanReplay(ctx context.Context, run store.ReplayRun) error {
	// No session follows, and none may push after its branch is deleted.
	if err := r.store.CancelReplayJobs(ctx, run); err != nil {
		return err
	}
	if quiet, err := r.store.ReplayQuiet(ctx, run); err != nil || !quiet {
		return err
	}
	items, err := r.store.ReplayItems(ctx, run.Name)
	if err != nil {
		return err
	}
	var failed error
	for _, item := range items {
		if item.Cleaned {
			continue
		}
		err := r.cleanReplayItem(ctx, run, item)
		if err == nil {
			err = r.store.SetReplayCleaned(ctx, run.Name, item.N)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("issue %d of the set: %w", item.Source, err))
		}
	}
	reason := ""
	if failed != nil {
		reason = failed.Error()
		r.log.Warn("the clean-up of a replay run failed and is repeated", "run", run.Name, "error", failed)
	}
	return r.store.SetReplayCleanup(ctx, run.Name, reason)
}

// cleanReplayItem closes the pull requests and the issue of an item and deletes
// the branches: those of its sessions first, its base last.
func (r replayRuns) cleanReplayItem(ctx context.Context, run store.ReplayRun, item store.ReplayItem) error {
	if item.Issue == 0 && item.Branched {
		// A stop may have cut off the record of an issue that was written.
		number, err := r.host.FindReplayIssue(ctx, run.Repo, replayMark(item), run.CreatedAt.Add(-time.Hour))
		if err != nil {
			return err
		}
		if number != 0 {
			if err := r.store.SetReplayIssue(ctx, run.Name, item.N, number); err != nil {
				return err
			}
			item.Issue = number
		}
	}
	if item.Issue != 0 {
		if err := r.cleanReplayIssue(ctx, run, item.Issue); err != nil {
			return err
		}
	}
	// A branch whose record a stop cut off is still at the start commit.
	commit := ""
	if !item.Branched {
		commit = item.Commit
	}
	return r.host.DeleteReplayBranch(ctx, run.Repo, item.Branch(), commit)
}

// cleanReplayIssue closes the pull requests of the sessions of an issue and the
// issue, and deletes their branches. Without a session there are none.
func (r replayRuns) cleanReplayIssue(ctx context.Context, run store.ReplayRun, issue int) error {
	repo := run.Repo
	had, err := r.store.HadSession(ctx, repo, issue)
	if err != nil {
		return err
	}
	var heads []string
	if had {
		heads = []string{fmt.Sprintf("agent/%d-delivery", issue), fmt.Sprintf("agent/%d-report", issue)}
		if err := r.cleanReplayFaults(ctx, run, issue); err != nil {
			return err
		}
	}
	for _, head := range heads {
		if err := r.host.CloseReplayPulls(ctx, repo, head); err != nil {
			return err
		}
	}
	if err := r.host.CloseReplayIssue(ctx, repo, issue); err != nil {
		return err
	}
	for _, head := range heads {
		if err := r.host.DeleteReplayBranch(ctx, repo, head, ""); err != nil {
			return err
		}
	}
	return nil
}

// cleanReplayFaults closes the issues written for the faults of the repair
// sessions of an issue. A run opens none any more (repairfaults.go), but one of
// version 0.15.0 did; the mark finds also those whose record is missing.
func (r replayRuns) cleanReplayFaults(ctx context.Context, run store.ReplayRun, issue int) error {
	if r.faults == nil {
		return nil
	}
	of := events.FaultMark{Item: issue}
	found, err := r.faults.FaultIssues(ctx, run.Repo, of, run.CreatedAt.Add(-time.Hour), nil)
	if err != nil {
		return err
	}
	for _, f := range found {
		// An issue somebody else gave the mark comes without it.
		if !f.Open || !f.Mark.SameSource(of) {
			continue
		}
		if err := r.host.CloseReplayIssue(ctx, run.Repo, f.Number); err != nil {
			return err
		}
	}
	return nil
}
