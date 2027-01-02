// A conflict of a release pull request (#447): the reader records it, and here
// a task of the kind flow.KindSync is started for it, whose session merges the
// default branch into a branch of its own and opens a pull request into the
// release branch. The dispatcher pushes nothing; the flow has that pull request
// reviewed and merged, and what it leaves to a person is told here. All is done
// from the log, so a restart or a pause starts no second session.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the sync of releases; all are of no item.
const (
	// EventSyncCommented records the comment about an events.SyncStopped.
	EventSyncCommented = "release.sync_commented"
	// EventSyncChecked records that the pull request of a sync task was looked
	// at.
	EventSyncChecked = "release.sync_checked"
)

// Reasons of an events.SyncStopped.
const (
	syncBudget = "budget"
	syncMerge  = "merge"
	syncLeft   = "left"
)

const (
	keySyncCommented = "commented/"
	keySyncChecked   = "sync-checked/"
)

// SyncHost is what the sync of releases asks of the code host.
type SyncHost interface {
	// CommentRelease writes a comment that starts with mark on the pull
	// request, unless one does already. An error that is github.ErrForbidden or
	// github.ErrNotFound says that a repeat changes nothing.
	CommentRelease(ctx context.Context, repo string, pull int, mark, body string) error
	// Contains reports whether head contains the commit.
	Contains(ctx context.Context, repo, commit, head string) (bool, error)
	// PullOpen reports whether the pull request is neither closed nor merged.
	PullOpen(ctx context.Context, repo string, pull int) (bool, error)
}

type syncStopped struct {
	Repo   string `json:"repo"`
	Pull   int    `json:"pull"`
	Reason string `json:"reason"`
	// Budget is the conflict budget that is used, Task and Proposed the task
	// and its pull request that lack a merge.
	Budget   int `json:"budget,omitempty"`
	Task     int `json:"task,omitempty"`
	Proposed int `json:"proposed,omitempty"`
	// Why says why the pull request of a session is not merged.
	Why string `json:"why,omitempty"`
}

type releaseRef struct {
	repo string
	pull int
}

// syncState is what the log says of one release pull request.
type syncState struct {
	conflict store.Event
	release  events.ReleasePull
	// clean is the position of the last release.clean, 0 for none.
	clean int64
}

// syncStore is what the sync of releases needs of the store.
type syncStore interface {
	repoEventStore
	appendStore
	eventByKeyStore
	Pauses(ctx context.Context) (store.Pauses, error)
	// CauseTasks returns the tasks of a flow whose cause starts with prefix, the
	// oldest first.
	CauseTasks(ctx context.Context, repo, flowName, requested, prefix string) ([]store.CauseTask, error)
	EventsAfter(ctx context.Context, item store.ItemRef, position int64) ([]store.Event, error)
}

// syncSettings are those of the repositories that the sync of releases follows.
type syncSettings interface {
	Route(repo string, labels []string) (flowName string, version int, policy flow.Policy, err error)
	Accepting(repo string) bool
}

// releaseSyncs follows the release pull requests that conflict.
type releaseSyncs struct {
	store     syncStore
	settings  func() syncSettings
	startTask func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error)
	// host is nil while the dispatcher does not read GitHub.
	host SyncHost
	log  *slog.Logger
	// calls holds the wait of the failed calls, by the key of what is owed.
	calls callRetries
}

func (r releaseSyncs) routine(every time.Duration) routine {
	return routine{name: "release-sync", every: every, onEvent: true, run: r.syncReleases}
}

// syncReleases starts the session of each conflicting release pull request that
// is due, checks the pull requests of those that are done and writes the
// comments that are owed.
func (r releaseSyncs) syncReleases(ctx context.Context) error {
	set := r.settings()
	states, order, err := r.syncStates(ctx)
	if err != nil || len(order) == 0 {
		return err
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, ref := range order {
		st := states[ref]
		tasks, err := r.store.CauseTasks(ctx, ref.repo, flow.KindSync, flow.EventTaskRequested, strconv.Itoa(ref.pull)+"/")
		if err != nil {
			return errors.Join(failed, err)
		}
		if err := r.checkSyncs(ctx, ref, tasks); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the sync of %s#%d: %w", ref.repo, ref.pull, err))
		}
		if _, paused := pauses.Covering(ref.repo); paused || st.conflict.Position < st.clean || !set.Accepting(ref.repo) {
			continue
		}
		if err := r.startSync(ctx, set, st, tasks); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the sync of %s#%d: %w", ref.repo, ref.pull, err))
		}
	}
	return errors.Join(failed, r.commentSyncs(ctx, set))
}

