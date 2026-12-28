package dispatcher

import (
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

// Prefixes of the keys of the outcomes of a merge request; the key of the
// request follows.
const (
	keyMergeDone    = "merged/"
	keyMergeRefused = "refused/"
	keyMergeFailed  = "failed/"
)

// keyReleased is the prefix of the key of the request of a held merge; the key
// of the held one follows.
const keyReleased = "released/"

// keyPullRead is the prefix of the key of the answer to a read request.
const keyPullRead = "answer/"

// GitHub works out whether a pull request conflicts only once someone asks,
// so a read right after a push is asked again after a short wait.
const (
	conflictReads        = 3
	DefaultConflictPause = 2 * time.Second
)

// mergingTask reports whether the task is on a flow that merges.
func (r *Reactor) mergingTask(ctx context.Context, ref store.ItemRef) (bool, error) {
	item, err := r.store.GetItem(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	f, ok := r.flows.Get(item.FlowName, item.FlowVersion)
	if !ok {
		return false, nil
	}
	_, merges := f.(flow.SyncMerger)
	return merges, nil
}

// closeMerged asks for the close of the issue of an item when its pull request
// is merged, whoever merged it: at the first event of that merge in the log, so
// that the event of GitHub and the outcome of a merge of the dispatcher ask
// once, in either order. before is the item as the event found it: a handover
// ends with whichever pull request of the item a person merges, a step before
// only with the one its flow follows. Nothing is asked for a merge into another
// branch than the base, before the issue was accepted, after it was taken
// back, or for one that was reverted.
func (r *Reactor) closeMerged(ctx context.Context, tx store.Tx, before store.Item, policy flow.Policy, ev *store.Event) error {
	merged, ok, err := mergeOf(ev)
	if err != nil || !ok || merged.Pull == 0 {
		return err
	}
	if merged.BaseRef != "" && policy.Base != "" && merged.BaseRef != policy.Base {
		return nil
	}
	if before.Step != flow.StepHandover && len(before.State) > 0 {
		var st struct {
			Pull   int `json:"pull"`
			Opened *struct {
				Pull int `json:"pull"`
			} `json:"opened"`
		}
		if err := json.Unmarshal(before.State, &st); err != nil {
			return fmt.Errorf("the state of %s: %w", before.Ref, err)
		}
		if st.Pull == 0 && st.Opened != nil {
			st.Pull = st.Opened.Pull
		}
		if st.Pull != 0 && st.Pull != merged.Pull {
			return nil
		}
	}
	// The clean-up of a replay run closes its issues as not planned, so none
	// counts as delivered work.
	if replay, err := r.store.ReplayItemTx(ctx, tx, before.Ref); err != nil || replay != nil {
		return err
	}
	all, err := r.store.EventsAfterTx(ctx, tx, before.Ref, 0)
	if err != nil {
		return err
	}
	// A merge the log has before the first acceptance waits for it, and closes
	// nothing then.
	accepted := false
	for _, e := range all {
		switch {
		case e.Source == store.SourceDispatcher && e.Type == events.ItemReverted:
			var p events.Reverted
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return fmt.Errorf("event %d: %w", e.Position, err)
			}
			if p.Pull == merged.Pull {
				return nil
			}
		case e.Position >= ev.Position:
		case e.Source == events.SourceGitHub && e.Type == events.ItemAccepted:
			accepted = true
		case e.Source == events.SourceGitHub && e.Type == events.ItemWithdrawn:
			accepted = false
		default:
			earlier, ok, err := mergeOf(&e)
			if err != nil {
				return err
			}
			if ok && earlier.Pull == merged.Pull {
				return nil
			}
		}
	}
	if !accepted {
		return nil
	}
	w := write{ID: fmt.Sprintf("write/%s/%d/%s", before.Ref, ev.Position, writeClose), Action: flow.Action{Kind: writeClose, Pull: merged.Pull}}
	body, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, before.Ref, events.TrackerWrite, w.ID, body)
}

