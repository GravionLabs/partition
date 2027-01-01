// What a collecting issue lists and when a refine run ends (#1389): the
// dispatcher reads the log and GitHub, asks flow.DecideRun and carries it out.
// A collecting issue lists the issues that wait for a person; the run ends when
// none of them waits any more. A run listed before that lists all its issues
// and ends as it did then.

package dispatcher

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// refineAllWritten is the outcome of EventRefineClosed of a run whose
	// versions were written and of which nothing was released.
	refineAllWritten = "written"
	// refineChanged is why a listed issue whose text changed is left out.
	refineChanged = "its title or text is not the one its version was made from"
)

// oldList says that the collecting issue of the run lists all its issues,
// since it was written before the list was recorded.
func (s refineShown) oldList() bool { return s.collecting != 0 && len(s.listed) == 0 }

// lists says that the collecting issue lists the issue. Before there is one it
// is true for none.
func (s refineShown) lists(number int) bool {
	return s.oldList() || slices.Contains(s.listed, number)
}

func listedEntries(all []refineEntry) []refineEntry {
	return slices.DeleteFunc(slices.Clone(all), func(e refineEntry) bool { return !e.listed })
}

// openQuestions counts the open questions of each issue.
func openQuestions(entries []refineEntry, answered []refineAnswered) map[int]int {
	open := map[int]int{}
	for _, q := range runQuestions(entries, answered) {
		if q.open() {
			open[q.issue]++
		}
	}
	return open
}

// runIssues are the issues of a run as flow.DecideRun sees them.
func runIssues(set ReactorRepositories, run *refineRun, log refineShown, all []refineEntry) []flow.RunIssue {
	// The questions are numbered through the listed issues.
	asked := listedEntries(all)
	if len(log.listed) == 0 {
		asked = all
	}
	open := openQuestions(asked, log.answered)
	var out []flow.RunIssue
	for _, e := range all {
		i := flow.RunIssue{Settled: e.released || e.writing.done != nil, Listed: e.listed}
		if e.result != nil {
			i.Version = refinedVersion(set, run.repo, log, e.number, *e.result, open[e.number])
			i.Version.Gone, i.Version.Closed = e.now.Gone, !e.now.Open
			i.Version.Started = e.writing.plan != nil && e.writing.started(e.now)
		}
		out = append(out, i)
	}
	return out
}

// listRun marks the entries the collecting issue lists. Before there is one it
// chooses them: those that wait for a person, and those that have a version
// already, which a stop before the collecting issue was recorded left behind.
// Without one the run ends once nothing is left to write, and stop is true.
func (r *Reactor) listRun(ctx context.Context, run *refineRun, log *refineShown, all []refineEntry) (stop bool, err error) {
	if log.collecting != 0 {
		return false, nil
	}
	ctx, set := r.pin(ctx)
	issues := runIssues(set, run, *log, all)
	for i, e := range all {
		if _, shown := log.versions[e.number]; shown || !run.discarded && issues[i].Waits() {
			log.listed = append(log.listed, e.number)
			all[i].listed = true
		}
	}
	if len(log.listed) > 0 {
		return false, nil
	}
	if run.discarded {
		return true, r.closeDiscarded(ctx, run)
	}
	if flow.DecideRun(false, issues, false) == flow.RunOver {
		return true, r.endRefine(ctx, run, runOutcome(*log, all))
	}
	r.looked(run)
	return true, nil
}

// looked notes that the run was read, so that it is not read again at once.
func (r *Reactor) looked(run *refineRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.refineRetries, run.name())
	r.refineRead[run.name()] = r.now()
}

// runOutcome is the outcome of a run that is over.
func runOutcome(log refineShown, all []refineEntry) string {
	switch {
	case len(log.released) > 0:
		return refineAllReleased
	case slices.ContainsFunc(all, func(e refineEntry) bool { return e.writing.written() }):
		return refineAllWritten
	}
	return refineNothingLeft
}

