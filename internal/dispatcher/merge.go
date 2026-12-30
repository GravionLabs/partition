package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

// mergeOutcomeKey is the key of the event of an outcome of a merge request.
func mergeOutcomeKey(typ, request string) string {
	return map[string]string{
		flow.EventMergeDone: keyMergeDone, flow.EventMergeRefused: keyMergeRefused, flow.EventMergeFailed: keyMergeFailed,
	}[typ] + request
}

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

// mergerStore is what a merge asks of the store right before its call.
type mergerStore interface {
	Pauses(ctx context.Context) (store.Pauses, error)
}

// merger does the merges of the dispatcher and the reads of a pull request.
type merger struct {
	store mergerStore
	host  CodeHost
	flows *flow.Registry
	gate  fullGate
	// listed are the paths the configuration protects in a repository,
	// requiredOnly says whether its merges wait only for the required checks.
	listed       func(repo string) []string
	requiredOnly func(repo string) bool
	// trainRefused says why the base of a repository gets no train, nil when it
	// does.
	trainRefused func(ctx context.Context, repo, base string) error
	// pause is the wait before a pull request is read again.
	pause time.Duration
	log   *slog.Logger
}

// itemReads reads what the merge of an item depends on, each in one
// transaction under the hold of the item.
type itemReads struct {
	// since returns the item as it is and its events after the position.
	since func(ctx context.Context, ref store.ItemRef, position int64) (store.Item, []store.Event, error)
	// replay returns the branch of the item of a replay run, empty for any
	// other item, and whether its repository is still a sandbox.
	replay func(ctx context.Context, ref store.ItemRef) (branch string, marked bool, err error)
}

// mergesItself reports whether the item is on a flow that merges, also for a
// task.
func mergesItself(flows *flow.Registry, item store.Item) bool {
	f, ok := flows.Get(item.FlowName, item.FlowVersion)
	if !ok {
		return false
	}
	_, merges := f.(flow.SyncMerger)
	return merges
}

// pullToClose returns the pull request whose merge the event reports and closes
// the issue of the item, unless what the log has besides says otherwise
// (closesIssue); 0 for none. before is the item as the event found it: a
// handover ends with whichever pull request of the item a person merges, a step
// before only with the one its flow follows. A merge into another branch than
// the base closes nothing.
func pullToClose(before store.Item, policy flow.Policy, ev *store.Event) (int, error) {
	merged, ok, err := mergeOf(ev)
	if err != nil || !ok || merged.Pull == 0 {
		return 0, err
	}
	if merged.BaseRef != "" && policy.Base != "" && merged.BaseRef != policy.Base {
		return 0, nil
	}
	if before.Step != flow.StepHandover {
		if pull, err := pullOf(before); err != nil || pull != 0 && pull != merged.Pull {
			return 0, err
		}
	}
	return merged.Pull, nil
}

// closesIssue reports whether the merge of the pull request at the position
// closes the issue, by all events of the item: at the first event of that merge
// in the log, so that the event of GitHub and the outcome of a merge of the
// dispatcher ask once, in either order. A merge before the issue was accepted,
// after it was taken back, or one that was reverted closes nothing.
func closesIssue(all []store.Event, pull int, position int64) (bool, error) {
	// A merge the log has before the first acceptance waits for it, and closes
	// nothing then.
	accepted := false
	for _, e := range all {
		switch {
		case e.Source == store.SourceDispatcher && e.Type == events.ItemReverted:
			var p events.Reverted
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return false, fmt.Errorf("event %d: %w", e.Position, err)
			}
			if p.Pull == pull {
				return false, nil
			}
		case e.Position >= position:
		case e.Source == events.SourceGitHub && e.Type == events.ItemAccepted:
			accepted = true
		case e.Source == events.SourceGitHub && e.Type == events.ItemWithdrawn:
			accepted = false
		default:
			earlier, ok, err := mergeOf(&e)
			if err != nil {
				return false, err
			}
			if ok && earlier.Pull == pull {
				return false, nil
			}
		}
	}
	return accepted, nil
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

