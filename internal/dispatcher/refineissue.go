// The collecting issue of a refine run (#511): once all tasks of a run have
// ended and one gave a result, the dispatcher writes one issue with a table of
// the run and its open questions, and one comment for each new text. The log
// records each version with its comments before they are written, the issue and
// what its body said last, and the issue and each comment are found again by
// their first line, so a stopped or failed write writes nothing twice.

package dispatcher

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the collecting issue, of no item and all of the dispatcher.
const (
	// EventRefineVersion records a version of the text of an issue and the
	// comments that show it.
	EventRefineVersion = "refine.version"
	// EventRefineListed records the collecting issue of a run.
	EventRefineListed = "refine.listed"
	// EventRefineShown records that the collecting issue says the state of the
	// run. The first one of a run has the owner told.
	EventRefineShown = "refine.shown"
)

const (
	// refineStates is the time between two reads of the issues of a shown run.
	refineStates = 5 * time.Minute
	// refineReason is the length to which the reason of a failed task is cut.
	refineReason = 500
	// refineFindMargin covers a clock of the server that is ahead of GitHub's.
	refineFindMargin = 24 * time.Hour
	// refineLongestState is the longest a row of the table says happened
	// meanwhile, and refineDiscardNote what a discarded run adds. Room for both
	// is kept, so that which questions stand in the body never changes.
	refineLongestState = "closed, text changed"
	refineDiscardNote  = "\n**This run was discarded.** Nothing of it is released.\n"
)

// RefinementTracker reads the issues of a run and writes its collecting issue.
type RefinementTracker interface {
	RefinedIssue(ctx context.Context, repo string, number int) (events.RefinedIssue, error)
	// FindRefinement returns the issue with the first line, or zero.
	FindRefinement(ctx context.Context, repo, mark string, since time.Time) (int, error)
	CreateProposal(ctx context.Context, repo string, p events.NewProposal) (int, error)
	SetIssueBody(ctx context.Context, repo string, number int, body string) error
	// CommentRefinement writes a comment unless one has its first line.
	CommentRefinement(ctx context.Context, repo string, number int, body string) error
	// WriteRefined writes the title, text and missing blockers of a released
	// version; events.ErrRefineRefused says that they can never be written.
	WriteRefined(ctx context.Context, repo string, number int, w events.RefinedWrite) error
	// SplitContext returns what is linked to an issue that is to be split.
	SplitContext(ctx context.Context, repo string, number int) (events.SplitContext, error)
	// LinkSubIssue makes the issue a sub-issue of parent, <owner>/<repo>#<n>,
	// unless it is one; events.ErrRefineRefused says that it never can be.
	LinkSubIssue(ctx context.Context, parent, repo string, number int) error
	// AddBlockers adds those of the blockers that are missing and removes none;
	// events.ErrRefineRefused says that one can never be added.
	AddBlockers(ctx context.Context, repo string, number int, blockers []string) error
	// RemoveIssueLabels takes those of the labels off the issue that it has
	// and returns the ones it keeps.
	RemoveIssueLabels(ctx context.Context, repo string, number int, names []string) ([]string, error)
	// CloseRefinement closes a collecting issue as completed.
	CloseRefinement(ctx context.Context, repo string, number int) error
}

