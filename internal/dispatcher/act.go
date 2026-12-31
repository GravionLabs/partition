package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// keyWriteDone is the prefix of the key of the outcome of a write that is
// done; the id of the write, which is its key, follows.
const keyWriteDone = "done/"

// writeClose is the kind of the tracker write that closes the issue of an item
// whose pull request is merged, whoever merged it. No flow asks for it: it
// follows from the merge.
const writeClose = "close"

// writeDeleteBranch is the kind of the tracker write that deletes the branch
// of the merged pull request of an item. It is tried by time like a close.
const writeDeleteBranch = "delete_branch"

// writeMirror is the kind of a tracker write only a version before #1149 asked
// for: the step as a status, which an issue on GitHub does not have. One it left
// open is done without a call. The release after the one with #1149 drops it.
const writeMirror = "mirror"

// The wait before a failed close is tried again without an event of its item,
// which a merged item may never get. It doubles with each failure.
const (
	closeRetry    = time.Minute
	closeRetryMax = time.Hour
)

// timedWrite names the writes of one kind of an item.
type timedWrite struct {
	ref  store.ItemRef
	kind string
}

// retry is when a failed write is tried again, and the wait that led there.
type retry struct {
	at   time.Time
	wait time.Duration
}

// write is a requested tracker write.
type write struct {
	ID     string      `json:"id"`
	Action flow.Action `json:"action"`
	// position and at are those of the event that asks for it.
	position int64
	at       time.Time
}

