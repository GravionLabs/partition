// The delivery of a replay run (docs/replay.md): for each issue of its set a
// branch at the start commit and a new issue, which is released in the name of
// the person who started the run. Every write is recorded, and one that a stop
// cut off is found again, so each happens once.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// ReplayHost writes what a replay run needs on the code host. A repeated call
// writes nothing again.
type ReplayHost interface {
	// CreateReplayBranch creates the branch at the commit; one that is there
	// at that commit is done, one at another is an error.
	CreateReplayBranch(ctx context.Context, repo, branch, commit string) error
	// CreateReplayIssue returns the issue of the app whose text ends with mark,
	// written since the time since, else it creates it with the title and body.
	CreateReplayIssue(ctx context.Context, repo, mark, title, body string, since time.Time) (int, error)
	// FindReplayIssue is the issue CreateReplayIssue would return, zero when it
	// would create one.
	FindReplayIssue(ctx context.Context, repo, mark string, since time.Time) (int, error)
	// CloseReplayPulls closes the open pull requests from the branch.
	CloseReplayPulls(ctx context.Context, repo, head string) error
	// CloseReplayIssue closes the issue as not planned; a closed one is done.
	CloseReplayIssue(ctx context.Context, repo string, number int) error
	// DeleteReplayBranch deletes the branch; one that is gone is done. With a
	// commit it deletes the branch only when it is at that commit. It is an
	// error while an open pull request is from or into the branch.
	DeleteReplayBranch(ctx context.Context, repo, branch, commit string) error
}

// replayStore is what the replay runs need of the store.
type replayStore interface {
	Pauses(ctx context.Context) (store.Pauses, error)
	// RunningReplay returns the run that is not ended with its items, nil
	// without one.
	RunningReplay(ctx context.Context) (*store.ReplayRun, []store.ReplayItem, error)
	StopReplay(ctx context.Context, name, reason string) error
	// FinishReplay ends the run once each of its items is in one of the steps.
	FinishReplay(ctx context.Context, name string, ended []string) error
	SetReplayBranched(ctx context.Context, run string, n int) error
	SetReplayIssue(ctx context.Context, run string, n, issue int) error

	// UncleanedReplays returns the ended runs that have something left open.
	UncleanedReplays(ctx context.Context) ([]store.ReplayStatus, error)
	CancelReplayJobs(ctx context.Context, run store.ReplayRun) error
	// ReplayQuiet says whether no session of the run goes on.
	ReplayQuiet(ctx context.Context, run store.ReplayRun) (bool, error)
	ReplayItems(ctx context.Context, run string) ([]store.ReplayItem, error)
	HadSession(ctx context.Context, repo string, issue int) (bool, error)
	SetReplayCleaned(ctx context.Context, run string, n int) error
	SetReplayCleanup(ctx context.Context, run, failed string) error
}

// replayFaults finds the issues of faults, as ReleaseHost says.
type replayFaults interface {
	FaultIssues(ctx context.Context, repo string, of events.FaultMark, since time.Time, numbers []int) ([]events.FaultIssue, error)
}

// replayRuns writes what the running replay run lacks and then cleans up the
// ended ones.
type replayRuns struct {
	store replayStore
	// sandbox says whether the repository has the mark of a sandbox.
	sandbox func(ctx context.Context, repo string) (bool, error)
	// pinned returns the context of a run, by which each release in it sees the
	// same settings.
	pinned func(ctx context.Context) context.Context
	// host is nil while the dispatcher does not read GitHub, and so is faults.
	host     ReplayHost
	faults   replayFaults
	releases *IssueReleases
	log      *slog.Logger
}

func (r replayRuns) routine(every time.Duration) routine {
	return routine{name: "replay", every: every, onEvent: true, run: func(ctx context.Context) error {
		ctx = r.pinned(ctx)
		return errors.Join(r.runReplay(ctx), r.cleanReplays(ctx))
	}}
}

