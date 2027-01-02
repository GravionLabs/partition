// The releases of a refine run (#514): a person releases issues of the run with
// a line /release in a new comment of the collecting issue, or all of them with
// the accepted label (refinelabel.go). The dispatcher records what that releases
// and what not, and then writes for each
// issue the title and text of the version that was shown, the missing
// blockers, the release (ADR 0009) and the labels, in this order. Every step
// asks first whether it is done, so an interrupted release is finished later
// and writes nothing twice. No session takes part. A version with a split is
// carried out by refinesplit.go.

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
	// EventRefineReleaseAsked records what one comment or setting of the
	// accepted label releases and what not.
	EventRefineReleaseAsked = "refine.release_asked"
	// EventRefineReleased records that an issue of it was released, or with a
	// reason why not after all.
	EventRefineReleased = "refine.released"
	// EventRefineReleaseAnswered records that it is dealt with.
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
	releaseSource
	// By wrote the comment or set the label.
	By string `json:"by,omitempty"`
	// Issues and Refused are those of EventRefineReleaseAsked.
	Issues  []refineReleaseIssue `json:"issues,omitempty"`
	Refused []refineRefused      `json:"refused,omitempty"`
	// Issue, Reason and Skip are those of EventRefineReleased; Skip are the
	// skip labels the issue keeps.
	Issue  int      `json:"issue,omitempty"`
	Reason string   `json:"reason,omitempty"`
	Skip   []string `json:"skip,omitempty"`
	// Parts are the issues of the other parts of a split, also of one that was
	// not released after all.
	Parts []int `json:"parts,omitempty"`
	// Left are the issues of parts of an earlier version that this one does not
	// have: they stay open and are not released.
	Left []int `json:"left,omitempty"`
}

// refineReleaseIssue is an issue a comment or the accepted label releases, with
// the version that was shown when it was written or set.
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
	listMarker  = regexp.MustCompile(`^(?:[-*+]|[0-9]{1,9}[.)])[ \t]+`)
	fenceMarker = regexp.MustCompile("^(`{3,}|~{3,})(.*)$")
	tickRuns    = regexp.MustCompile("\\\\.|`+")
)

// markdownLine is a line without its indentation and list markers.
type markdownLine struct {
	// indent is the column of the first character that is not blank.
	indent int
	// items are the columns at which the content of its list markers starts.
	items []int
	rest  string
	// code says that four or more blanks follow a marker.
	code bool
}

func splitMarkdownLine(line string) markdownLine {
	column := func(at int, blanks string) int {
		for _, c := range blanks {
			if c == '\t' {
				at += 4 - at%4
			} else {
				at++
			}
		}
		return at
	}
	rest := strings.TrimLeft(line, " \t")
	l := markdownLine{indent: column(0, line[:len(line)-len(rest)])}
	at := l.indent
	for {
		m := listMarker.FindString(rest)
		if m == "" || l.code {
			break
		}
		marker := strings.TrimRight(m, " \t")
		end := column(at+len(marker), m[len(marker):])
		if end-at-len(marker) > 4 {
			l.code, end = true, at+len(marker)+1
		}
		at, rest = end, rest[len(m):]
		l.items = append(l.items, at)
	}
	l.rest = rest
	return l
}