// syncStates are the release pull requests that ever conflicted.
func (r releaseSyncs) syncStates(ctx context.Context) (map[releaseRef]*syncState, []releaseRef, error) {
	states := map[releaseRef]*syncState{}
	var order []releaseRef
	for _, typ := range []string{events.ReleaseConflicting, events.ReleaseClean} {
		all, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, typ, time.Time{})
		if err != nil {
			return nil, nil, err
		}
		for _, ev := range all {
			var p events.ReleasePull
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			ref := releaseRef{p.Repo, p.Pull}
			st := states[ref]
			switch {
			case typ == events.ReleaseClean:
				if st != nil {
					st.clean = ev.Position
				}
			case st == nil:
				states[ref], order = &syncState{conflict: ev, release: p}, append(order, ref)
			default:
				st.conflict, st.release = ev, p
			}
		}
	}
	return states, order, nil
}

// syncUse is what the tasks of a release pull request say about its last
// conflict.
type syncUse struct {
	// cause is that of the task of the conflict: the pull request and its heads.
	cause string
	// used is the number of sessions since the pull request was last clean.
	used int
	// open says that a task of the pull request goes on, had that one was of
	// this conflict, and failed that the last of these failed.
	open, had, failed bool
}

func syncUseOf(st *syncState, tasks []store.CauseTask) syncUse {
	use := syncUse{cause: fmt.Sprintf("%d/%s/%s", st.release.Pull, st.release.Head, st.release.Base)}
	for _, t := range tasks {
		if !slices.Contains(flow.TaskSteps(), t.Step) {
			use.open = true
		}
		if t.Cause == use.cause {
			use.had, use.failed = true, t.Step == flow.StepFailed
		}
		if t.Requested > st.clean {
			use.used += t.Sessions
		}
	}
	return use
}

// settled says that nothing is due for the conflict, whatever the budget: a task
// goes on, or the one of these heads did not fail.
func (u syncUse) settled() bool { return u.open || u.had && !u.failed }

// syncStep is what a conflict needs next.
type syncStep int

const (
	syncNothing syncStep = iota
	// syncStart starts a session, syncStop asks for a person.
	syncStart
	syncStop
)

// next decides with the budget of sessions. A failed session of the same heads
// gets no second one, but with the budget used a person is asked.
func (u syncUse) next(budget int) syncStep {
	switch {
	case u.settled():
		return syncNothing
	case u.used >= budget:
		return syncStop
	case u.had:
		return syncNothing
	}
	return syncStart
}

// startSync starts the session of the last conflict, unless one of the pull
// request is open or its pair of heads had one. With the budget used it asks
// for a person instead, also when the session of that pair failed. Both only
// while the release pull request is open: the log does not say so.
func (r releaseSyncs) startSync(ctx context.Context, set syncSettings, st *syncState, tasks []store.CauseTask) error {
	p := st.release
	use := syncUseOf(st, tasks)
	if use.settled() {
		return nil
	}
	_, _, policy, err := set.Route(p.Repo, nil)
	if err != nil {
		return err
	}
	budget := policy.ConflictBudget
	if budget == 0 {
		budget = flow.DefaultConflictBudget
	}
	stopKey := fmt.Sprintf("sync-stopped/%s#%d/%d", p.Repo, p.Pull, st.clean)
	next := use.next(budget)
	switch next {
	case syncNothing:
		return nil
	case syncStop:
		if ev, err := r.store.EventByKey(ctx, store.SourceDispatcher, stopKey); err != nil || ev != nil {
			return err
		}
	}
	if open, err := r.releaseOpen(ctx, st); err != nil || !open {
		return err
	}
	if next == syncStop {
		return r.stopSync(ctx, stopKey, syncStopped{Repo: p.Repo, Pull: p.Pull, Reason: syncBudget, Budget: budget})
	}
	ref, started, err := r.startTask(ctx, TaskRequest{
		Kind: flow.KindSync, Repo: p.Repo, Cause: use.cause, Input: syncInput(p),
		Base: p.Branch, Ref: fmt.Sprintf("partition/sync-%d-%s-%s", p.Pull, short(p.Head), short(p.Base)),
		Limit: budget - use.used,
	})
	if started {
		r.log.Info("session of a conflicting release pull request started", "item", ref.String(), "pull", p.Pull,
			"head", p.Head, "base", p.Base, "used", use.used, "budget", budget)
	}
	return err
}

// errReleaseClosed makes the next question about a closed release pull request
// wait, as one that failed does.
var errReleaseClosed = errors.New("the release pull request is not open")