// refineShowRecord is the payload of the events of the collecting issue.
type refineShowRecord struct {
	Repo string `json:"repo"`
	Run  int    `json:"run"`
	// Issue, Version, SHA256 and Comments are those of EventRefineVersion.
	Issue    int      `json:"issue,omitempty"`
	Version  int      `json:"version,omitempty"`
	SHA256   string   `json:"sha256,omitempty"`
	Comments []string `json:"comments,omitempty"`
	// Text is the version the answers made; a first version is the result of
	// its task.
	Text *protocol.Refinement `json:"text,omitempty"`
	// Direct says that the version was still to be written without a person
	// when it was recorded, of one the answers made also with a question.
	// Without it a version that had no question waits for its release.
	Direct bool `json:"direct,omitempty"`
	// Collecting is the collecting issue, Listed the issues it lists; without
	// them it lists all issues of the run.
	Collecting int   `json:"collecting,omitempty"`
	Listed     []int `json:"listed,omitempty"`
	// Questions, BodySHA256, First and Discarded are those of EventRefineShown.
	Questions  int    `json:"questions"`
	BodySHA256 string `json:"body_sha256,omitempty"`
	First      bool   `json:"first,omitempty"`
	Discarded  bool   `json:"discarded,omitempty"`
	// Rounds is, of EventRefineShown, the number of sessions on answers whose
	// outcome the collecting issue shows.
	Rounds int `json:"rounds,omitempty"`
	// At is, of EventRefineShown, when the dispatcher had written what it shows.
	At       time.Time `json:"at,omitzero"`
	position int64
}

// refineShown is what the log holds about the collecting issue of a run.
type refineShown struct {
	versions   map[int]refineShowRecord
	collecting int
	listed     []int
	last       *refineShowRecord
	answered   []refineAnswered
	// shown are all records of EventRefineShown with their positions.
	shown []refineShowRecord
	// released are the issues a release has been written for; asked are the
	// issues of the releases that are not yet answered, unanswered their number.
	released, asked map[int]bool
	unanswered      int
	// writing are the direct writes by issue.
	writing map[int]refineWriting
	// direct are the issues whose first version was shown as Direct.
	direct map[int]bool
}

