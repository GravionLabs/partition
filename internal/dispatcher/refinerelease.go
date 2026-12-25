// The releases of a refine run (#514): a person releases issues of the run with
// a line /release in a new comment of the collecting issue. The dispatcher
// records what the comment releases and what not, and then writes for each
// issue the title and text of the version that was shown, the missing
// blockers, the release (ADR 0009) and the labels, in this order. Every step
// asks first whether it is done, so an interrupted release is finished later
// and writes nothing twice. No session takes part.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the releases of a run, of no item and all of the dispatcher.
const (
	// EventRefineReleaseAsked records what one comment releases and what not.
	EventRefineReleaseAsked = "refine.release_asked"
	// EventRefineReleased records that an issue of it was released, or with a
	// reason why not after all.
	EventRefineReleased = "refine.released"
	// EventRefineReleaseAnswered records that a comment is dealt with.
	EventRefineReleaseAnswered = "refine.release_answered"
)

const (
	// refineAllReleased is the outcome of EventRefineClosed of a run of which
	// nothing is left to release.
	refineAllReleased = "released"
	// interactiveLabel marks an issue a person works on: it is released
	// without the accept label.
	interactiveLabel = "interactive"
)

// refineReleaseRecord is the payload of the events of a release.
type refineReleaseRecord struct {
	Repo string `json:"repo"`
	Run  int    `json:"run"`
	// Comment is the comment that releases, By its author.
	Comment int64  `json:"comment"`
	By      string `json:"by,omitempty"`
	// Issues and Refused are those of EventRefineReleaseAsked.
	Issues  []refineReleaseIssue `json:"issues,omitempty"`
	Refused []refineRefused      `json:"refused,omitempty"`
	// Issue, Reason and Skip are those of EventRefineReleased; Skip are the
	// skip labels the issue keeps.
	Issue  int      `json:"issue,omitempty"`
	Reason string   `json:"reason,omitempty"`
	Skip   []string `json:"skip,omitempty"`
}

// refineReleaseIssue is an issue a comment releases, with the version that was
// shown when it was written.
type refineReleaseIssue struct {
	Number  int                 `json:"number"`
	Version int                 `json:"version"`
	Text    protocol.Refinement `json:"text"`
}

type refineRefused struct {
	Number int    `json:"number"`
	Reason string `json:"reason"`
}

var (
	releaseAsk  = regexp.MustCompile(`^ {0,3}/release[ \t]+(all|#[1-9][0-9]{0,9}(?:[ \t]+#[1-9][0-9]{0,9})*)[ \t]*$`)
	listMarker  = regexp.MustCompile(`^[ \t]*(?:[-*+]|[0-9]{1,9}[.)])[ \t]+`)
	fenceMarker = regexp.MustCompile("^[ \t]*(`{3,}|~{3,})(.*)$")
)

// releaseAsked returns what the lines `/release all` and `/release #12 #14` of
// a comment ask for. A line counts when it stands alone, not in a quote, in a
// code block or in what GitHub does not show.
func releaseAsked(text string) (all bool, numbers []int) {
	fence, closing := "", ""
	quoted := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if closing != "" {
			if _, after, ok := strings.Cut(strings.ToLower(line), closing); ok {
				closing = ""
				if strings.Contains(after, "<!--") {
					closing = "-->"
				}
			}
			continue
		}
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if m := fenceMarker.FindStringSubmatch(listMarker.ReplaceAllString(line, "")); m != nil &&
			(m[1][0] != '`' || !strings.Contains(m[2], "`")) {
			fence, quoted = m[1], false
			continue
		}
		switch {
		case trimmed == "":
			quoted = false
			continue
		case strings.HasPrefix(trimmed, ">"):
			quoted = true
			continue
		case quoted:
			// A line right below a quote goes on with it.
			continue
		}
		lower := strings.ToLower(line)
		for _, hidden := range [][2]string{{"<!--", "-->"}, {"<pre", "</pre>"}, {"<code", "</code>"}} {
			open, end := hidden[0], hidden[1]
			if i := strings.LastIndex(lower, open); i >= 0 && !strings.Contains(lower[i:], end) {
				closing = end
			}
		}
		m := releaseAsk.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if m[1] == "all" {
			all = true
			continue
		}
		for _, field := range strings.Fields(m[1]) {
			if n, err := strconv.Atoi(field[1:]); err == nil && !slices.Contains(numbers, n) {
				numbers = append(numbers, n)
			}
		}
	}
	return all, numbers
}