// releaseOpen asks whether the pull request of the last conflict is open. A
// closed one gets no event, so it is asked again, ever more rarely: it may be
// reopened.
func (r releaseSyncs) releaseOpen(ctx context.Context, st *syncState) (bool, error) {
	if r.host == nil {
		return false, errNoCodeHost
	}
	key := fmt.Sprintf("sync-open/%d", st.conflict.Position)
	if r.calls.waits(key) {
		return false, nil
	}
	open, err := r.host.PullOpen(ctx, st.release.Repo, st.release.Pull)
	switch {
	case err != nil:
		r.calls.tried(key, err)
		return false, err
	case !open:
		r.calls.tried(key, errReleaseClosed)
	default:
		r.calls.tried(key, nil)
	}
	return open, nil
}

func short(commit string) string { return commit[:min(len(commit), 12)] }

// syncInput is what the prompt says about the conflict. Names of branches are
// written as code, so that they mention nobody and link nothing.
func syncInput(p events.ReleasePull) string {
	return fmt.Sprintf("Release pull request #%d, from the release branch %s into the default branch %s, conflicts.\n"+
		"Head of the release branch: %s\nHead of the default branch: %s\n",
		p.Pull, events.Code(p.Branch), events.Code(p.BaseBranch), p.Head, p.Base)
}

// checkSyncs looks once at each finished task. One that left its pull request
// to a person tells them. The pull request of a task that is done has to
// contain both heads of its conflict, which a rebase or a squash would not; the
// merge of v2 of the flow has looked at that already, v1 merges nothing.
func (r releaseSyncs) checkSyncs(ctx context.Context, ref releaseRef, tasks []store.CauseTask) error {
	var failed error
	for _, t := range tasks {
		if t.Step != flow.StepDone && t.Step != flow.StepFailed {
			continue
		}
		key := keySyncChecked + t.Ref.String()
		if ev, err := r.store.EventByKey(ctx, store.SourceDispatcher, key); err != nil {
			return err
		} else if ev != nil {
			continue
		}
		if r.calls.waits(key) {
			continue
		}
		err := r.checkSync(ctx, ref, t, key)
		r.calls.tried(key, err)
		failed = errors.Join(failed, err)
	}
	return failed
}

func (r releaseSyncs) checkSync(ctx context.Context, ref releaseRef, t store.CauseTask, key string) error {
	if r.host == nil {
		return errNoCodeHost
	}
	all, err := r.store.EventsAfter(ctx, t.Ref, 0)
	if err != nil {
		return err
	}
	var result struct {
		Number     int    `json:"number"`
		HeadCommit string `json:"head_commit"`
	}
	if t.Step == flow.StepFailed {
		for _, ev := range all {
			if ev.Type != flow.EventSyncLeft || ev.Source != store.SourceDispatcher {
				continue
			}
			var left flow.SyncLeft
			if err := json.Unmarshal(ev.Payload, &left); err != nil {
				return fmt.Errorf("event %d: %w", ev.Position, err)
			}
			// Nobody is asked to look at a closed or merged one.
			open, err := r.host.PullOpen(ctx, ref.repo, ref.pull)
			if err != nil {
				return err
			}
			if open {
				if err := r.stopSync(ctx, "sync-left/"+t.Ref.String(), syncStopped{
					Repo: ref.repo, Pull: ref.pull, Reason: syncLeft, Task: t.Ref.Number, Proposed: left.Pull, Why: left.Why,
				}); err != nil {
					return err
				}
			}
		}
		_, _, err = r.store.AppendEvent(ctx, store.NewEvent{Source: store.SourceDispatcher, Key: key, Type: EventSyncChecked})
		return err
	}
	for _, ev := range all {
		var p struct {
			Outcome string          `json:"outcome"`
			Result  json.RawMessage `json:"result"`
		}
		if ev.Type != store.EventJobResult || json.Unmarshal(ev.Payload, &p) != nil || p.Outcome != "succeeded" {
			continue
		}
		if err := json.Unmarshal(p.Result, &result); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
	}
	// The cause is the pull request and both heads.
	for _, commit := range strings.Split(t.Cause, "/")[1:] {
		ok, err := r.host.Contains(ctx, ref.repo, commit, result.HeadCommit)
		if err != nil {
			return err
		}
		if !ok {
			// Nobody is asked to look at a closed or merged one.
			open, err := r.host.PullOpen(ctx, ref.repo, ref.pull)
			if err != nil {
				return err
			}
			if !open {
				break
			}
			err = r.stopSync(ctx, "sync-lost/"+t.Ref.String(), syncStopped{
				Repo: ref.repo, Pull: ref.pull, Reason: syncMerge, Task: t.Ref.Number, Proposed: result.Number,
			})
			if err != nil {
				return err
			}
			break
		}
	}
	_, _, err = r.store.AppendEvent(ctx, store.NewEvent{Source: store.SourceDispatcher, Key: key, Type: EventSyncChecked})
	return err
}