// mergeNote is what an event of a merge says about it.
type mergeNote struct {
	Pull    int    `json:"pull"`
	BaseRef string `json:"base_ref"`
}

// mergeOf reads an event that says that a pull request is merged: GitHub's, or
// the outcome of a merge of the dispatcher. It reports false for any other.
func mergeOf(ev *store.Event) (mergeNote, bool, error) {
	var m mergeNote
	github := ev.Source == events.SourceGitHub && ev.Type == events.PullMerged
	dispatcher := ev.Source == store.SourceDispatcher && ev.Type == flow.EventMergeDone
	if !github && !dispatcher {
		return m, false, nil
	}
	if err := json.Unmarshal(ev.Payload, &m); err != nil {
		return m, false, fmt.Errorf("event %d: %w", ev.Position, err)
	}
	return m, true, nil
}

// requestBranchDeletion asks for the deletion of the branch of the pull
// request the event reports merged, by the dispatcher or by a person, once per
// pull request.
func (r *Reactor) requestBranchDeletion(ctx context.Context, tx store.Tx, ref store.ItemRef, ev *store.Event) error {
	var merged struct {
		Pull int `json:"pull"`
	}
	if err := json.Unmarshal(ev.Payload, &merged); err != nil {
		return err
	}
	if merged.Pull <= 0 {
		return nil
	}
	w := write{
		ID:     fmt.Sprintf("write/%s/%s/%d", ref, writeDeleteBranch, merged.Pull),
		Action: flow.Action{Kind: writeDeleteBranch, Pull: merged.Pull},
	}
	body, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, events.TrackerWrite, w.ID, body)
}

// mergeRequest is the payload of item.merge_requested: the merge action and
// the position of the event whose decision asked for it.
type mergeRequest struct {
	Request int64 `json:"request"`
	flow.Action
	// listed are the paths the configuration protects in the repository, read
	// anew for each merge.
	listed []string
	// requiredOnly makes the merge wait only for the checks the base requires.
	requiredOnly bool
	// withdrawn, when set, is asked right before the merge call; a withdrawal
	// since the request refuses the merge.
	withdrawn func(ctx context.Context) (bool, error)
	// replay, when set, returns the branch of the item of a replay run, empty
	// for any other item, and whether its repository is still a sandbox.
	replay func(ctx context.Context) (branch string, marked bool, err error)
	// paused, when set, is asked right before the merge call; a pause leaves
	// the request without an outcome.
	paused func(ctx context.Context) (bool, error)
	// moved, when set, is asked as the last step before the merge call; a base
	// that moved leaves the request without an outcome.
	moved func(ctx context.Context) (bool, error)
	// waits, when set, is asked once nothing else is in the way of the merge; a
	// merge that waits for another one leaves the request without an outcome.
	waits func(ctx context.Context, facts events.PullState) bool
	// board, when set, takes the merge once every check passed: it gets on the
	// train of its base instead of being merged now.
	board func(base string)
	// refused, when set, is told why the merge did not get on the train of its
	// base.
	refused func(base, reason string)
}

// withdrawnSince reports whether the issue of an item was taken back after the
// event at the position. It holds also when the issue was accepted again since:
// the merge was asked for under the old acceptance. A flow that does not follow
// withdrawals merges all the same. A task is taken back by task.dropped, and an
// open item on a version that is gone counts as taken back.
func (r *Reactor) withdrawnSince(ctx context.Context, held store.Held, ref store.ItemRef, position int64) (bool, error) {
	withdrawn := false
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		item, err := r.store.GetItemTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if heldBack(r.flows, ref.Kind, item.FlowName, item.FlowVersion, item.Step) {
			withdrawn = true
			return nil
		}
		source, typ := events.SourceGitHub, events.ItemWithdrawn
		if ref.Kind == store.KindTask {
			source, typ = store.SourceDispatcher, flow.EventTaskDropped
		} else if f, ok := r.flows.Get(item.FlowName, item.FlowVersion); !ok || !flow.Subscribed(f, flow.EventItemWithdrawn) {
			return nil
		}
		after, err := r.store.EventsAfterTx(ctx, tx, ref, position)
		withdrawn = slices.ContainsFunc(after, func(ev store.Event) bool {
			return ev.Source == source && ev.Type == typ
		})
		return err
	})
	return withdrawn, err
}

