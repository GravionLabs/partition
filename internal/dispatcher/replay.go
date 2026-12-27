// The delivery of a replay run (docs/replay.md): for each issue of its set a
// branch at the start commit and a new issue, which is released in the name of
// the person who started the run. Every write is recorded, and one that a stop
// cut off is found again, so each happens once.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// RefusedReplayBase is the reason of a merge refused for a replay run: another
// base than the branch of the item, or a repository that is no sandbox any more.
const RefusedReplayBase = "replay_base"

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

// runReplay writes what the running replay run still lacks. A run whose
// repository lost the mark of a sandbox is stopped; a pause holds it back.
func (r *Reactor) runReplay(ctx context.Context) error {
	run, items, err := r.store.RunningReplay(ctx)
	if err != nil || run == nil {
		return err
	}
	var marked bool
	if err := r.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		marked, err = r.store.SandboxTx(ctx, tx, run.Repo)
		return err
	}); err != nil {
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
	if r.replays != nil && r.marks != nil {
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

// writeReplayItem writes the branch, the issue and the release of an item, each
// that is not written yet. It says whether the issue is released: when not, the
// run is stopped or the release is still open and may yet stop it, so nothing
// of the items behind is written.
func (r *Reactor) writeReplayItem(ctx context.Context, run store.ReplayRun, item store.ReplayItem) (released bool, err error) {
	if !item.Branched {
		if err := r.replays.CreateReplayBranch(ctx, run.Repo, item.Branch(), item.Commit); err != nil {
			return false, err
		}
		if err := r.store.SetReplayBranched(ctx, run.Name, item.N); err != nil {
			return false, err
		}
	}
	mark := replayMark(item)
	body := item.Body + "\n\n" + mark
	if item.Issue == 0 {
		// The clock of GitHub may differ from that of the dispatcher.
		number, err := r.replays.CreateReplayIssue(ctx, run.Repo, mark, item.Title, body, run.CreatedAt.Add(-time.Hour))
		if err != nil {
			return false, err
		}
		if err := r.store.SetReplayIssue(ctx, run.Name, item.N, number); err != nil {
			return false, err
		}
		item.Issue = number
	}
	sum := sha256.Sum256([]byte(strings.ReplaceAll(body, "\r\n", "\n")))
	hash := hex.EncodeToString(sum[:])
	// finishReleases writes an open record, and that may end the release too.
	open, marked, err := r.releaseState(ctx, run.Repo, item.Issue, hash, 0)
	if err == nil && !open && !marked {
		err = r.ReleaseIssue(ctx, events.Release{
			Repo: run.Repo, Issue: item.Issue, BodySHA256: hash, By: run.StartedBy, Reason: "replay run " + run.Name,
		})
	}
	if errors.Is(err, events.ErrReleaseEnded) || errors.Is(err, events.ErrRefineRefused) {
		return false, r.store.StopReplay(ctx, run.Name, fmt.Sprintf("issue #%d cannot be released", item.Issue))
	}
	return err == nil && !open, err
}

// replayMark is the last line of the text of the issue of an item.
func replayMark(item store.ReplayItem) string {
	return fmt.Sprintf("<!-- partition:replay run=%s n=%d -->", item.Run, item.N)
}

// replayPolicy gives an item of a replay run that has none its flow and policy.
func (r *Reactor) replayPolicy(ctx context.Context, tx store.Tx, item *store.Item) error {
	if len(item.Policy) > 0 {
		return nil
	}
	replay, err := r.store.ReplayItemTx(ctx, tx, item.Ref)
	if err != nil || replay == nil {
		return err
	}
	var policy flow.Policy
	if err := json.Unmarshal(replay.Policy, &policy); err != nil {
		return fmt.Errorf("the policy of the replay run %s: %w", replay.Run, err)
	}
	item.Policy = replay.Policy
	if item.Owner == "" {
		item.Owner = policy.User
	}
	if item.Step == flow.StepNew {
		item.FlowName, item.FlowVersion = replay.FlowName, replay.FlowVersion
	}
	return nil
}

// replayBranch is what a merge of an item asks for a replay run.
func (r *Reactor) replayBranch(ctx context.Context, held store.Held, ref store.ItemRef) (branch string, marked bool, err error) {
	err = held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		replay, err := r.store.ReplayItemTx(ctx, tx, ref)
		if err != nil || replay == nil {
			return err
		}
		branch = replay.Branch()
		marked, err = r.store.SandboxTx(ctx, tx, ref.Repo)
		return err
	})
	return branch, marked, err
}

// judgeRead is judge behind the rule of a replay run: its pull request is
// merged into the branch of its item only, and not once the repository is no
// sandbox any more.
func judgeRead(ctx context.Context, state events.PullState, m mergeRequest, o *flow.MergeOutcome) (string, bool) {
	if m.replay == nil {
		return judge(state, m, o)
	}
	refuse := func(why string) (string, bool) {
		o.Head, o.BaseChecks, o.BaseRef = state.Head, state.BaseChecks, state.BaseRef
		o.Reason, o.Error = RefusedReplayBase, why
		return flow.EventMergeRefused, true
	}
	switch branch, marked, err := m.replay(ctx); {
	case err != nil:
		o.Error = err.Error()
		return flow.EventMergeFailed, true
	case branch == "":
	case state.BaseRef != branch:
		return refuse("a pull request of a replay run is merged into " + branch + " only")
	case !marked && state.State == events.StateOpen:
		return refuse(store.ReplayNoSandbox)
	}
	return judge(state, m, o)
}