// act does the merges and the reads of the item without an outcome and, when
// writes are due, the tracker writes that are not done yet; closeDue makes only
// a close due. It records each outcome as
// an event right after its call, in a transaction of its own:
// tracker.write_done, or tracker.write_failed with the error keyed by the
// triggering position; item.merge_done, item.merge_refused or
// item.merge_failed; item.pull_read. The item's lock is held throughout, so no other
// goroutine does the same call meanwhile, but no transaction is open during a
// call to GitHub: a slow call does not run into the query timeout, and a
// recorded outcome is never rolled back by a later one. It reports whether it
// did anything.
func (r *Reactor) act(ctx context.Context, ref store.ItemRef, after int64, writesDue, closeDue bool) (bool, error) {
	ctx, set := r.pin(ctx)
	ran := false
	// A train is changed only outside the hold of an item: the driver of the
	// trains holds items while it holds its own lock.
	var boarding, refused []boarder
	merging, order := r.merger(), r.mergeOrder()
	err := r.store.HoldItem(ctx, ref, func(ctx context.Context, held store.Held) error {
		facts := r.itemReads(held)
		var writes []write
		var merges []pendingMerge
		var reads []pendingRead
		var bases []pendingBaseRead
		var runs []pendingRun
		var tests []pendingTest
		err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			var holds []pendingMerge
			var err error
			writes, merges, holds, reads, bases, runs, tests, err = r.pending(ctx, tx, ref)
			if err != nil {
				return err
			}
			// A pause leaves every merge open; once it is over, the held
			// ones are asked for.
			pauses, err := r.store.PausesTx(ctx, tx)
			if err != nil {
				return err
			}
			if _, paused := pauses.Covering(ref.Repo); paused {
				merges = nil
				// Nor is a workflow started, or a release merged or opened.
				runs = slices.DeleteFunc(runs, func(q pendingRun) bool {
					return q.typ == EventReleaseStartRequested || q.typ == EventReleaseOpenRequested ||
						q.typ == EventReleaseMergeRequested
				})
				return nil
			}
			for _, h := range holds {
				data, err := json.Marshal(h.mergeRequest)
				if err != nil {
					return err
				}
				h.key = keyReleased + h.key
				if err := r.appendTx(ctx, tx, ref, EventMergeRequested, h.key, data); err != nil {
					return err
				}
				merges = append(merges, h)
			}
			return nil
		})
		if err != nil {
			return err
		}
		writes = r.dueWrites(ref, writes, writesDue, closeDue)
		merges, err = r.trainDriver().without(ctx, ref, merges)
		if err != nil {
			return err
		}
		// A merge that waits for another one is no work of this pass, or the
		// passes of the item would not end.
		merges, first, err := order.due(ctx, ref, merges, func(ctx context.Context, position int64) (bool, error) {
			return merging.withdrawnSince(ctx, facts, ref, position)
		})
		if err != nil {
			return err
		}
		ran = len(writes) > 0 || len(merges) > 0 || len(reads) > 0 || len(bases) > 0 || len(runs) > 0 || len(tests) > 0
		record := func(typ, key string, payload any) error { return r.recordHeld(ctx, held, ref, typ, key, payload) }
		if boarding, refused, err = r.actMerges(ctx, held, ref, merges, first); err != nil {
			return err
		}
		for _, q := range reads {
			answer := merging.readPull(ctx, ref, q.readRequest)
			if err := ctx.Err(); err != nil {
				// A stop is no answer: the request stays open and is done
				// again after the restart.
				return err
			}
			r.log.Info("pull request read", "item", ref.String(), "pull", q.Pull, "head", answer.Head,
				"conflict", answer.Conflict, "error", answer.Error)
			if err := record(flow.EventPullRead, keyPullRead+q.key, answer); err != nil {
				return fmt.Errorf("recording the read of #%d: %w", q.Pull, err)
			}
		}
		for _, q := range bases {
			answer := r.readBase(ctx, held, ref, q.baseReadRequest)
			if err := ctx.Err(); err != nil {
				// A stop is no answer: the request is done again after the
				// restart.
				return err
			}
			r.log.Info("base read", "item", ref.String(), "commits", len(answer.Commits), "error", answer.Error)
			if err := record(flow.EventBaseRead, keyBaseRead+q.key, answer); err != nil {
				return fmt.Errorf("recording the read of the base: %w", err)
			}
		}
		for _, q := range runs {
			var typ, key string
			var answer any
			switch q.typ {
			case EventReleaseCheckRequested:
				started, err := r.startCheck(ctx, held, ref, q.runRequest)
				if err != nil {
					return fmt.Errorf("starting the check of the release: %w", err)
				}
				r.log.Info("release check started", "item", ref.String(), "task", started.Task)
				typ, key, answer = flow.EventCheckStarted, keyCheckStarted+q.key, started
			case EventReleaseOpenRequested:
				opened := r.openRelease(ctx, held, ref, q.runRequest)
				r.log.Info("release pull request", "item", ref.String(), "pull", opened.Pull,
					"refused", opened.Refused, "error", opened.Error)
				typ, key, answer = flow.EventReleaseOpened, keyReleaseOpened+q.key, opened
			case EventReleasePullRequested:
				read := r.readRelease(ctx, ref, q.runRequest)
				r.log.Info("release pull request read", "item", ref.String(), "pull", q.Pull, "merged", read.Merged,
					"checks", read.Checks, "changed", read.Changed, "error", read.Error)
				typ, key, answer = flow.EventReleaseRead, keyReleaseRead+q.key, read
			case EventReleaseMergeRequested:
				read, paused := r.mergeRelease(ctx, held, ref, q.runRequest)
				if paused {
					// The request stays open.
					continue
				}
				r.log.Info("release merge", "item", ref.String(), "pull", q.Pull, "head", q.Commit, "merged", read.Merged,
					"refused", read.Refused, "error", read.Error)
				typ, key, answer = flow.EventReleaseMergeAnswered, keyReleaseMerged+q.key, read
			case EventReleaseFollowRequested:
				read := r.readReleaseRun(ctx, held, ref, q.runRequest)
				r.log.Info("release run read", "item", ref.String(), "status", read.Status,
					"conclusion", read.Conclusion, "error", read.Error)
				typ, key, answer = flow.EventReleaseRunAnswered, keyFollowRead+q.key, read
			case EventReleaseStartRequested:
				started := r.startRun(ctx, held, ref, q.runRequest)
				r.log.Info("run started", "item", ref.String(), "name", q.Name, "found", started.Run != nil, "error", started.Error)
				typ, key, answer = flow.EventRunStarted, keyRunStarted+q.key, started
			case EventReleaseFaultsWriteRequested:
				written := r.writeFaults(ctx, held, ref, q.runRequest)
				r.log.Info("faults written", "item", ref.String(), "faults", len(written.Faults), "error", written.Error)
				typ, key, answer = flow.EventFaultsWritten, keyFaultsWritten+q.key, written
			case EventReleaseFaultsReadRequested:
				read := r.readFaults(ctx, held, ref, q.runRequest)
				r.log.Info("fault issues read", "item", ref.String(), "issues", len(read.Issues), "error", read.Error)
				typ, key, answer = flow.EventFaultsRead, keyFaultsRead+q.key, read
			default:
				read := r.readRun(ctx, held, ref, q.runRequest)
				r.log.Info("run read", "item", ref.String(), "run", q.Run, "status", read.Status,
					"conclusion", read.Conclusion, "error", read.Error)
				typ, key, answer = flow.EventRunRead, keyRunRead+q.key, read
			}
			if err := ctx.Err(); err != nil {
				// A stop is no answer: after the restart a started run is
				// found by its name.
				return err
			}
			if err := record(typ, key, answer); err != nil {
				return fmt.Errorf("recording the run of the candidate: %w", err)
			}
		}
		for _, q := range tests {
			started := r.startTest(ctx, held, ref, q.testRequest)
			if err := ctx.Err(); err != nil {
				// A stop is no answer: after the restart a started task is
				// found by its cause.
				return err
			}
			r.log.Info("test started", "item", ref.String(), "cause", q.Name, "task", started.Task, "error", started.Error)
			if err := record(flow.EventTestStarted, keyTestStarted+q.key, started); err != nil {
				return fmt.Errorf("recording the start of the test: %w", err)
			}
		}
		unlabeled := false
		for _, w := range writes {
			// A handover that is still to be written would set the label
			// again: its removal waits for it.
			if w.Action.Kind == writeUnmark && unlabeled {
				continue
			}
			var failure error
			withheld := false
			outcome := map[string]any{"id": w.ID, "kind": w.Action.Kind}
			switch w.Action.Kind {
			case flow.ActionPublishReport:
				withheld, failure = r.publish(ctx, ref, w.Action)
			case flow.ActionFileFaults:
				failure = r.fileFaults(ctx, held, ref, w)
			case writeDeleteBranch:
				branch, kept, err := r.deleteBranch(ctx, set, ref, w.Action.Pull)
				failure = err
				if kept != "" {
					r.log.Info("branch kept", "item", ref.String(), "pull", w.Action.Pull, "branch", branch, "reason", kept)
					outcome["branch"], outcome["kept"] = branch, kept
				}
			default:
				failure = r.write(ctx, ref, w.Action)
			}
			typ, key := events.TrackerWriteDone, keyWriteDone+w.ID
			unlabeled = unlabeled || (failure != nil && w.Action.Kind == flow.ActionHandover)
			if timed(w.Action.Kind) {
				r.writeTried(ref, w.Action.Kind, failure)
			}
			if failure != nil {
				r.log.Warn("tracker write failed", "item", ref.String(), "kind", w.Action.Kind, "error", failure)
				outcome["error"] = failure.Error()
				typ, key = events.TrackerWriteFailed, fmt.Sprintf("failed/%s/%d", w.ID, after)
			} else {
				r.log.Info("tracker written", "item", ref.String(), "kind", w.Action.Kind)
			}
			var err error
			if w.Action.Kind == flow.ActionPublishReport && failure == nil {
				// One transaction: the item waits for the event, and a done
				// write is not done again.
				err = r.recordPublished(context.WithoutCancel(ctx), held, ref, w.ID, outcome,
					flow.ReportPublished{Report: w.Action.Report, Withheld: withheld})
			} else {
				err = record(typ, key, outcome)
			}
			if err != nil {
				return fmt.Errorf("recording the %s write: %w", w.Action.Kind, err)
			}
			if failure == nil && (w.Action.Kind == writeClose || w.Action.Kind == flow.ActionPublishReport && !withheld) {
				r.closed(ref.Repo)
			}
		}
		return nil
	})
	if err != nil {
		return ran, err
	}
	return ran, r.trainDriver().boardAll(ctx, ref, boarding, refused)
}

