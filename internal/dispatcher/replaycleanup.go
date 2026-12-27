// The clean-up of an ended replay run (docs/replay.md): what the run itself
// wrote is closed and deleted. Each item is recorded once it is done, and every
// write is harmless to repeat, so a stop or a failure is made up later.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// cleanReplays cleans up every ended run that has something left open. A pause
// holds it back. A failed write is recorded with the run and made again; it is
// logged and does not count against the reaction loop, as it may last.
func (r *Reactor) cleanReplays(ctx context.Context) error {
	if r.replays == nil {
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

func (r *Reactor) cleanReplay(ctx context.Context, run store.ReplayRun) error {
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
	}
	if failed != nil {
		r.log.Warn("the clean-up of a replay run failed and is repeated", "run", run.Name, "error", failed)
	}
	return r.store.SetReplayCleanup(ctx, run.Name, reason)
}

// cleanReplayItem closes the pull requests and the issue of an item and deletes
// the branches: those of its sessions first, its base last.
func (r *Reactor) cleanReplayItem(ctx context.Context, run store.ReplayRun, item store.ReplayItem) error {
	if item.Issue == 0 && item.Branched {
		// A stop may have cut off the record of an issue that was written.
		number, err := r.replays.FindReplayIssue(ctx, run.Repo, replayMark(item), run.CreatedAt.Add(-time.Hour))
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
		if err := r.cleanReplayIssue(ctx, run.Repo, item.Issue); err != nil {
			return err
		}
	}
	// A branch whose record a stop cut off is still at the start commit.
	commit := ""
	if !item.Branched {
		commit = item.Commit
	}
	return r.replays.DeleteReplayBranch(ctx, run.Repo, item.Branch(), commit)
}

// cleanReplayIssue closes the pull requests of the sessions of an issue and the
// issue, and deletes their branches. Without a session there are none.
func (r *Reactor) cleanReplayIssue(ctx context.Context, repo string, issue int) error {
	had, err := r.store.HadSession(ctx, repo, issue)
	if err != nil {
		return err
	}
	var heads []string
	if had {
		heads = []string{fmt.Sprintf("agent/%d-delivery", issue), fmt.Sprintf("agent/%d-report", issue)}
	}
	for _, head := range heads {
		if err := r.replays.CloseReplayPulls(ctx, repo, head); err != nil {
			return err
		}
	}
	if err := r.replays.CloseReplayIssue(ctx, repo, issue); err != nil {
		return err
	}
	for _, head := range heads {
		if err := r.replays.DeleteReplayBranch(ctx, repo, head, ""); err != nil {
			return err
		}
	}
	return nil
}