// pendingMerge is a merge request without an outcome and the key of its
// event.
type pendingMerge struct {
	mergeRequest
	key string
}

// guarded is a merge request with what is asked right before its merge call.
func (r *Reactor) guarded(held store.Held, ref store.ItemRef, m pendingMerge) pendingMerge {
	m.withdrawn = func(ctx context.Context) (bool, error) { return r.withdrawnSince(ctx, held, ref, m.Request) }
	m.paused = func(ctx context.Context) (bool, error) {
		pauses, err := r.store.Pauses(ctx)
		_, paused := pauses.Covering(ref.Repo)
		return paused, err
	}
	m.replay = func(ctx context.Context) (branch string, marked bool, err error) {
		return r.replayBranch(ctx, held, ref)
	}
	m.listed = r.repositories().ProtectedPaths(ref.Repo)
	// The merge of a task, the solution of a conflict of a release, waits
	// for every check.
	m.requiredOnly = ref.Kind == store.KindIssue && r.repositories().RequiredChecksOnly(ref.Repo)
	return m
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

// readRequest is the payload of item.pull_read_requested.
type readRequest struct {
	Request int64  `json:"request"`
	Pull    int    `json:"pull"`
	Head    string `json:"head"`
}

// pendingRead is a read request without an answer and the key of its event.
type pendingRead struct {
	readRequest
	key string
}

// waitForAnswer pauses before a pull request is read again. It reports false
// when the context ended.
func (r *Reactor) waitForAnswer(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(r.pause):
		return true
	}
}

// readPull asks whether a pull request conflicts with its base. It asks again
// while the code host does not know or still answers for another head, as it
// may right after a push. A read that
// fails or stays without an answer is reported as such, not tried forever:
// the read before the merge comes later.
func (r *Reactor) readPull(ctx context.Context, ref store.ItemRef, q readRequest) flow.PullRead {
	answer := flow.PullRead{Request: q.Request, Pull: q.Pull}
	if r.host == nil {
		answer.Error = errNoCodeHost.Error()
		return answer
	}
	for i := range conflictReads {
		if i > 0 && !r.waitForAnswer(ctx) {
			answer.Error = ctx.Err().Error()
			return answer
		}
		state, err := r.host.PullFacts(ctx, ref.Repo, q.Pull)
		if err != nil {
			answer.Error = err.Error()
			return answer
		}
		answer.Head, answer.Conflict = state.Head, state.Mergeable == events.Conflicting
		if state.State != events.StateOpen || (state.Head == q.Head && state.Mergeable != events.Unknown) {
			return answer
		}
	}
	answer.Error = "the code host does not know yet whether the pull request conflicts"
	if answer.Head != q.Head {
		answer.Error = "the code host answers for another head"
	}
	return answer
}

// mergeFacts reads the pull request of a merge request. With requiredOnly its
// Checks are those the base requires, unless one has failed already: that holds
// the merge, required or not.
func (r *Reactor) mergeFacts(ctx context.Context, repo string, m mergeRequest) (events.PullState, error) {
	state, err := r.host.PullFacts(ctx, repo, m.Pull)
	if err != nil || !m.requiredOnly || state.State != events.StateOpen || state.Head != m.Head ||
		state.Mergeable == events.Conflicting || state.Checks == events.ConclusionFailure {
		return state, err
	}
	state.Checks, err = r.host.RequiredChecks(ctx, repo, m.Pull, state.Head)
	return state, err
}