// actMerges does the merges of an item and records their outcomes. It returns
// those that get on a train instead, and those whose base gets none.
func (r *Reactor) actMerges(ctx context.Context, held store.Held, ref store.ItemRef, merges []pendingMerge,
	first []store.ConflictedItem) (boarding, refused []boarder, err error) {
	merging, order, facts := r.merger(), r.mergeOrder(), r.itemReads(held)
	for _, m := range merges {
		m := merging.guarded(facts, ref, m)
		var behind *store.ConflictedItem
		m.waits = func(ctx context.Context, state events.PullState) bool {
			behind = order.waitsFor(ctx, m.key, ref.Repo, m.Pull, state, first)
			return behind != nil
		}
		if m.Train != nil {
			m.board = func(base string, workflows bool) {
				m.Workflows = workflows
				boarding = append(boarding, boarder{m: m, base: base})
			}
			m.refused = func(base, reason string) { refused = append(refused, boarder{m, base, reason}) }
		}
		typ, outcome := merging.merge(ctx, ref, m.mergeRequest)
		if behind != nil && typ == "" {
			r.log.Info("merge waits", "item", ref.String(), "pull", m.Pull, "behind", behind.Item.String())
			if err := r.recordHeld(ctx, held, ref, events.MergeWaits, keyMergeWaits+m.key+"/"+behind.Item.String(), mergeWaits{
				Request: m.Request, Pull: m.Pull, Head: m.Head, Behind: behind.Item.String(),
			}); err != nil {
				return boarding, refused, fmt.Errorf("recording the wait of #%d: %w", m.Pull, err)
			}
		}
		if typ == "" {
			// It waits or is paused meanwhile: the request stays open.
			continue
		}
		r.log.Info("merge", "item", ref.String(), "pull", m.Pull, "head", m.Head, "outcome", typ,
			"reason", outcome.Reason, "error", outcome.Error)
		if err := r.recordHeld(ctx, held, ref, typ, mergeOutcomeKey(typ, m.key), outcome); err != nil {
			return boarding, refused, fmt.Errorf("recording the merge of #%d: %w", m.Pull, err)
		}
	}
	return boarding, refused, nil
}