// branchDeletion is the write that deletes the branch of the pull request the
// event reports merged, by the dispatcher or by a person, one per pull request.
// It reports false for an event that names none.
func branchDeletion(ref store.ItemRef, ev *store.Event) (write, bool, error) {
	var merged struct {
		Pull int `json:"pull"`
	}
	if err := json.Unmarshal(ev.Payload, &merged); err != nil || merged.Pull <= 0 {
		return write{}, false, err
	}
	return write{
		ID:     fmt.Sprintf("write/%s/%s/%d", ref, writeDeleteBranch, merged.Pull),
		Action: flow.Action{Kind: writeDeleteBranch, Pull: merged.Pull},
	}, true, nil
}

// mergeRequest is the payload of item.merge_requested: the merge action and
// the position of the event whose decision asked for it.
type mergeRequest struct {
	Request int64 `json:"request"`
	flow.Action
	// Workflows is set on a merge that is on a train and changes workflow files
	// the accepted text releases: the branch of the train needs the right to
	// write them.
	Workflows bool `json:"workflows,omitempty"`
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
	// workflows says that it changes workflow files the accepted text releases.
	board func(base string, workflows bool)
	// refused, when set, is told why the merge did not get on the train of its
	// base.
	refused func(base, reason string)
	// trainRun is the run of CI that was green for the merge train this merge is
	// out of, empty for any other merge.
	trainRun string
	// awaits, when set, notes that the merge waits for the whole gate, and
	// reports false once it waited too long.
	awaits func() bool
}

// withdrawnSince reports whether the issue of an item was taken back after the
// event at the position.
func (r merger) withdrawnSince(ctx context.Context, reads itemReads, ref store.ItemRef, position int64) (bool, error) {
	item, after, err := reads.since(ctx, ref, position)
	if err != nil {
		return false, err
	}
	return withdrawnAfter(r.flows, item, after), nil
}

// withdrawnAfter reports whether an item, as it is now, was taken back in the
// events after a request. It holds also when the issue was accepted again since:
// the merge was asked for under the old acceptance. A flow that does not follow
// withdrawals merges all the same. A task is taken back by task.dropped, and an
// open item on a version that is gone counts as taken back.
func withdrawnAfter(flows *flow.Registry, item store.Item, after []store.Event) bool {
	if heldBack(flows, item.Ref.Kind, item.FlowName, item.FlowVersion, item.Step) {
		return true
	}
	source, typ := events.SourceGitHub, events.ItemWithdrawn
	if item.Ref.Kind == store.KindTask {
		source, typ = store.SourceDispatcher, flow.EventTaskDropped
	} else if f, ok := flows.Get(item.FlowName, item.FlowVersion); !ok || !flow.Subscribed(f, flow.EventItemWithdrawn) {
		return false
	}
	return slices.ContainsFunc(after, func(ev store.Event) bool { return ev.Source == source && ev.Type == typ })
}

// pendingMerge is a merge request without an outcome and the key of its
// event.
type pendingMerge struct {
	mergeRequest
	key string
}