// merge does one merge request: one read of the pull request, the gates
// judged by that read, the question whether a person has to merge it, and the
// merge of exactly the approved head. A merge call that fails is followed by a second read, so a merge GitHub did is
// recorded as done, and one it did not is recorded as failed and asked for
// again by the flow; a merge is never done twice or recorded without having
// happened.
func (r *Reactor) merge(ctx context.Context, ref store.ItemRef, m mergeRequest) (string, flow.MergeOutcome) {
	o := flow.MergeOutcome{Request: m.Request, Pull: m.Pull}
	if r.host == nil {
		o.Error = errNoCodeHost.Error()
		return flow.EventMergeFailed, o
	}
	state, err := r.mergeFacts(ctx, ref.Repo, m)
	if err != nil {
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	}
	// Without checks it matters whether there is a conflict: GitHub starts none
	// for a pull request with one, and the wait for them would be in vain.
	for i := 1; i < conflictReads && state.State == events.StateOpen && state.Mergeable == events.Unknown && state.Checks == ""; i++ {
		if !r.waitForAnswer(ctx) {
			o.Error = ctx.Err().Error()
			return flow.EventMergeFailed, o
		}
		if state, err = r.mergeFacts(ctx, ref.Repo, m); err != nil {
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		}
	}
	if typ, decided := r.judgeMerge(ctx, ref.Repo, state, m, &o); decided {
		return typ, o
	}
	// Nothing of the branch of the pictures is merged, for any flow or policy.
	switch why, err := r.host.CarriesPictures(ctx, ref.Repo, m.Pull, state); {
	case err != nil:
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	case why != "":
		o.Reason, o.Error = flow.RefusedPicturesBranch, why
		return flow.EventMergeRefused, o
	}
	// Before the question whether a person merges: a person sees the pictures too.
	if len(m.Pictures) > 0 {
		switch reason, why, err := r.host.MissingPictures(ctx, ref.Repo, m.Pull, state, m.Pictures, m.Looked); {
		case err != nil:
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		case why != "":
			o.Reason, o.Error = reason, why
			return flow.EventMergeRefused, o
		}
	}
	reason, why := flow.RefusedWorkflowFiles, ""
	if m.Sync != nil {
		reason, why, err = r.host.SyncNeedsPerson(ctx, ref.Repo, m.Pull, state, *m.Sync)
	} else {
		why, err = r.host.NeedsPerson(ctx, ref.Repo, m.Pull, state)
	}
	switch {
	case err != nil:
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	case why != "":
		o.Reason, o.Error = reason, why
		return flow.EventMergeRefused, o
	}
	if own := strings.EqualFold(ref.Repo, ownRepo); m.Protected != nil && (own || len(m.listed) > 0) {
		files, gone, why, err := r.host.PullFiles(ctx, ref.Repo, m.Pull, state)
		if err != nil {
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		}
		if why == "" {
			why = protectedChanges(m.Pull, protectedFiles(files, gone, m.Protected.Touches, own, m.listed), own)
		}
		if why != "" {
			o.Reason, o.Error = flow.RefusedProtectedPath, why
			return flow.EventMergeRefused, o
		}
	}
	if m.waits != nil && m.waits(ctx, state) {
		return "", o
	}
	if typ, decided := r.askLast(ctx, ref.Repo, state, m, &o); decided {
		return typ, o
	}
	commit, err := r.host.Merge(ctx, ref.Repo, m.Pull, m.Head, m.Method)
	if err == nil {
		o.Head, o.Commit = m.Head, commit
		return flow.EventMergeDone, o
	}
	failure := err.Error()
	if again, err := r.mergeFacts(ctx, ref.Repo, m); err == nil {
		if typ, decided := r.judgeMerge(ctx, ref.Repo, again, m, &o); decided {
			if typ != flow.EventMergeDone && o.Error == "" {
				o.Error = failure
			}
			return typ, o
		}
	}
	o.Error = failure
	return flow.EventMergeFailed, o
}