// recordHeld records an outcome on the item that is held, in a transaction of
// its own. One that ran out of time is recorded all the same.
func (r *Reactor) recordHeld(ctx context.Context, held store.Held, ref store.ItemRef, typ, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return held.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		return r.appendTx(ctx, tx, ref, typ, key, data)
	})
}

// deleteBranch deletes the branch of a merged pull request, unless the setting
// was switched off since the write was asked for.
func (r *Reactor) deleteBranch(ctx context.Context, set ReactorRepositories, ref store.ItemRef, pull int) (string, string, error) {
	switch {
	case !set.DeleteBranches(ref.Repo):
		return "", "delete_branches is off", nil
	case r.host == nil:
		return "", "", errNoCodeHost
	}
	return r.host.DeleteMergedBranch(ctx, ref.Repo, pull, set.Base(ref.Repo))
}

// writeWaits reports whether a write of the kind of an item failed and its wait
// is not over.
func (r *Reactor) writeWaits(ref store.ItemRef, kind string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now().Before(r.retries[timedWrite{ref, kind}].at)
}

// writeTried sets the wait after a failed write, and forgets it after one that
// is done.
func (r *Reactor) writeTried(ref store.ItemRef, kind string, failure error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := timedWrite{ref, kind}
	if failure == nil {
		delete(r.retries, key)
		return
	}
	wait := min(max(2*r.retries[key].wait, closeRetry), closeRetryMax)
	r.retries[key] = retry{at: r.now().Add(wait), wait: wait}
}