// guarded is a merge request with what is asked right before its merge call.
func (r merger) guarded(reads itemReads, ref store.ItemRef, q pendingMerge) pendingMerge {
	q.withdrawn = func(ctx context.Context) (bool, error) { return r.withdrawnSince(ctx, reads, ref, q.Request) }
	q.paused = func(ctx context.Context) (bool, error) {
		pauses, err := r.store.Pauses(ctx)
		_, paused := pauses.Covering(ref.Repo)
		return paused, err
	}
	q.replay = func(ctx context.Context) (branch string, marked bool, err error) { return reads.replay(ctx, ref) }
	q.awaits = func() bool { return r.gate.wait(q.key) }
	q.listed = r.listed(ref.Repo)
	// The merge of a task, the solution of a conflict of a release, waits
	// for every check.
	q.requiredOnly = ref.Kind == store.KindIssue && r.requiredOnly(ref.Repo)
	return q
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
func (r merger) waitForAnswer(ctx context.Context) bool {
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
func (r merger) readPull(ctx context.Context, ref store.ItemRef, q readRequest) flow.PullRead {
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
func (r merger) mergeFacts(ctx context.Context, repo string, m mergeRequest) (events.PullState, error) {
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
func (r merger) merge(ctx context.Context, ref store.ItemRef, m mergeRequest) (string, flow.MergeOutcome) {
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
	switch waits, err := r.gate.await(ctx, ref.Repo, state, m); {
	case err != nil:
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	case waits:
		return "", o
	}
	if typ, decided := r.judgeMerge(ctx, ref.Repo, state, m, &o); decided {
		return typ, o
	}
	// Nothing of the branch of the pictures is merged.
	switch why, err := r.host.CarriesPictures(ctx, ref.Repo, m.Pull, state); {
	case err != nil:
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	case why != "":
		o.Reason, o.Error = flow.RefusedPicturesBranch, why
		return flow.EventMergeRefused, o
	}
	reason, why, workflows := flow.RefusedWorkflowFiles, "", false
	if m.Sync != nil {
		reason, why, err = r.host.SyncNeedsPerson(ctx, ref.Repo, m.Pull, state, *m.Sync)
	} else {
		workflows, why, err = r.changesWorkflows(ctx, ref.Repo, state, m)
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
	if typ, decided := r.askLast(ctx, ref.Repo, state, m, workflows, &o); decided {
		return typ, o
	}
	if err := r.gate.verify(ctx, ref.Repo, state, m); err != nil {
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	}
	commit, err := r.call(workflows)(ctx, ref.Repo, m.Pull, m.Head, m.Method)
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

// changesWorkflows reports whether the merge changes workflow files, all of them
// released by the accepted text, or says why a person has to do it: a file that
// is not released, a list that is cut off or an app that may not write them.
func (r merger) changesWorkflows(ctx context.Context, repo string, state events.PullState, m mergeRequest) (bool, string, error) {
	files, why, err := r.host.WorkflowFiles(ctx, repo, m.Pull, state)
	if err != nil || why != "" || len(files) == 0 {
		return false, why, err
	}
	if why := workflowChanges(repo, m.Pull, unreleasedWorkflows(repo, files, m.Protected)); why != "" {
		return false, why, nil
	}
	missing, err := r.host.MayMergeWorkflows(ctx, repo)
	if err != nil || missing != "" {
		return false, withoutWorkflowsRight(m.Pull, missing), err
	}
	return true, "", nil
}

// call is the merge call of the code host, with the right to change workflow
// files only for a merge that does.
func (r merger) call(workflows bool) func(ctx context.Context, repo string, number int, head, method string) (string, error) {
	if workflows {
		return r.host.MergeWorkflows
	}
	return r.host.Merge
}

// withoutWorkflowsRight says why a person has to merge released workflow files;
// missing is what CodeHost.MayMergeWorkflows says, empty for none.
func withoutWorkflowsRight(pull int, missing string) string {
	if missing == "" {
		return ""
	}
	return fmt.Sprintf("pull request #%d changes workflow files the accepted text releases, but %s; until then a person has to merge it", pull, missing)
}

// askLast asks what may have changed since the request, right before the merge
// call: a withdrawal, a pause, the train of the base and a base that moved. It
// reports false when the merge may go ahead; decided without a type leaves the
// request without an outcome.
func (r merger) askLast(ctx context.Context, repo string, state events.PullState, m mergeRequest, workflows bool, o *flow.MergeOutcome) (string, bool) {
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
			m.board(state.BaseRef, workflows)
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
func (r merger) judgeMerge(ctx context.Context, repo string, state events.PullState, m mergeRequest, o *flow.MergeOutcome) (string, bool) {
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
	branch, marked, err := m.replay(ctx)
	if err != nil {
		o.Error = err.Error()
		return flow.EventMergeFailed, true
	}
	if why := againstReplay(branch, marked, state); why != "" {
		o.Head, o.BaseChecks, o.BaseRef = state.Head, state.BaseChecks, state.BaseRef
		o.Reason, o.Error = RefusedReplayBase, why
		return flow.EventMergeRefused, true
	}
	return judge(state, m, o)
}

// againstReplay says why a replay run forbids the merge, empty when it does
// not. branch is that of its item, empty for an item of no run; marked says
// that the repository is a sandbox.
func againstReplay(branch string, marked bool, state events.PullState) string {
	switch {
	case branch == "":
	case state.BaseRef != branch:
		return "a pull request of a replay run is merged into " + branch + " only"
	case !marked && state.State == events.StateOpen:
		return store.ReplayNoSandbox
	}
	return ""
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