// askLast asks what may have changed since the request, right before the merge
// call: a withdrawal, a pause, the train of the base and a base that moved. It
// reports false when the merge may go ahead; decided without a type leaves the
// request without an outcome.
func (r *Reactor) askLast(ctx context.Context, repo string, state events.PullState, m mergeRequest, o *flow.MergeOutcome) (string, bool) {
	// The read comes first: a merge that happened is done, also when the issue
	// was taken back after it.
	if m.withdrawn != nil {
		switch withdrawn, err := m.withdrawn(ctx); {
		case err != nil:
			o.Error = err.Error()
			return flow.EventMergeFailed, true
		case withdrawn:
			o.Reason = flow.RefusedWithdrawn
			return flow.EventMergeRefused, true
		}
	}
	if m.paused != nil {
		switch paused, err := m.paused(ctx); {
		case err != nil:
			o.Error = err.Error()
			return flow.EventMergeFailed, true
		case paused:
			return "", true
		}
	}
	if m.board != nil {
		switch err := r.trainRefused(ctx, repo, state.BaseRef); {
		case err != nil:
			o.Error = err.Error()
			// Another error is one of the host, not what the train says.
			if m.refused != nil && errors.Is(err, errNoTrainCI) {
				m.refused(state.BaseRef, o.Error)
			}
			return flow.EventMergeFailed, true
		default:
			m.board(state.BaseRef)
			return "", true
		}
	}
	if m.moved != nil {
		switch moved, err := m.moved(ctx); {
		case err != nil:
			o.Error = err.Error()
			return flow.EventMergeFailed, true
		case moved:
			return "", true
		}
	}
	return "", false
}

// judgeMerge is judgeRead for a merge call, with what only a refusal for a red
// check reads besides.
func (r *Reactor) judgeMerge(ctx context.Context, repo string, state events.PullState, m mergeRequest, o *flow.MergeOutcome) (string, bool) {
	typ, decided := judgeRead(ctx, state, m, o)
	if decided {
		r.readNotStarted(ctx, repo, o)
	}
	return typ, decided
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

// judge decides a merge request by a read of the pull request: done when it
// is merged; refused when it is closed, has another head, is a draft, conflicts
// with its base or a gate does not hold. The conflict comes before the checks, which
// GitHub does not start for a pull request with one. It reports false when the merge may go
// ahead.
func judge(state events.PullState, m mergeRequest, o *flow.MergeOutcome) (string, bool) {
	o.Head, o.BaseChecks, o.BaseRef = state.Head, state.BaseChecks, state.BaseRef
	refuse := func(reason string) (string, bool) {
		o.Reason = reason
		return flow.EventMergeRefused, true
	}
	switch {
	case state.State == events.StateMerged && m.Sync != nil && state.Head != m.Head:
		// The review approved another commit than was merged.
		return refuse(flow.RefusedHeadChanged)
	case state.State == events.StateMerged:
		return flow.EventMergeDone, true
	case state.State != events.StateOpen:
		return refuse(flow.RefusedClosed)
	case state.Head != m.Head:
		return refuse(flow.RefusedHeadChanged)
	case state.Draft:
		// Before the conflict and the checks: no session starts for a draft.
		next := "give the item back"
		if m.Sync != nil {
			next = "merge it" // a task is not given back
		}
		o.Error = fmt.Sprintf("pull request #%d is a draft; mark it as ready for review and %s", m.Pull, next)
		return refuse(flow.RefusedDraft)
	case state.Mergeable == events.Conflicting:
		return refuse(flow.RefusedConflict)
	}
	ok, why, err := flow.CheckGates(m.Gates, flow.Facts{Head: state.Head, Checks: state.Checks, Approved: m.Head})
	switch {
	case err != nil:
		o.Error = err.Error()
		return refuse("gates")
	case !ok && state.Checks == events.ConclusionFailure:
		o.Error = why
		o.FailedChecks, o.BaseFailedChecks = state.FailedChecks, state.BaseFailedChecks
		return refuse(flow.RefusedChecksFailed)
	case !ok && state.Checks == "":
		o.Error = why
		return refuse(flow.RefusedChecksPending)
	case !ok:
		o.Error = why
		return refuse("gates")
	}
	return "", false
}