// pending returns the requested writes of the item without a
// tracker.write_done, its merge requests without an outcome, its held merges
// that are not asked for yet and its read
// requests without an answer, each in order. The caller holds the item's lock; whatever an earlier holder
// appended is committed.
func (r *Reactor) pending(ctx context.Context, tx store.Tx, ref store.ItemRef) ([]write, []pendingMerge, []pendingMerge, []pendingRead, []pendingBaseRead, []pendingRun, []pendingTest, error) {
	all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, err
	}
	done := map[string]bool{}
	var requested []write
	var merges, holds []pendingMerge
	var reads []pendingRead
	var bases []pendingBaseRead
	var runs []pendingRun
	var tests []pendingTest
	for _, ev := range all {
		var w write
		switch ev.Type {
		case events.TrackerWriteDone:
			if json.Unmarshal(ev.Payload, &w) == nil {
				done[w.ID] = true
			}
		case events.TrackerWrite:
			if err := json.Unmarshal(ev.Payload, &w); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			requested = append(requested, write{ID: w.ID, Action: w.Action, position: ev.Position, at: ev.Time})
		case EventMergeHeld:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			h := pendingMerge{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &h.mergeRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			holds = append(holds, h)
		case EventMergeRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			done[ev.Key] = true // the held merge it releases
			m := pendingMerge{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &m.mergeRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			merges = append(merges, m)
		case EventPullReadRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingRead{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.readRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			reads = append(reads, q)
		case EventReleaseReadRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingBaseRead{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.baseReadRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			bases = append(bases, q)
		case EventReleaseStartRequested, EventReleaseRunRequested, EventReleaseFollowRequested,
			EventReleaseFaultsWriteRequested, EventReleaseFaultsReadRequested,
			EventReleaseOpenRequested, EventReleasePullRequested, EventReleaseMergeRequested, EventReleaseCheckRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingRun{typ: ev.Type, key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.runRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			runs = append(runs, q)
		case EventReleaseTestRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingTest{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.testRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			tests = append(tests, q)
		case flow.EventMergeDone, flow.EventMergeRefused, flow.EventMergeFailed, flow.EventPullRead, flow.EventBaseRead,
			flow.EventRunStarted, flow.EventRunRead, flow.EventTestStarted, flow.EventFaultsWritten, flow.EventFaultsRead,
			flow.EventReleaseOpened, flow.EventReleaseRead, flow.EventReleaseMergeAnswered,
			flow.EventReleaseRunAnswered, flow.EventCheckStarted:
			if ev.Source == store.SourceDispatcher {
				done[ev.Key] = true
			}
		}
	}
	var writes []write
	for _, w := range requested {
		if done[w.ID] {
			continue
		}
		// A later handover or mark sets the label anew: its removal asked for
		// before is over. So is a mark before a later removal.
		var superseded string
		switch w.Action.Kind {
		case flow.ActionHandover, writeMark:
			superseded = writeUnmark
		case flow.ActionResume, writeUnmark:
			superseded = writeMark
		}
		if superseded != "" {
			var over []write
			writes = slices.DeleteFunc(writes, func(o write) bool {
				if o.Action.Kind != superseded {
					return false
				}
				over = append(over, o)
				return true
			})
			for _, o := range over {
				body, err := json.Marshal(map[string]any{"id": o.ID, "kind": o.Action.Kind})
				if err != nil {
					return nil, nil, nil, nil, nil, nil, nil, err
				}
				if err := r.appendTx(ctx, tx, ref, events.TrackerWriteDone, keyWriteDone+o.ID, body); err != nil {
					return nil, nil, nil, nil, nil, nil, nil, err
				}
			}
		}
		writes = append(writes, w)
	}
	var open []pendingMerge
	for _, m := range merges {
		if !done[keyMergeDone+m.key] && !done[keyMergeRefused+m.key] && !done[keyMergeFailed+m.key] {
			open = append(open, m)
		}
	}
	unanswered := slices.DeleteFunc(reads, func(q pendingRead) bool { return done[keyPullRead+q.key] })
	holds = slices.DeleteFunc(holds, func(h pendingMerge) bool { return done[keyReleased+h.key] })
	bases = slices.DeleteFunc(bases, func(q pendingBaseRead) bool { return done[keyBaseRead+q.key] })
	answers := map[string]string{
		EventReleaseStartRequested: keyRunStarted, EventReleaseRunRequested: keyRunRead,
		EventReleaseFaultsWriteRequested: keyFaultsWritten, EventReleaseFaultsReadRequested: keyFaultsRead,
		EventReleaseOpenRequested: keyReleaseOpened, EventReleasePullRequested: keyReleaseRead,
		EventReleaseMergeRequested: keyReleaseMerged, EventReleaseFollowRequested: keyFollowRead,
		EventReleaseCheckRequested: keyCheckStarted,
	}
	runs = slices.DeleteFunc(runs, func(q pendingRun) bool { return done[answers[q.typ]+q.key] })
	tests = slices.DeleteFunc(tests, func(q pendingTest) bool { return done[keyTestStarted+q.key] })
	return writes, open, holds, unanswered, bases, runs, tests, nil
}

// publish writes the report of an item, see Tracker.PublishReport.
func (r *Reactor) publish(ctx context.Context, ref store.ItemRef, a flow.Action) (bool, error) {
	if r.tracker == nil {
		return false, errNoTracker
	}
	if a.Report == nil {
		return false, errors.New("the publish has no report")
	}
	return r.tracker.PublishReport(ctx, ref, *a.Report)
}

// recordPublished records a written report: the write as done and the event
// the flow waits for.
func (r *Reactor) recordPublished(ctx context.Context, held store.Held, ref store.ItemRef, id string, outcome map[string]any, p flow.ReportPublished) error {
	done, err := json.Marshal(outcome)
	if err != nil {
		return err
	}
	published, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := r.appendTx(ctx, tx, ref, events.TrackerWriteDone, keyWriteDone+id, done); err != nil {
			return err
		}
		return r.appendTx(ctx, tx, ref, flow.EventReportPublished, "published/"+id, published)
	})
}

func (r *Reactor) write(ctx context.Context, ref store.ItemRef, a flow.Action) error {
	switch a.Kind {
	case writeMirror:
		return nil
	case writeFullGate:
		return r.labelForPerson(ctx, ref.Repo, a.Pull)
	case flow.ActionCloseRelease:
		if r.releaseHost == nil {
			return errNoCodeHost
		}
		return r.releaseHost.CloseRelease(ctx, ref.Repo, a.Name, a.Reason)
	}
	if r.tracker == nil {
		return errNoTracker
	}
	switch a.Kind {
	case flow.ActionHandover:
		return r.tracker.Handover(ctx, ref, a.Reason)
	case flow.ActionResume, writeUnmark:
		return r.tracker.Resume(ctx, ref)
	case writeMark:
		return r.tracker.Mark(ctx, ref)
	case writeClose:
		return r.tracker.Close(ctx, ref, a.Pull)
	}
	return fmt.Errorf("unknown tracker write %q", a.Kind)
}

// dueWrites are the tracker writes this pass does: all of them when writes are
// due, only a close and those tried by time when only a close is due.
func (r *Reactor) dueWrites(ref store.ItemRef, writes []write, writesDue, closeDue bool) []write {
	// A pass by time does the writes that are tried by time, and a
	// handover that a removal of its label waits for.
	unmarking := slices.ContainsFunc(writes, func(w write) bool { return w.Action.Kind == writeUnmark })
	return slices.DeleteFunc(writes, func(w write) bool {
		switch {
		case writesDue:
			return false
		case !closeDue:
			return true
		case timed(w.Action.Kind):
			return r.writeWaits(ref, w.Action.Kind)
		}
		return !unmarking || w.Action.Kind != flow.ActionHandover
	})
}

// boarder is a merge that passed its checks and gets on the train of its base.
type boarder struct {
	m    pendingMerge
	base string
	// reason is why it did not get on; empty for one that gets on.
	reason string
}