// openBackticks says that inline code starts in the line and does not end in
// it.
func openBackticks(line string) bool {
	open := ""
	for _, run := range tickRuns.FindAllString(line, -1) {
		switch {
		case open == "" && run[0] == '`':
			open = run
		case strings.TrimPrefix(run, `\`) == open:
			// A backslash escapes nothing within inline code.
			open = ""
		}
	}
	return open != ""
}

// releaseAsked returns what the lines `/release all` and `/release #12 #14` of
// a comment ask for. A line counts when it stands alone, not in a quote, in
// code or in what GitHub does not show. It does not read all of Markdown: in
// doubt a line is in a quote or in code, since a release that is missing is
// asked for again and a wrong one is not taken back.
func releaseAsked(text string) (all bool, numbers []int) {
	// fence is the open code block, in the list item whose content starts at
	// the column fenceBase; items are those columns of the open list items.
	fence, fenceBase := "", 0
	var items []int
	comment, tags := false, map[string]int{}
	// quoted and ticks hold until the next empty line.
	quoted, ticks, blank := false, false, true
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(line)
		hidden := comment || tags["pre"]+tags["code"]+tags["blockquote"] > 0
		l := splitMarkdownLine(line)
		if fence != "" {
			closes := strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == ""
			switch {
			case closes && l.indent >= fenceBase && l.indent <= fenceBase+3:
				fence = ""
				continue
			case trimmed == "" || l.indent >= fenceBase:
				continue
			}
			// The list item ends here, and its code block with it.
			fence = ""
		}
		if !hidden {
			if trimmed == "" {
				quoted, ticks, blank = false, false, true
				continue
			}
			if blank || len(l.items) > 0 || fenceMarker.MatchString(l.rest) {
				for len(items) > 0 && items[len(items)-1] > l.indent {
					items = items[:len(items)-1]
				}
			}
			blank = false
			base := 0
			if len(items) > 0 {
				base = items[len(items)-1]
			}
			indented := l.indent > base+3
			if !indented {
				items = append(items, l.items...)
				if len(l.items) > 0 {
					base = l.items[len(l.items)-1]
				}
			}
			if strings.HasPrefix(l.rest, ">") {
				quoted = true
				continue
			}
			if m := fenceMarker.FindStringSubmatch(l.rest); m != nil && !indented && !l.code &&
				(m[1][0] != '`' || !strings.Contains(m[2], "`")) {
				fence, fenceBase = m[1], base
				quoted, ticks = false, false
				continue
			}
		}
		if i := strings.LastIndex(lower, "<!--"); i >= 0 {
			comment = !strings.Contains(lower[i:], "-->")
		} else if strings.Contains(lower, "-->") {
			comment = false
		}
		for _, tag := range []string{"pre", "code", "blockquote"} {
			tags[tag] = max(0, tags[tag]+strings.Count(lower, "<"+tag)-strings.Count(lower, "</"+tag))
		}
		// A line right below a quote goes on with it.
		if hidden || quoted || ticks {
			continue
		}
		ticks = openBackticks(line)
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

// releaseComment is a comment that releases, with the position of its event, or
// a setting of the accepted label in its place.
type releaseComment struct {
	events.RefineComment
	// label and labelEvent are those of a setting, which has no comment.
	label      string
	labelEvent int64
	position   int64
	all        bool
	numbers    []int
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

// releaseRefines deals with what releases issues of the runs: comments and the
// accepted label.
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
	asks, err := r.releaseAsks(ctx, set, run, at.Collecting)
	if err != nil {
		return err
	}
	for _, c := range asks {
		if err := r.releaseByComment(ctx, set, run, at.Collecting, c); err != nil {
			return err
		}
	}
	return nil
}

// releaseKey is the key of an event of the release by a comment or a label.
func releaseKey(run *refineRun, typ string, from releaseSource) string {
	return run.key(strings.ReplaceAll(typ, ".", "-")) + "/" + from.id()
}

func (r *Reactor) releaseByComment(ctx context.Context, set ReactorRepositories, run *refineRun, collecting int, c releaseComment) error {
	from := c.source()
	of := func(typ string) string { return releaseKey(run, typ, from) }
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
		record = planRelease(run, log, listedEntries(entries), c)
		if position, err = r.appendRelease(ctx, EventRefineReleaseAsked, of(EventRefineReleaseAsked), record); err != nil {
			return err
		}
	} else {
		if err := json.Unmarshal(asked.Payload, &record); err != nil {
			return fmt.Errorf("event %d: %w", asked.Position, err)
		}
		position = asked.Position
	}

	release := refineRelease{releaseSource: from, by: record.By, collecting: collecting, asked: position}
	var say []block
	for _, i := range record.Issues {
		key := of(EventRefineReleased) + "/" + strconv.Itoa(i.Number)
		done, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
		if err != nil {
			return err
		}
		out := refineReleaseRecord{Repo: run.repo, Run: run.number, releaseSource: from, Issue: i.Number}
		if done != nil {
			if err := json.Unmarshal(done.Payload, &out); err != nil {
				return fmt.Errorf("event %d: %w", done.Position, err)
			}
		} else {
			var skip []string
			var err error
			if len(i.Text.Parts) > 0 {
				skip, out.Parts, err = r.releaseSplit(ctx, set, run, release, i)
			} else {
				skip, err = r.releaseVersion(ctx, set, run, release, i)
			}
			switch {
			case errors.Is(err, events.ErrRefineRefused):
				out.Reason = events.RefusedReason(err)
			case errors.Is(err, events.ErrReleaseEnded):
				out.Reason = err.Error()
			case err != nil:
				return err
			default:
				if out.Left, err = r.leftParts(ctx, run, i.Number, out.Parts); err != nil {
					return err
				}
			}
			out.Skip = skip
			if _, err := r.appendRelease(ctx, EventRefineReleased, key, out); err != nil {
				return err
			}
			r.log.Info("release of a refined issue", "repo", run.repo, "run", run.number, "issue", i.Number, "left_out", out.Reason)
		}
		say = append(say, releaseSays(out)...)
	}
	for _, x := range record.Refused {
		say = append(say, plain(fmt.Sprintf("#%d is not released: %s.", x.Number, x.Reason)))
	}
	if len(say) > 0 {
		for _, text := range refinementComments(run.number, "release="+from.id(), "Release", say) {
			if err := r.refinements.CommentRefinement(ctx, run.repo, collecting, text); err != nil {
				return &refineTrackerError{err}
			}
		}
	}
	if _, err := r.appendRelease(ctx, EventRefineReleaseAnswered, of(EventRefineReleaseAnswered),
		refineReleaseRecord{Repo: run.repo, Run: run.number, releaseSource: from}); err != nil {
		return err
	}
	r.lookAgain(run)
	return nil
}

// releaseSays is what the answer to a comment says about one issue; nothing for
// a release that went as usual.
func releaseSays(out refineReleaseRecord) []block {
	parts, skip := issueList(out.Parts), strings.Join(out.Skip, "`, `")
	var say []block
	switch {
	case out.Reason != "" && parts != "":
		say = append(say, plain(fmt.Sprintf("#%d is not released: %s. The issues of its other parts stay open: %s.",
			out.Issue, out.Reason, parts)))
	case out.Reason != "":
		say = append(say, plain(fmt.Sprintf("#%d is not released: %s.", out.Issue, out.Reason)))
	case parts != "":
		held := ""
		if skip != "" {
			held = fmt.Sprintf(" None of them starts while it has the label `%s`.", skip)
		}
		say = append(say, plain(fmt.Sprintf("#%d is released as part 1 of its split, with the other parts %s.%s",
			out.Issue, parts, held)))
	case skip != "":
		say = append(say, plain(fmt.Sprintf("#%d is released and will not start while it has the label `%s`.", out.Issue, skip)))
	}
	if len(out.Left) > 0 {
		say = append(say, plain(fmt.Sprintf("An earlier version of #%d had more parts. Their issues stay open and are not released: %s.",
			out.Issue, issueList(out.Left))))
	}
	return say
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
// issue showed when the comment was written or the label set, zero when it showed
// none.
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

// planRelease says which issues the comment or the label releases and why it
// does not release the others it asks for.
func planRelease(run *refineRun, log refineShown, entries []refineEntry, c releaseComment) refineReleaseRecord {
	record := refineReleaseRecord{Repo: run.repo, Run: run.number, releaseSource: c.source(), By: c.Author}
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
		case i < 0 && slices.ContainsFunc(run.issues, func(t RefineTaken) bool { return t.Number == n }):
			reason = "the collecting issue does not list it"
		case i < 0:
			reason = "it is not an issue of the run"
		case e.released:
			reason = "it is released already"
		case e.result == nil:
			reason = "it has no version, since its task gave no result"
		// It may be open again, with a text nobody checked.
		case e.result.Verdict == protocol.RefinementClosed:
			reason = "it was closed when its task read it, so it was not refined"
		case shown == 0:
			reason = "no version of it was shown when " + c.moment()
		case log.versions[n].Version > shown:
			reason = "there is a newer version than the one shown when " + c.moment()
		case open[n]:
			reason = "it has an open question"
		case len(e.result.Parts) > protocol.MaxRefinementParts:
			reason = "its split has more than " + strconv.Itoa(protocol.MaxRefinementParts) + " parts"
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
// written. events.ErrRefineRefused says that it ended.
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
func (r *Reactor) releaseVersion(ctx context.Context, set ReactorRepositories, run *refineRun, of refineRelease,
	i refineReleaseIssue) ([]string, error) {
	title := strings.TrimSpace(i.Text.Title)
	body := strings.ReplaceAll(i.Text.Body, "\r\n", "\n")
	digest := sha256.Sum256([]byte(body))
	sum := hex.EncodeToString(digest[:])
	open, marked, err := r.releaseState(ctx, run.repo, i.Number, sum, of.asked)
	if err != nil {
		return nil, err
	}
	if !marked {
		// An open record says that text and blockers are written.
		if !open {
			from, same, err := r.writtenOver(ctx, run, i)
			if err != nil {
				return nil, err
			}
			w := events.RefinedWrite{FromSHA256: from, Title: title, Body: i.Text.Body, Blockers: i.Text.Blockers}
			// A version that is written is only accepted.
			if same {
				w.Blockers = nil
			}
			err = r.refinements.WriteRefined(ctx, run.repo, i.Number, w)
			if errors.Is(err, events.ErrRefineRefused) {
				return nil, err
			}
			if err != nil {
				return nil, &refineTrackerError{err}
			}
		}
		if err := r.releaseText(ctx, run, of, i.Number, sum); err != nil {
			return nil, err
		}
	}
	return r.clearRefineLabels(ctx, set, run, i.Number)
}

// releaseText releases the text with the hash of an issue, without the accept
// label when a person works on it.
func (r *Reactor) releaseText(ctx context.Context, run *refineRun, of refineRelease, number int, sum string) error {
	now, err := r.refinements.RefinedIssue(ctx, run.repo, number)
	if err != nil {
		return &refineTrackerError{err}
	}
	err = r.releaseOnce(ctx, events.Release{
		Repo: run.repo, Issue: number, BodySHA256: sum, By: of.by, ByKind: events.ByGitHub,
		Reason: of.reason(), NoAccept: hasName(now.Labels, interactiveLabel), LabelEvent: of.LabelEvent,
	}, of.asked)
	if err != nil && !errors.Is(err, events.ErrReleaseEnded) && !errors.Is(err, events.ErrRefineRefused) {
		return &refineTrackerError{err}
	}
	return err
}

// clearRefineLabels takes the refine label and those of others off a released
// issue and returns the skip labels it keeps.
func (r *Reactor) clearRefineLabels(ctx context.Context, set ReactorRepositories, run *refineRun, number int) ([]string, error) {
	label, clears := set.RefineLabels(run.repo)
	kept, err := r.refinements.RemoveIssueLabels(ctx, run.repo, number, append([]string{label}, clears...))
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
// can be released: each is released, has no version, was closed when its task
// read it, is closed or is gone.
func nothingLeft(entries []refineEntry, log refineShown) bool {
	return len(log.released) > 0 && !slices.ContainsFunc(entries, func(e refineEntry) bool {
		return !e.released && e.result != nil && e.result.Verdict != protocol.RefinementClosed &&
			!e.now.Gone && e.now.Open
	})
}

// closeOver closes the collecting issue of a run that is over and ends the run.
func (r *Reactor) closeOver(ctx context.Context, run *refineRun, collecting int, outcome string) error {
	if err := r.refinements.CloseRefinement(ctx, run.repo, collecting); err != nil {
		return &refineTrackerError{err}
	}
	return r.endRefine(ctx, run, outcome)
}

// discardClosed discards what is left of a run whose collecting issue a person
// closed: the refine labels come off the listed issues that are neither written
// nor released, and no text is changed. One that was left out keeps its label.
func (r *Reactor) discardClosed(ctx context.Context, run *refineRun, log refineShown) error {
	_, set := r.pin(ctx)
	label, _ := set.RefineLabels(run.repo)
	for _, t := range run.issues {
		if !log.lists(t.Number) || log.released[t.Number] || log.writing[t.Number].done != nil {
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
	for _, t := range run.issues {
		delete(r.refineRetries, writingName(run, t.Number))
	}
	delete(r.refineRead, run.name())
	r.mu.Unlock()
	return nil
}