// releaseComment is a comment that releases, with the position of its event.
type releaseComment struct {
	events.RefineComment
	position int64
	all      bool
	numbers  []int
}

// releaseComments are the comments of the collecting issue that release, in
// the order they were recorded.
func releaseComments(ctx context.Context, s *store.Store, repo string, collecting int) ([]releaseComment, error) {
	all, err := s.RepoEventsSince(ctx, events.SourceGitHub, events.RefineCommented, time.Time{})
	if err != nil {
		return nil, err
	}
	var out []releaseComment
	for _, ev := range all {
		c := releaseComment{position: ev.Position}
		if err := json.Unmarshal(ev.Payload, &c.RefineComment); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if !strings.EqualFold(c.Repo, repo) || c.Issue != collecting || c.Edited {
			continue
		}
		if c.all, c.numbers = releaseAsked(c.Text); c.all || len(c.numbers) > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// releaseRefines deals with the comments that release issues of the runs.
func (r *Reactor) releaseRefines(ctx context.Context) error {
	if r.refinements == nil || r.marks == nil {
		return nil
	}
	runs, err := refineRuns(ctx, r.store)
	if err != nil {
		return err
	}
	var failed error
	for _, run := range runs {
		if !run.ready || run.closed || run.discarded {
			continue
		}
		name := "releases of " + run.name()
		r.mu.Lock()
		wait := r.refineRetries[name]
		r.mu.Unlock()
		if r.now().Before(wait.at) {
			continue
		}
		err := r.releaseRefine(ctx, run)
		var tracker *refineTrackerError
		switch {
		case errors.As(err, &tracker):
			r.log.Warn("releasing issues of a refine run failed", "repo", run.repo, "run", run.number, "error", err)
			r.mu.Lock()
			next := min(max(2*wait.wait, closeRetry), closeRetryMax)
			r.refineRetries[name] = retry{at: r.now().Add(next), wait: next}
			r.mu.Unlock()
		case err != nil:
			failed = errors.Join(failed, fmt.Errorf("the %s: %w", name, err))
		default:
			r.mu.Lock()
			delete(r.refineRetries, name)
			r.mu.Unlock()
		}
	}
	return failed
}

func (r *Reactor) releaseRefine(ctx context.Context, run *refineRun) error {
	ctx, set := r.pin(ctx)
	// A repository that is switched off releases nothing: the comments wait.
	if !set.Accepting(run.repo) {
		return nil
	}
	listed, err := r.store.RefineRunEvents(ctx, store.SourceDispatcher, run.repo, run.number, EventRefineListed)
	if err != nil || len(listed) == 0 {
		return err
	}
	var at refineShowRecord
	if err := json.Unmarshal(listed[0].Payload, &at); err != nil {
		return fmt.Errorf("event %d: %w", listed[0].Position, err)
	}
	comments, err := releaseComments(ctx, r.store, run.repo, at.Collecting)
	if err != nil {
		return err
	}
	for _, c := range comments {
		if err := r.releaseByComment(ctx, set, run, at.Collecting, c); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reactor) releaseByComment(ctx context.Context, set ReactorRepositories, run *refineRun, collecting int, c releaseComment) error {
	of := func(typ string) string {
		return run.key(strings.ReplaceAll(typ, ".", "-")) + "/" + strconv.FormatInt(c.ID, 10)
	}
	if done, err := r.store.EventByKey(ctx, store.SourceDispatcher, of(EventRefineReleaseAnswered)); err != nil || done != nil {
		return err
	}
	// A closed collecting issue releases nothing; it discards the run.
	issue, err := r.refinements.RefinedIssue(ctx, run.repo, collecting)
	if err != nil {
		return &refineTrackerError{err}
	}
	if !issue.Open {
		r.lookAgain(run)
		return nil
	}

	asked, err := r.store.EventByKey(ctx, store.SourceDispatcher, of(EventRefineReleaseAsked))
	if err != nil {
		return err
	}
	var record refineReleaseRecord
	var position int64
	if asked == nil {
		log, err := readRefineShown(ctx, r.store, run.repo, run.number)
		if err != nil {
			return err
		}
		entries, err := r.refineEntries(ctx, run, log)
		if err != nil {
			return err
		}
		record = planRelease(run, log, entries, c)
		if position, err = r.appendRelease(ctx, EventRefineReleaseAsked, of(EventRefineReleaseAsked), record); err != nil {
			return err
		}
	} else {
		if err := json.Unmarshal(asked.Payload, &record); err != nil {
			return fmt.Errorf("event %d: %w", asked.Position, err)
		}
		position = asked.Position
	}

	var say []block
	for _, i := range record.Issues {
		key := of(EventRefineReleased) + "/" + strconv.Itoa(i.Number)
		done, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil {
			return err
		}
		out := refineReleaseRecord{Repo: run.repo, Run: run.number, Comment: c.ID, Issue: i.Number}
		if done != nil {
			if err := json.Unmarshal(done.Payload, &out); err != nil {
				return fmt.Errorf("event %d: %w", done.Position, err)
			}
		} else {
			skip, err := r.releaseVersion(ctx, set, run, collecting, record.By, position, i)
			switch {
			case errors.Is(err, events.ErrRefineRefused):
				out.Reason = events.RefusedReason(err)
			case errors.Is(err, events.ErrReleaseEnded):
				out.Reason = err.Error()
			case err != nil:
				return err
			}
			out.Skip = skip
			if _, err := r.appendRelease(ctx, EventRefineReleased, key, out); err != nil {
				return err
			}
			r.log.Info("release of a refined issue", "repo", run.repo, "run", run.number, "issue", i.Number, "left_out", out.Reason)
		}
		switch {
		case out.Reason != "":
			say = append(say, plain(fmt.Sprintf("#%d is not released: %s.", i.Number, out.Reason)))
		case len(out.Skip) > 0:
			say = append(say, plain(fmt.Sprintf("#%d is released and will not start while it has the label `%s`.",
				i.Number, strings.Join(out.Skip, "`, `"))))
		}
	}
	for _, x := range record.Refused {
		say = append(say, plain(fmt.Sprintf("#%d is not released: %s.", x.Number, x.Reason)))
	}
	if len(say) > 0 {
		for _, text := range refinementComments(run.number, "release="+strconv.FormatInt(c.ID, 10), "Release", say) {
			if err := r.refinements.CommentRefinement(ctx, run.repo, collecting, text); err != nil {
				return &refineTrackerError{err}
			}
		}
	}
	if _, err := r.appendRelease(ctx, EventRefineReleaseAnswered, of(EventRefineReleaseAnswered),
		refineReleaseRecord{Repo: run.repo, Run: run.number, Comment: c.ID}); err != nil {
		return err
	}
	r.lookAgain(run)
	return nil
}

// lookAgain has the collecting issue of a run written and read at once.
func (r *Reactor) lookAgain(run *refineRun) {
	r.mu.Lock()
	delete(r.refineRead, run.name())
	r.mu.Unlock()
}

// appendRelease records an event of a release and returns its position.
func (r *Reactor) appendRelease(ctx context.Context, typ, key string, record refineReleaseRecord) (int64, error) {
	data, err := json.Marshal(record)
	if err != nil {
		return 0, err
	}
	position, _, err := r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	return position, err
}

// shownVersion is the number of the version of an issue that the collecting
// issue showed when the comment was written, zero when it showed none.
func shownVersion(log refineShown, number int, first bool, c releaseComment) int {
	rounds := -1
	for _, s := range log.shown {
		if !s.At.IsZero() && !s.At.After(c.At) && s.position < c.position {
			rounds = max(rounds, s.Rounds)
		}
	}
	if rounds < 0 {
		return 0
	}
	// An issue whose task failed has a version only once answers made one.
	version := 0
	if first {
		version = 1
	}
	for _, a := range log.answered[:min(rounds, len(log.answered))] {
		for _, v := range a.Versions {
			if v.Issue == number {
				version = v.Version
			}
		}
	}
	return version
}

// planRelease says which issues the comment releases and why it does not
// release the others it asks for.
func planRelease(run *refineRun, log refineShown, entries []refineEntry, c releaseComment) refineReleaseRecord {
	record := refineReleaseRecord{Repo: run.repo, Run: run.number, Comment: c.ID, By: c.Author}
	open := map[int]bool{}
	for _, q := range runQuestions(entries, log.answered) {
		if q.open() {
			open[q.issue] = true
		}
	}
	numbers := slices.Clone(c.numbers)
	if c.all {
		for _, e := range entries {
			if !e.released && !slices.Contains(numbers, e.number) {
				numbers = append(numbers, e.number)
			}
		}
	}
	slices.Sort(numbers)
	for _, n := range numbers {
		var reason string
		var e refineEntry
		i := slices.IndexFunc(entries, func(e refineEntry) bool { return e.number == n })
		if i >= 0 {
			e = entries[i]
		}
		shown := shownVersion(log, n, e.first != nil, c)
		switch {
		case i < 0:
			reason = "it is not an issue of the run"
		case e.released:
			reason = "it is released already"
		case e.result == nil:
			reason = "it has no version, since its task gave no result"
		case shown == 0:
			reason = "no version of it was shown when the comment was written"
		case log.versions[n].Version > shown:
			reason = "there is a newer version than the one shown when the comment was written"
		case open[n]:
			reason = "it has an open question"
		case len(e.result.Parts) > 0:
			reason = "a split is proposed, whose issues partition does not create yet"
		default:
			record.Issues = append(record.Issues, refineReleaseIssue{Number: n, Version: shown, Text: *e.result})
			continue
		}
		record.Refused = append(record.Refused, refineRefused{Number: n, Reason: reason})
	}
	return record
}

// releaseState says what became of a release of the text recorded after the
// position: open says that one still waits to be written, marked that one was
// written. events.ErrReleaseEnded says that it ended.
func (r *Reactor) releaseState(ctx context.Context, repo string, number int, sum string, after int64) (open, marked bool, err error) {
	key := events.ReleaseKey(repo, number, sum)
	for {
		record, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil || record == nil {
			return false, false, err
		}
		outcome, err := r.store.EventByKey(ctx, store.SourceDispatcher, events.ReleaseOutcomeKey(key))
		switch {
		case err != nil:
			return false, false, err
		case outcome == nil:
			return true, false, nil
		case record.Position > after && outcome.Type == events.IssueReleaseMarked:
			return false, true, nil
		case record.Position > after:
			var p events.Release
			if err := json.Unmarshal(outcome.Payload, &p); err != nil {
				return false, false, fmt.Errorf("event %d: %w", outcome.Position, err)
			}
			return false, false, events.Refused(p.Ended)
		}
		key = events.ReleaseAgainKey(repo, number, sum, outcome.Position)
	}
}

// releaseVersion writes one issue: title, text and blockers, the release and
// then the labels. It returns the skip labels the issue keeps.
func (r *Reactor) releaseVersion(ctx context.Context, set ReactorRepositories, run *refineRun, collecting int,
	by string, asked int64, i refineReleaseIssue) ([]string, error) {
	title := strings.TrimSpace(i.Text.Title)
	body := strings.ReplaceAll(i.Text.Body, "\r\n", "\n")
	digest := sha256.Sum256([]byte(body))
	sum := hex.EncodeToString(digest[:])
	open, marked, err := r.releaseState(ctx, run.repo, i.Number, sum, asked)
	if err != nil {
		return nil, err
	}
	if !marked {
		// An open record says that text and blockers are written.
		if !open {
			err := r.refinements.WriteRefined(ctx, run.repo, i.Number, events.RefinedWrite{
				FromSHA256: i.Text.TextSHA256, Title: title, Body: i.Text.Body, Blockers: i.Text.Blockers,
			})
			if errors.Is(err, events.ErrRefineRefused) {
				return nil, err
			}
			if err != nil {
				return nil, &refineTrackerError{err}
			}
		}
		now, err := r.refinements.RefinedIssue(ctx, run.repo, i.Number)
		if err != nil {
			return nil, &refineTrackerError{err}
		}
		err = r.ReleaseIssue(ctx, events.Release{
			Repo: run.repo, Issue: i.Number, BodySHA256: sum, By: by,
			Reason:   "released in the collecting issue #" + strconv.Itoa(collecting),
			NoAccept: hasName(now.Labels, interactiveLabel),
		})
		if errors.Is(err, events.ErrReleaseEnded) {
			return nil, err
		}
		if err != nil {
			return nil, &refineTrackerError{err}
		}
	}
	label, clears := set.RefineLabels(run.repo)
	kept, err := r.refinements.RemoveIssueLabels(ctx, run.repo, i.Number, append([]string{label}, clears...))
	if err != nil {
		return nil, &refineTrackerError{err}
	}
	var skip []string
	for _, l := range set.Labels(run.repo).Skip {
		if hasName(kept, l) {
			skip = append(skip, l)
		}
	}
	return skip, nil
}

func hasName(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// nothingLeft says that a release was written and no other issue of the run
// can be released: each is released, has no version, is closed or is gone.
func nothingLeft(entries []refineEntry, log refineShown) bool {
	return len(log.released) > 0 && !slices.ContainsFunc(entries, func(e refineEntry) bool {
		return !e.released && e.result != nil && !e.now.Gone && e.now.Open
	})
}

// closeReleased closes the collecting issue of a run of which nothing is left
// and ends the run.
func (r *Reactor) closeReleased(ctx context.Context, run *refineRun, collecting int) error {
	if err := r.refinements.CloseRefinement(ctx, run.repo, collecting); err != nil {
		return &refineTrackerError{err}
	}
	return r.endRefine(ctx, run, refineAllReleased)
}

// discardClosed discards what is left of a run whose collecting issue a person
// closed: the refine labels come off and no text is changed.
func (r *Reactor) discardClosed(ctx context.Context, run *refineRun, log refineShown) error {
	_, set := r.pin(ctx)
	label, _ := set.RefineLabels(run.repo)
	for _, t := range run.issues {
		if log.released[t.Number] {
			continue
		}
		if _, err := r.refinements.RemoveIssueLabels(ctx, run.repo, t.Number, []string{label}); err != nil {
			return &refineTrackerError{err}
		}
	}
	return r.endRefine(ctx, run, refineDropped)
}

// endRefine takes back the sessions on answers and records the end of a run.
func (r *Reactor) endRefine(ctx context.Context, run *refineRun, outcome string) error {
	if err := r.dropAnswerTasks(ctx, run); err != nil {
		return err
	}
	if err := appendRefine(ctx, r.store, EventRefineClosed, run.key("refine-closed"),
		refineRecord{Repo: run.repo, Run: run.number, Outcome: outcome}); err != nil {
		return err
	}
	r.mu.Lock()
	delete(r.refineRetries, run.name())
	delete(r.refineRetries, "releases of "+run.name())
	delete(r.refineRead, run.name())
	r.mu.Unlock()
	return nil
}