// runReplay writes what the running replay run still lacks. A run whose
// repository lost the mark of a sandbox is stopped; a pause holds it back.
func (r replayRuns) runReplay(ctx context.Context) error {
	run, items, err := r.store.RunningReplay(ctx)
	if err != nil || run == nil {
		return err
	}
	marked, err := r.sandbox(ctx, run.Repo)
	if err != nil {
		return err
	}
	if !marked {
		return r.store.StopReplay(ctx, run.Name, store.ReplayNoSandbox)
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	if _, paused := pauses.Covering(run.Repo); paused {
		return nil
	}
	if r.host != nil && r.releases.marks != nil {
		for _, item := range items {
			released, err := r.writeReplayItem(ctx, *run, item)
			if err != nil {
				return fmt.Errorf("replay run %s, issue %d of the set: %w", run.Name, item.Source, err)
			}
			if !released {
				return nil
			}
		}
	}
	return r.store.FinishReplay(ctx, run.Name, InWork().Ended)
}

// replayWrite is a write of an item of a replay run.
type replayWrite int

const (
	replayNothing replayWrite = iota
	replayWriteBranch
	replayWriteIssue
	replayWriteRelease
)

// nextReplayWrite is what the item lacks first, in the order in which its parts
// build on each other. open says that the release of its issue is recorded and
// not written, marked that it is written.
func nextReplayWrite(item store.ReplayItem, open, marked bool) replayWrite {
	switch {
	case !item.Branched:
		return replayWriteBranch
	case item.Issue == 0:
		return replayWriteIssue
	case !open && !marked:
		return replayWriteRelease
	}
	return replayNothing
}

// writeReplayItem writes the branch, the issue and the release of an item, each
// that is not written yet. It says whether the issue is released: when not, the
// run is stopped or the release is still open and may yet stop it, so nothing
// of the items behind is written.
func (r replayRuns) writeReplayItem(ctx context.Context, run store.ReplayRun, item store.ReplayItem) (released bool, err error) {
	mark := replayMark(item)
	body := item.Body + "\n\n" + mark
	sum := sha256.Sum256([]byte(strings.ReplaceAll(body, "\r\n", "\n")))
	hash := hex.EncodeToString(sum[:])
	for {
		var open, marked bool
		if item.Branched && item.Issue != 0 {
			// finishReleases writes an open record, and that may end the release too.
			if open, marked, err = r.releases.releaseState(ctx, run.Repo, item.Issue, hash, 0); err != nil {
				return false, r.releaseFailed(ctx, run, item, err)
			}
		}
		switch nextReplayWrite(item, open, marked) {
		case replayWriteBranch:
			if err := r.host.CreateReplayBranch(ctx, run.Repo, item.Branch(), item.Commit); err != nil {
				return false, err
			}
			if err := r.store.SetReplayBranched(ctx, run.Name, item.N); err != nil {
				return false, err
			}
			item.Branched = true
		case replayWriteIssue:
			// The clock of GitHub may differ from that of the dispatcher.
			number, err := r.host.CreateReplayIssue(ctx, run.Repo, mark, item.Title, body, run.CreatedAt.Add(-time.Hour))
			if err != nil {
				return false, err
			}
			if err := r.store.SetReplayIssue(ctx, run.Name, item.N, number); err != nil {
				return false, err
			}
			item.Issue = number
		case replayWriteRelease:
			if err := r.releases.releaseOnce(ctx, events.Release{
				Repo: run.Repo, Issue: item.Issue, BodySHA256: hash, By: run.StartedBy, Reason: "replay run " + run.Name,
			}, 0); err != nil {
				return false, r.releaseFailed(ctx, run, item, err)
			}
			return true, nil
		default:
			return !open, nil
		}
	}
}

// releaseFailed stops the run when the issue of the item can never be released;
// any other error is returned.
func (r replayRuns) releaseFailed(ctx context.Context, run store.ReplayRun, item store.ReplayItem, err error) error {
	if errors.Is(err, events.ErrReleaseEnded) || errors.Is(err, events.ErrRefineRefused) {
		return r.store.StopReplay(ctx, run.Name, fmt.Sprintf("issue #%d cannot be released", item.Issue))
	}
	return err
}

// replayMark is the last line of the text of the issue of an item.
func replayMark(item store.ReplayItem) string {
	return fmt.Sprintf("<!-- partition:replay run=%s n=%d -->", item.Run, item.N)
}