// stopSync records once, by its key, that a person has to look.
func (r releaseSyncs) stopSync(ctx context.Context, key string, s syncStopped) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, duplicate, err := r.store.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: events.SyncStopped, Payload: data,
	})
	if err == nil && !duplicate {
		r.log.Warn("a release pull request needs a person", "repo", s.Repo, "pull", s.Pull, "reason", s.Reason)
	}
	return err
}

// commentSyncs settles the comments that are owed. A call that fails is tried
// again after a wait.
func (r releaseSyncs) commentSyncs(ctx context.Context, set syncSettings) error {
	stops, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, events.SyncStopped, time.Time{})
	if err != nil {
		return err
	}
	var failed error
	for _, ev := range stops {
		done := keySyncCommented + ev.Key
		if done, err := r.store.EventByKey(ctx, store.SourceDispatcher, done); err != nil {
			return errors.Join(failed, err)
		} else if done != nil {
			continue
		}
		if r.calls.waits(done) {
			continue
		}
		var s syncStopped
		if err := json.Unmarshal(ev.Payload, &s); err != nil {
			return errors.Join(failed, fmt.Errorf("event %d: %w", ev.Position, err))
		}
		if !set.Accepting(s.Repo) {
			continue
		}
		dropped, err := r.commentSync(ctx, ev.Key, s)
		r.calls.tried(done, err)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("the comment on %s#%d: %w", s.Repo, s.Pull, err))
			continue
		}
		if err := r.settleComment(ctx, done, s, dropped); err != nil {
			return errors.Join(failed, err)
		}
	}
	return failed
}

// commentSync writes the comment about the stop with the key, unless its pull
// request is closed or merged. It returns the events.Dropped… code of one that
// is not written and never will be, and an error only for a call to repeat.
func (r releaseSyncs) commentSync(ctx context.Context, key string, s syncStopped) (dropped string, err error) {
	if r.host == nil {
		return "", errNoCodeHost
	}
	open, err := r.host.PullOpen(ctx, s.Repo, s.Pull)
	if err == nil && !open {
		return events.DroppedClosed, nil
	}
	if err == nil {
		err = r.host.CommentRelease(ctx, s.Repo, s.Pull, "<!-- partition: "+key+" -->", syncComment(s))
	}
	switch {
	case errors.Is(err, github.ErrForbidden):
		dropped = events.DroppedForbidden
	case errors.Is(err, github.ErrNotFound):
		dropped = events.DroppedNotFound
	default:
		return "", err
	}
	r.log.Error("the comment on a release pull request is given up, a person has to look at it",
		"repo", s.Repo, "pull", s.Pull, "code", dropped, "error", err)
	return dropped, nil
}

// settleComment records that the comment of a stop is written, or with the code
// dropped that it is not and why. Both have the key done, so it is owed no more.
func (r releaseSyncs) settleComment(ctx context.Context, done string, s syncStopped, dropped string) error {
	ev := store.NewEvent{Source: store.SourceDispatcher, Key: done, Type: EventSyncCommented}
	if dropped != "" {
		data, err := json.Marshal(events.CommentDropped{Repo: s.Repo, Pull: s.Pull, Code: dropped, Text: syncComment(s)})
		if err != nil {
			return err
		}
		ev.Type, ev.Payload = events.SyncCommentDropped, data
	}
	_, _, err := r.store.AppendEvent(context.WithoutCancel(ctx), ev)
	return err
}

func syncComment(s syncStopped) string {
	if s.Reason == syncLeft {
		return fmt.Sprintf("The pull request #%d, which a session opened to resolve a conflict of this one, is not merged by partition: "+
			"%s. A person has to look at it.", s.Proposed, s.Why)
	}
	if s.Reason == syncMerge {
		return fmt.Sprintf("The pull request #%d, which a session opened to resolve a conflict of this one, does not contain "+
			"both heads of the conflict: a commit was rebased, squashed or left out. Do not merge it as it is.", s.Proposed)
	}
	return fmt.Sprintf("This pull request conflicts, and the budget of %d sessions that resolve conflicts is used. "+
		"A person has to resolve it. The sessions are counted anew once it is clean.", s.Budget)
}