func readRefineShown(ctx context.Context, s refineRunStore, repo string, run int) (refineShown, error) {
	out := refineShown{versions: map[int]refineShowRecord{}, released: map[int]bool{}, asked: map[int]bool{},
		writing: map[int]refineWriting{}, direct: map[int]bool{}}
	open := map[string][]int{}
	all, err := s.RefineRunEvents(ctx, store.SourceDispatcher, repo, run,
		EventRefineVersion, EventRefineListed, EventRefineShown,
		EventRefineAnswered, EventRefineReleaseAsked, EventRefineReleased, EventRefineReleaseAnswered,
		EventRefineWritePlanned, EventRefineTextWritten, EventRefineWritten)
	if err != nil {
		return out, err
	}
	for _, ev := range all {
		if ev.Type == EventRefineAnswered {
			var a refineAnswered
			if err := json.Unmarshal(ev.Payload, &a); err != nil {
				return out, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			out.answered = append(out.answered, a)
			for _, v := range a.Versions {
				out.versions[v.Issue] = v
			}
			continue
		}
		switch ev.Type {
		case EventRefineWritePlanned, EventRefineTextWritten, EventRefineWritten:
			if err := addWriting(out.writing, ev); err != nil {
				return out, err
			}
			continue
		case EventRefineReleaseAsked, EventRefineReleased, EventRefineReleaseAnswered:
			var p refineReleaseRecord
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return out, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			switch {
			case ev.Type == EventRefineReleaseAsked:
				for _, i := range p.Issues {
					open[p.id()] = append(open[p.id()], i.Number)
				}
				out.unanswered++
			case ev.Type == EventRefineReleaseAnswered:
				delete(open, p.id())
				out.unanswered--
			case p.Reason == "":
				out.released[p.Issue] = true
			}
			continue
		}
		var p refineShowRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return out, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		switch ev.Type {
		case EventRefineVersion:
			out.versions[p.Issue], out.direct[p.Issue] = p, p.Direct
		case EventRefineListed:
			out.collecting, out.listed = p.Collecting, p.Listed
		case EventRefineShown:
			p.position = ev.Position
			out.last = &p
			out.shown = append(out.shown, p)
		}
	}
	for _, numbers := range open {
		for _, n := range numbers {
			out.asked[n] = true
		}
	}
	return out, nil
}

func (r *Reactor) recordShown(ctx context.Context, typ, key string, record refineShowRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	return err
}

type refineTrackerError struct{ err error }

func (e *refineTrackerError) Error() string { return e.err.Error() }
func (e *refineTrackerError) Unwrap() error { return e.err }

// showRefines writes the collecting issues that are due.
func (r *refiner) showRefines(ctx context.Context) error {
	if r.refinements == nil {
		return nil
	}
	runs, err := refineRuns(ctx, r.store)
	if err != nil {
		return err
	}
	var failed error
	for _, run := range runs {
		if !run.ready || run.closed {
			continue
		}
		name, now := run.name(), r.now()
		if now.Before(r.retries[name].at) {
			continue
		}
		r.mu.Lock()
		read := r.refineRead[name]
		r.mu.Unlock()
		err := r.showRefine(ctx, run, read)
		var tracker *refineTrackerError
		switch {
		case errors.As(err, &tracker):
			r.log.Warn("writing the collecting issue failed", "repo", run.repo, "run", run.number, "error", err)
			next := min(max(2*r.retries[name].wait, closeRetry), closeRetryMax)
			r.retries[name] = retry{at: r.now().Add(next), wait: next}
		case err != nil:
			failed = errors.Join(failed, fmt.Errorf("the collecting issue of the refine %s: %w", name, err))
		}
	}
	return failed
}

// refineEntry is an issue of a run as the collecting issue shows it.
type refineEntry struct {
	number int
	end    refineRecord
	// first is the result of the task, nil when it failed or was dropped;
	// result is the latest version, first until answers made another.
	first, result *protocol.Refinement
	now           events.RefinedIssue
	released      bool
	// listed says that the collecting issue lists the issue, taken is the hash
	// of its title and text when the run took it.
	listed bool
	taken  string
	// writing is the direct write; direct says that there was one or that one
	// was due when the version was first shown.
	writing refineWriting
	direct  bool
}

// refineEntries are the issues of a run with their latest versions and as they
// are now.
func (r *Reactor) refineEntries(ctx context.Context, run *refineRun, log refineShown) ([]refineEntry, error) {
	entries, err := storedEntries(ctx, r.store, run, log)
	if err != nil {
		return nil, err
	}
	for i, e := range entries {
		if entries[i].now, err = r.refinements.RefinedIssue(ctx, run.repo, e.number); err != nil {
			return nil, &refineTrackerError{err}
		}
	}
	return entries, nil
}

// storedEntries are the entries as the log holds them, without how the issues
// are now.
func storedEntries(ctx context.Context, s refineRunStore, run *refineRun, log refineShown) ([]refineEntry, error) {
	tasks, err := refineTasks(ctx, s, run)
	if err != nil {
		return nil, err
	}
	var entries []refineEntry
	for _, taken := range run.issues {
		e := refineEntry{number: taken.Number, end: run.ended[taken.Number], released: log.released[taken.Number],
			writing: log.writing[taken.Number], listed: log.lists(taken.Number), taken: taken.TextSHA256}
		e.direct = log.direct[e.number] || e.writing != (refineWriting{})
		if e.end.Step == flow.StepDone {
			if e.first, err = refineResult(ctx, s, tasks[run.cause(taken.Number)].Ref); err != nil {
				return nil, err
			}
		}
		e.result = cmp.Or(log.versions[e.number].Text, e.first)
		entries = append(entries, e)
	}
	return entries, nil
}

// state says what became of the issue since its version was made.
func (e refineEntry) state(taken string) string {
	read := taken
	if e.result != nil {
		read = e.result.TextSHA256
	}
	var out []string
	switch {
	case e.released:
		return "released"
	case e.writingState() != "":
		return e.writingState()
	case e.now.Gone:
		return "gone"
	case !e.now.Open:
		out = append(out, "closed")
	}
	if protocol.TextSHA256(e.now.Title, e.now.Body) != read {
		out = append(out, "text changed")
	}
	return strings.Join(out, ", ")
}

// recordVersions records the first version of each issue that has none, with the
// comments that show it. entries get what the record says.
func (r *Reactor) recordVersions(ctx context.Context, run *refineRun, entries []refineEntry, log refineShown) error {
	ctx, set := r.pin(ctx)
	for i, e := range entries {
		if _, ok := log.versions[e.number]; ok || e.result == nil {
			continue
		}
		v := refineShowRecord{Repo: run.repo, Run: run.number, Issue: e.number, Version: 1,
			SHA256: versionSHA256(*e.result)}
		v.Direct = e.writing.done == nil && clearVersion(refinedVersion(set, run.repo, log, e.number, *e.result, len(e.result.Questions)))
		if e.result.Verdict != protocol.RefinementFine && e.result.Verdict != protocol.RefinementClosed {
			v.Comments = versionComments(run.number, v.Version, e)
		}
		if err := r.recordShown(ctx, EventRefineVersion,
			run.key("refine-version")+"/"+strconv.Itoa(e.number)+"/1", v); err != nil {
			return err
		}
		log.versions[e.number] = v
		entries[i].direct = e.direct || v.Direct
	}
	return nil
}

func (r *refiner) showRefine(ctx context.Context, run *refineRun, read time.Time) error {
	// read is set once the run is shown. The wait is checked before the log is
	// read, which holds the texts of all comments of the run.
	if !run.discarded && r.now().Sub(read) < refineStates {
		return nil
	}
	log, err := readRefineShown(ctx, r.store, run.repo, run.number)
	if err != nil {
		return err
	}
	// Nothing is written for a discarded run but the news that it was, in a
	// collecting issue that exists. Every issue has its version before the
	// collecting issue is created, so without one there is none.
	if run.discarded && (log.last != nil && log.last.Discarded ||
		log.collecting == 0 && len(log.versions) == 0) {
		return r.closeDiscarded(ctx, run)
	}
	all, err := r.refineEntries(ctx, run, log)
	if err != nil {
		return err
	}
	if stop, err := r.listRun(ctx, run, &log, all); stop || err != nil {
		return err
	}
	done, stop, err := r.settleRun(ctx, run, log, all)
	if stop || err != nil {
		return err
	}
	entries := listedEntries(all)
	if err := r.recordVersions(ctx, run, entries, log); err != nil {
		return err
	}

	mark := refinementMark(run)
	body, questions, more := refinementBody(mark, run, entries, log, r.shownLabel(ctx, run.repo))
	rounds := len(log.answered)
	sum := sha256.Sum256([]byte(body))
	hash := hex.EncodeToString(sum[:])

	written := false
	if log.collecting == 0 {
		if log.collecting, written, err = r.createCollecting(ctx, run, log, mark, body, len(entries)); err != nil {
			return err
		}
		if log.collecting == 0 {
			return r.closeDiscarded(ctx, run)
		}
	}

	if log.last == nil || log.last.Rounds < rounds {
		for _, c := range append(more, unsaidComments(run, log, entries)...) {
			if err := r.refinements.CommentRefinement(ctx, run.repo, log.collecting, c); err != nil {
				return &refineTrackerError{err}
			}
		}
	}

	if log.last == nil || log.last.BodySHA256 != hash || log.last.Rounds != rounds {
		if err := r.sayLeft(ctx, run, log, entries); err != nil {
			return err
		}
		if !written {
			if err := r.refinements.SetIssueBody(ctx, run.repo, log.collecting, body); err != nil {
				return &refineTrackerError{err}
			}
		}
		// A new key per change: an issue may close and open again and again.
		key := run.key("refine-shown")
		if log.last != nil {
			key += "/" + strconv.FormatInt(r.now().UnixNano(), 10)
		}
		if err := r.recordShown(ctx, EventRefineShown, key, refineShowRecord{
			Repo: run.repo, Run: run.number, Collecting: log.collecting, Questions: questions,
			Rounds: rounds, BodySHA256: hash, At: r.now().UTC(), First: log.last == nil && !run.discarded, Discarded: run.discarded,
		}); err != nil {
			return err
		}
	}
	if run.discarded {
		return r.closeDiscarded(ctx, run)
	}
	if done {
		return r.closeOver(ctx, run, log.collecting, runOutcome(log, all))
	}
	r.looked(run)
	return nil
}

// createCollecting writes the collecting issue of a run that has none recorded,
// unless it is there already, and records it. It returns the number, 0 for a
// discarded run without one, and whether it wrote the issue now.
func (r *refiner) createCollecting(ctx context.Context, run *refineRun, log refineShown, mark, body string, issues int) (number int, written bool, err error) {
	since, err := r.store.EventByKey(ctx, store.SourceDispatcher, run.key("refine-requested"))
	if err != nil {
		return 0, false, err
	}
	if since == nil {
		return 0, false, errors.New("the log does not hold the start of the run")
	}
	number, err = r.refinements.FindRefinement(ctx, run.repo, mark, since.Time.Add(-refineFindMargin))
	if err != nil {
		return 0, false, &refineTrackerError{err}
	}
	if number == 0 && run.discarded {
		return 0, false, nil
	}
	if number == 0 {
		number, err = r.refinements.CreateProposal(ctx, run.repo, events.NewProposal{
			Title:  fmt.Sprintf("Refinement run %d: %s", run.number, count(issues, "issue")),
			Body:   body,
			Labels: []string{config.RefinementLabel},
		})
		if err != nil {
			return 0, false, &refineTrackerError{err}
		}
		written = true
		r.log.Info("collecting issue written", "repo", run.repo, "run", run.number, "issue", number)
	}
	return number, written, r.recordShown(ctx, EventRefineListed, run.key("refine-listed"),
		refineShowRecord{Repo: run.repo, Run: run.number, Collecting: number, Listed: log.listed})
}

// unsaidComments are the comments with the texts of the versions that are new
// since the collecting issue was last shown. Those of a discarded run are not
// shown any more: only the questions its body has no room for are.
func unsaidComments(run *refineRun, log refineShown, entries []refineEntry) []string {
	var comments []string
	switch {
	case run.discarded:
	case log.last == nil:
		for _, e := range entries {
			comments = append(comments, log.versions[e.number].Comments...)
		}
	default:
		for _, a := range log.answered[log.last.Rounds:] {
			for _, v := range a.Versions {
				comments = append(comments, v.Comments...)
			}
		}
	}
	return comments
}

// closeDiscarded records that nothing more follows from a discarded run that
// was ready, so that it is not looked at again.
func (r *refiner) closeDiscarded(ctx context.Context, run *refineRun) error {
	return r.endRefine(ctx, run, refineDropped)
}

// refinementMark is the first line of the collecting issue of a run.
func refinementMark(run *refineRun) string {
	of := sha256.New()
	for _, t := range run.issues {
		fmt.Fprintf(of, "%d %s\n", t.Number, t.TextSHA256)
	}
	return events.RefinementMark(run.number, hex.EncodeToString(of.Sum(nil))[:16])
}

// refineResult reads the refinement of a task that is done.
func refineResult(ctx context.Context, s refineRunStore, ref store.ItemRef) (*protocol.Refinement, error) {
	all, err := s.EventsAfter(ctx, ref, 0)
	if err != nil {
		return nil, err
	}
	for _, ev := range slices.Backward(all) {
		if ev.Source != store.SourceDispatcher || ev.Type != store.EventJobResult {
			continue
		}
		var p struct {
			Result protocol.Refinement `json:"result"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		return &p.Result, nil
	}
	return nil, fmt.Errorf("%s is done and has no result", ref)
}

// versionSHA256 is the hash of the title, body and blockers of a version.
func versionSHA256(v protocol.Refinement) string {
	sum := sha256.Sum256([]byte(protocol.TextSHA256(v.Title, v.Body) + "\n" + strings.Join(v.Blockers, ",")))
	return hex.EncodeToString(sum[:])
}

// versionComments show a new text of an issue: the title, what changes against
// the issue as it is now and the complete text.
func versionComments(run, version int, e refineEntry) []string {
	v := e.result
	none := func(list []string) string {
		if len(list) == 0 {
			return "none"
		}
		return strings.Join(list, ", ")
	}
	// What a release writes into the issue: with a split, its first part.
	title, body := v.Title, v.Body
	blocks := []block{
		plain("Title:"), code("text", v.Title),
		plain("Blockers and issues that change the same files:"),
		code("text", "Blockers: "+none(v.Blockers)+"\nSame files: "+none(v.SameFiles)),
	}
	number, parts := strconv.Itoa(e.number), strconv.Itoa(len(v.Parts))
	if len(v.Parts) > 0 {
		title, body = v.Parts[0].Title, v.Parts[0].Body
		blocks = []block{
			plain("Proposed split of #" + number + " into " + parts + " parts, which are released together: a release of #" +
				number + " writes part 1 into it and creates each other part as an issue. " +
				"A part that waits for no other part also waits for what blocks #" + number + " already."),
			plain("Issues that change the same files:"), code("text", none(v.SameFiles)),
		}
		if e.writing.written() && version == e.writing.plan.Version {
			blocks[0] = plain("Split of #" + number + " into " + parts + " parts, which is written: part 1 into the issue, the other parts as " +
				issueList(e.writing.done.Parts) + ". A release of #" + number + " accepts them all.")
		}
	}
	now, read := e.shownAgainst(version)
	switch {
	case now.Gone:
		blocks = append(blocks, plain("The issue is gone, so there is no difference to show."))
	default:
		against := "What changes:"
		if protocol.TextSHA256(now.Title, now.Body) != read {
			against = "The title or text of the issue changed after this version was made. " +
				"The difference to the issue as it is now:"
		}
		diff := lineDiff(
			strings.ReplaceAll(now.Title+"\n\n"+now.Body, "\r\n", "\n"),
			strings.ReplaceAll(title+"\n\n"+body, "\r\n", "\n"))
		if diff == "" {
			blocks = append(blocks, plain("No line of the title or text differs."))
		} else {
			blocks = append(blocks, plain(against), code("diff", diff))
		}
	}
	if len(v.Parts) == 0 {
		blocks = append(blocks, folded("The complete text", v.Body))
	}
	for i, p := range v.Parts {
		n := strconv.Itoa(i + 1)
		blocks = append(blocks, plain("Part "+n+" of "+parts+", version "+strconv.Itoa(version)+" of #"+number+":"),
			code("text", p.Title+"\nBlockers: "+none(partBlockers(*v, i))),
			folded("The complete text of part "+n, p.Body))
	}
	return refinementComments(run, "issue="+strconv.Itoa(e.number)+" version="+strconv.Itoa(version),
		"Version "+strconv.Itoa(version)+" of #"+strconv.Itoa(e.number), blocks)
}

// refinementFoot says how a person answers and releases. label is the accepted
// label, empty while it is off.
func refinementFoot(entries []refineEntry, log refineShown, label string) string {
	answering := "Answer in a comment of this issue in your own words, such as `1 yes, 2 rather B, the rest as recommended`. " +
		"A session works the answers in about 2 minutes after your last one; name an issue as `#12` to change it without a question."
	if len(log.answered) >= answerSessions {
		answering = "This run takes no more answers."
	}
	foot := "## How to answer and to release\n\n" + answering + " " +
		"Release with a line of its own in a new comment: `/release all`, or `/release` and the numbers, such as `/release #12 #14`." + labelNote(label) + "\n\n" +
		"The dispatcher writes the version that was shown at that moment into the issue and releases it. " +
		"Closing this issue discards what is neither written nor released.\n" +
		"\nWhere the settings of the repository allow it, an issue whose questions are all answered is written without a release, " +
		"and nothing is accepted by that. This issue is closed once nothing in it waits for you.\n"
	if slices.ContainsFunc(entries, func(e refineEntry) bool { return e.direct }) {
		foot += "\nAn issue that says `written` has its version already, with the parts of a split, and is not accepted by that: a release accepts it.\n"
	}
	return foot
}

// refinementBody is the body of the collecting issue, with the accepted label
// unless it is empty, the number of open
// questions and the comments for the questions that do not fit into the body.
func refinementBody(mark string, run *refineRun, entries []refineEntry, log refineShown, label string) (string, int, []string) {
	var head, failed strings.Builder
	var questions []string
	// numbers are those of the questions; open counts them per issue.
	var numbers []int
	open := map[int]int{}
	for _, q := range runQuestions(entries, log.answered) {
		if !q.open() {
			continue
		}
		open[q.issue]++
		var b strings.Builder
		b.WriteString(q.question.Question + "\n")
		for j, o := range q.question.Options {
			fmt.Fprintf(&b, "\n%c) %s", 'A'+j, o)
		}
		fmt.Fprintf(&b, "\n\nRecommended: %c. %s", 'A'+q.question.Recommendation-1, q.question.Reason)
		if q.state == protocol.QuestionOpen {
			b.WriteString("\n\nStill unclear: " + q.text)
		}
		numbers = append(numbers, q.number)
		questions = append(questions, fmt.Sprintf("**Question %d**, about #%d:\n\n%s", q.number, q.issue,
			code("text", b.String())))
	}
	fmt.Fprintf(&head, "%s\nThe partition dispatcher wrote this issue for refine run %d, and writes its text anew when the run "+
		"changes: **what is added to this text is lost and not read**.\n", mark, run.number)
	if run.discarded {
		head.WriteString(refineDiscardNote)
	}
	// longer is what the text above the questions can still grow by.
	longer := labelNoteRoom(label)
	if !run.discarded {
		longer += length(refineDiscardNote)
	}
	head.WriteString("\n## Issues\n\n| Issue | Verdict | Size | Version | Open questions | Meanwhile |\n| :-- | :-- | :-- | :-- | :-- | :-- |\n")
	for _, e := range entries {
		state := e.state(e.taken)
		longer += max(0, e.longestState()-length(state))
		if e.result == nil {
			fmt.Fprintf(&head, "| #%d | failed | | | | %s |\n", e.number, state)
			fmt.Fprintf(&failed, "\n#%d, %s:\n\n%s", e.number, e.end.Step,
				code("text", cut(cmp.Or(e.end.Reason, "no reason was given"), refineReason)))
			continue
		}
		v := e.result
		verdict := v.Verdict
		switch {
		case open[e.number] > 0:
			verdict = protocol.RefinementQuestions
		case verdict == protocol.RefinementQuestions:
			verdict = protocol.RefinementChanged
		}
		fmt.Fprintf(&head, "| #%d | %s | %s | %d | %d | %s |\n", e.number, verdict, v.Size,
			log.versions[e.number].Version, open[e.number], state)
	}
	if failed.Len() > 0 {
		head.WriteString("\n## Failed\n" + failed.String())
	}
	foot := refinementFoot(entries, log, label)

	b := head.String() + "\n## Questions\n\n"
	if len(questions) == 0 {
		b += "None.\n\n"
	}
	// Room for the foot and the line that says where the rest is.
	room := githubLimit - length(foot) - 200 - longer
	fit := 0
	for fit < len(questions) && length(b)+length(questions[fit]) <= room {
		b += questions[fit]
		fit++
	}
	var more []string
	if fit < len(questions) {
		b += fmt.Sprintf("Questions %d to %d do not fit here and stand in comments below.\n\n", numbers[fit], numbers[len(numbers)-1])
		blocks := make([]block, 0, len(questions)-fit)
		for _, q := range questions[fit:] {
			blocks = append(blocks, plain(q))
		}
		what, worked := "questions", 0
		for _, a := range log.answered {
			if !a.Failed {
				worked = a.Round
			}
		}
		if worked > 0 {
			what += " round=" + strconv.Itoa(worked)
		}
		more = refinementComments(run.number, what, "Questions of the run", blocks)
	}
	return b + foot, len(questions), more
}
