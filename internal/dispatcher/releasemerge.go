// The branch, pull request, approval and merge of a release candidate (ADR
// 0008). Nothing reaches the default branch without the approval a person
// wrote to the log: the merge looks for it there, and reads the pull request
// and the default branch right before the call.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// EventReleaseOpenRequested, EventReleasePullRequested and
// EventReleaseMergeRequested record the opening, a read and the merge of the
// pull request of a release; their outcomes are flow.EventReleaseOpened,
// flow.EventReleaseRead and flow.EventReleaseMergeAnswered.
const (
	EventReleaseOpenRequested  = "release.open_requested"
	EventReleasePullRequested  = "release.pull_requested"
	EventReleaseMergeRequested = "release.merge_requested"
)

// Prefixes of the keys of the answers to such requests.
const (
	keyReleaseOpened = "openanswer/"
	keyReleaseRead   = "pullanswer/"
	keyReleaseMerged = "mergeanswer/"
)

// ApproveRelease records the approval of the candidate that waits, by the user
// of the repository. candidate is its version, or its commit when it has none.
func ApproveRelease(ctx context.Context, s *store.Store, user, repo, candidate string) (store.ItemRef, error) {
	item, err := s.LatestRelease(ctx, repo)
	if errors.Is(err, store.ErrNotFound) || (err == nil && slices.Contains(flow.ReleaseEndSteps(), item.Step)) {
		return store.ItemRef{}, fmt.Errorf("no release of %s is running", repo)
	}
	if err != nil {
		return store.ItemRef{}, err
	}
	if user != item.Owner {
		return store.ItemRef{}, fmt.Errorf("%s is not the user of %s", user, item.Ref.Repo)
	}
	var st flow.ReleaseState
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &st); err != nil {
			return store.ItemRef{}, fmt.Errorf("the state of %s: %w", item.Ref, err)
		}
	}
	waits := item.Step == flow.StepApproval || item.Step == flow.StepAsking && st.Asks == flow.AsksFaults
	if !waits || st.Candidate == nil {
		return store.ItemRef{}, fmt.Errorf("%s waits for no approval: it is in %s", item.Ref, item.Step)
	}
	if candidate != st.Candidate.Name() {
		return store.ItemRef{}, fmt.Errorf("%s waits for the approval of %s, not of %s", item.Ref, st.Candidate.Name(), candidate)
	}
	payload, err := json.Marshal(flow.ReleaseApproval{User: user, Commit: st.Candidate.Commit})
	if err != nil {
		return store.ItemRef{}, err
	}
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: fmt.Sprintf("release-approve/%s/%d", item.Ref, item.ProcessedPosition),
		Type: flow.EventReleaseApprove, Item: &item.Ref, Payload: payload,
	})
	return item.Ref, err
}

// releaseNow is what the writes of a release pull request see of it: its item,
// its state and its log.
type releaseNow struct {
	item   store.Item
	state  flow.ReleaseState
	events []store.Event
}

func (r *Reactor) releaseNow(ctx context.Context, held store.Held, ref store.ItemRef) (releaseNow, error) {
	var now releaseNow
	if r.releaseHost == nil {
		return now, errNoCodeHost
	}
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		if now.item, err = r.store.GetItemTx(ctx, tx, ref); err != nil {
			return err
		}
		if err := json.Unmarshal(now.item.State, &now.state); err != nil {
			return err
		}
		now.events, err = r.store.EventsAfterTx(ctx, tx, ref, 0)
		return err
	})
	return now, err
}

// openRelease makes the branch and the pull request, unless the release was
// stopped or went on.
func (r *Reactor) openRelease(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) flow.ReleaseOpened {
	answer, err := func() (flow.ReleaseOpened, error) {
		now, err := r.releaseNow(ctx, held, ref)
		if err != nil {
			return flow.ReleaseOpened{}, err
		}
		if stopAsked(now) || now.state.Branch != q.Name || now.state.Commit != q.Commit ||
			(now.item.Step != flow.StepPreparing && now.item.Step != flow.StepAsking) {
			return flow.ReleaseOpened{}, errors.New("the release does not open this pull request any more")
		}
		title, body := releaseText(ref, now.state)
		return r.releaseHost.OpenRelease(ctx, ref.Repo, q.Name, q.Commit, title, body)
	}()
	answer.Request, answer.Branch = q.Request, q.Name
	if err != nil {
		answer.Error = err.Error()
	}
	return answer
}