// settleRun says whether the run of a collecting issue is over. A person who
// closed or deleted it before that discards what is left, and stop is true.
func (r *Reactor) settleRun(ctx context.Context, run *refineRun, log refineShown, all []refineEntry) (over, stop bool, err error) {
	if run.discarded {
		return false, false, nil
	}
	if !log.oldList() {
		if err := r.leaveChanged(ctx, run, log, all); err != nil {
			return false, false, err
		}
	}
	if log.collecting == 0 {
		return false, false, nil
	}
	ctx, set := r.pin(ctx)
	if log.oldList() {
		over = log.unanswered == 0 && nothingLeft(all, log)
	} else {
		over = flow.DecideRun(true, runIssues(set, run, log, all), false) == flow.RunOver
	}
	now, err := r.refinements.RefinedIssue(ctx, run.repo, log.collecting)
	if err != nil {
		return false, false, &refineTrackerError{err}
	}
	if !now.Open {
		// Where nothing waits there is nothing to discard: it is the close of
		// the dispatcher itself, before it recorded the end.
		if over {
			return true, false, nil
		}
		return false, true, r.discardClosed(ctx, run, log)
	}
	if over && !log.oldList() {
		pending, err := r.commentsPending(ctx, run, log)
		if err != nil {
			return false, false, err
		}
		over = !pending
	}
	return over, false, nil
}

// commentsPending says that an answer, a release line or the accepted label of
// the collecting issue is recorded and not dealt with yet.
func (r *Reactor) commentsPending(ctx context.Context, run *refineRun, log refineShown) (bool, error) {
	if waits, err := r.labelPending(ctx, run, log.collecting); waits || err != nil {
		return waits, err
	}
	releases, err := releaseComments(ctx, r.store, run.repo, log.collecting)
	if err != nil {
		return false, err
	}
	for _, c := range releases {
		done, err := r.store.EventByKey(ctx, store.SourceDispatcher, releaseKey(run, EventRefineReleaseAnswered, c.source()))
		if err != nil || done == nil {
			return err == nil, err
		}
	}
	// The comment that names the answers of the web app is still to be written.
	if open, err := unnoted(ctx, r.store, run); err != nil || len(open) > 0 {
		return err == nil, err
	}
	answers, err := answerComments(ctx, r.store, run.repo, run.number, log.collecting)
	if err != nil {
		return false, err
	}
	tasks, err := answerTasks(ctx, r.store, run)
	if err != nil {
		return false, err
	}
	// A run that takes no more sessions deals with no further answer.
	if len(tasks) >= answerSessions && len(log.answered) >= len(tasks) {
		return false, nil
	}
	tried := map[int64]bool{}
	for _, a := range log.answered {
		for _, id := range a.Comments {
			tried[id] = true
		}
	}
	return slices.ContainsFunc(answers, func(a refineReply) bool { return !tried[a.ID] }), nil
}

// leaveChanged records as left out the listed issues whose title or text was
// changed before their version was written. Their refine label stays.
func (r *Reactor) leaveChanged(ctx context.Context, run *refineRun, log refineShown, all []refineEntry) error {
	for i, e := range all {
		if !e.listed || e.result == nil || e.released || log.asked[e.number] || e.writing != (refineWriting{}) ||
			e.now.Gone || !e.now.Open {
			continue
		}
		// A release that was refused half way may have written the version.
		now := protocol.TextSHA256(e.now.Title, e.now.Body)
		if now == e.result.TextSHA256 || now == writtenText(*e.result).sum() {
			continue
		}
		out := refineWriteRecord{Repo: run.repo, Run: run.number, Issue: e.number,
			Version: cmp.Or(log.versions[e.number].Version, 1), Reason: refineChanged}
		if err := r.recordWritten(ctx, run, out); err != nil {
			return err
		}
		all[i].writing.done = &out
	}
	return nil
}

// sayLeft names in the collecting issue each listed issue that was left out.
func (r *Reactor) sayLeft(ctx context.Context, run *refineRun, log refineShown, entries []refineEntry) error {
	if run.discarded || log.oldList() {
		return nil
	}
	for _, e := range entries {
		done := e.writing.done
		if done == nil || done.Reason == "" {
			continue
		}
		number := issueList([]int{e.number})
		for _, c := range refinementComments(run.number, "left="+number[1:], "Left out", []block{
			plain(number + " is left out, " + strings.TrimSuffix(done.left(), ": ") +
				". It keeps its refine label, so the next run takes it. The reason:"),
			code("text", done.Reason),
		}) {
			if err := r.refinements.CommentRefinement(ctx, run.repo, log.collecting, c); err != nil {
				return &refineTrackerError{err}
			}
		}
	}
	return nil
}