// releaseText is the title and body of the pull request of a candidate. What a
// session wrote is in a code block, where GitHub neither closes issues nor
// mentions anybody.
func releaseText(ref store.ItemRef, st flow.ReleaseState) (string, string) {
	name := st.Commit
	if st.Candidate != nil {
		name = st.Candidate.Name()
	}
	items := make([]string, len(st.Items))
	for i, n := range st.Items {
		items[i] = "- #" + strconv.Itoa(n)
	}
	body := fmt.Sprintf("Candidate of %s at commit %s. Nothing is pushed to this branch.\n\n"+
		"Approve it with `partition release approve`, or merge it with a merge commit. Closing it stops the release.\n",
		ref, st.Commit)
	if len(items) > 0 {
		body += "\nItems:\n" + strings.Join(items, "\n") + "\n"
	}
	if st.Summary != "" {
		body += "\n```text\n" + strings.ReplaceAll(st.Summary, "```", "'''") + "\n```\n"
	}
	return "release: candidate " + name, body
}

// readRelease reads the pull request of a candidate.
func (r *Reactor) readRelease(ctx context.Context, ref store.ItemRef, q runRequest) flow.ReleaseRead {
	var answer flow.ReleaseRead
	err := errNoCodeHost
	if r.releaseHost != nil {
		answer, err = r.releaseHost.ReadRelease(ctx, ref.Repo, q.Pull, q.Commit)
	}
	answer.Request, answer.Pull = q.Request, q.Pull
	if err != nil {
		answer.Error = err.Error()
	}
	return answer
}

// approved says whether a person approved the commit: the release is merging
// it, and the log holds the approval.
func approved(now releaseNow, commit string) bool {
	return now.item.Step == flow.StepMerging && now.state.Approved == commit &&
		slices.ContainsFunc(now.events, func(e store.Event) bool {
			var a flow.ReleaseApproval
			return e.Source == store.SourceDispatcher && e.Type == flow.EventReleaseApprove &&
				json.Unmarshal(e.Payload, &a) == nil && a.Commit == commit
		})
}

// stopAsked says whether the log holds a stop of the release.
func stopAsked(now releaseNow) bool {
	return slices.ContainsFunc(now.events, func(e store.Event) bool {
		return e.Source == store.SourceDispatcher && e.Type == flow.EventReleaseStop
	})
}

// mergeRelease reads the pull request and the default branch and merges when
// nothing stands against it: after a stop it merges nothing. It reports true when a pause came first, which
// leaves the request open.
func (r *Reactor) mergeRelease(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) (flow.ReleaseRead, bool) {
	fail := func(err error) (flow.ReleaseRead, bool) {
		return flow.ReleaseRead{Request: q.Request, Pull: q.Pull, Error: err.Error()}, false
	}
	now, err := r.releaseNow(ctx, held, ref)
	if err != nil {
		return fail(err)
	}
	if !approved(now, q.Commit) {
		return fail(errors.New("no person approved this commit"))
	}
	if r.host == nil {
		return fail(errNoCodeHost)
	}
	read := r.readRelease(ctx, ref, q)
	if read.Error != "" || read.Merged || read.Closed || read.Contained || read.Changed || read.Workflows ||
		read.Head != q.Commit || read.Checks != "success" {
		return read, false
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return fail(err)
	}
	// Right before the call, so that a stop of the meantime counts.
	if now, err = r.releaseNow(ctx, held, ref); err != nil {
		return fail(err)
	}
	if stopAsked(now) {
		return read, false
	}
	if _, paused := pauses.Covering(ref.Repo); paused {
		return flow.ReleaseRead{}, true
	}
	sha, merr := r.host.Merge(ctx, ref.Repo, q.Pull, q.Commit, "merge")
	if merr == nil {
		read.Merged, read.MergeCommit = true, sha
		return read, false
	}
	// A call that failed may have merged all the same.
	if again := r.readRelease(ctx, ref, q); again.Error == "" {
		read = again
	}
	if !read.Merged {
		read.Refused = merr.Error()
	}
	return read, false
}
