// The issues of a breakdown (flow "breakdown"): when a task ended done and the
// repository has breakdown_issues, each proposed issue is written once as a
// sub-issue of the Feature, with the labels of a proposal and pbi, and then the
// blockers are linked. Nothing releases them. The log holds that the write is
// due, each created issue and the end of the write, and the first line of an
// issue finds it again, so a stopped or failed write is finished later and
// creates nothing twice.

package dispatcher

import (
	"bytes"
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

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the issues of a breakdown, all of its task.
const (
	// EventBreakdownDue records that the issues of a done breakdown are
	// to be written.
	EventBreakdownDue = "breakdown.issues_due"
	// EventBreakdownWritten records that they are written and linked.
	EventBreakdownWritten = "breakdown.issues_written"
	// EventBreakdownSkipped records that nothing more is written, and why.
	EventBreakdownSkipped = "breakdown.issues_skipped"
)

const (
	// breakdownEntry starts the entry of a proposal of a breakdown, by which
	// these are told from the others: they count for no limit.
	breakdownEntry = "breakdown-"
	// breakdownLabel is the label of the level beside that of a proposal.
	breakdownLabel = "pbi"

	keyBreakdownDue   = "breakdown-due/"
	keyBreakdownEnded = "breakdown-ended/"

	// GitHub takes 256 characters of a title and 65536 of a body.
	breakdownTitle = 240
	breakdownBody  = 60000
)

func ofBreakdown(mark events.ProposalMark) bool {
	return strings.HasPrefix(mark.Entry, breakdownEntry)
}

// breakdownRecord is the payload of the events of the issues of a breakdown.
type breakdownRecord struct {
	Repo    string `json:"repo"`
	Feature int    `json:"feature"`
	// Issues are those that stand for the proposed ones, in their order, or,
	// of a skipped write, those the task had written before. Notes are the
	// links that could not be made.
	Issues []int    `json:"issues,omitempty"`
	Notes  []string `json:"notes,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

// breakdownWrite is a write that is due.
type breakdownWrite struct {
	task    store.ItemRef
	repo    string
	feature int
	// since is when the first write of a breakdown of the Feature became due:
	// no issue of one is older.
	since time.Time
}

// writeBreakdowns writes the issues of the done breakdowns that are due. A
// write that fails is tried again after a growing wait and holds up no other.
func (r *Reactor) writeBreakdowns(ctx context.Context) error {
	if r.refinements == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, repo := range set.Repositories() {
		// Switched off: nothing is written. A pause or a switched-off
		// repository only holds the writes back.
		if !set.BreakdownIssues(repo) {
			continue
		}
		due, err := r.dueBreakdowns(ctx, repo)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("the breakdowns of %s: %w", repo, err))
			continue
		}
		if _, paused := pauses.Covering(repo); paused || !set.Accepting(repo) {
			continue
		}
		for _, w := range due {
			if err := r.writeBreakdown(ctx, w); err != nil {
				failed = errors.Join(failed, fmt.Errorf("%s: %w", w.task, err))
			}
		}
	}
	return failed
}

// dueBreakdowns records the writes of the breakdowns of a repository that
// ended done within the span of a proposal, and returns those that have not
// ended, the oldest first. One that is recorded stays due however long it is
// held back.
func (r *Reactor) dueBreakdowns(ctx context.Context, repo string) ([]breakdownWrite, error) {
	if err := r.recordDueBreakdowns(ctx, repo); err != nil {
		return nil, err
	}
	records, err := r.store.TaskEventsSince(ctx, repo, EventBreakdownDue, time.Time{})
	if err != nil {
		return nil, err
	}
	ended := map[store.ItemRef]bool{}
	for _, typ := range []string{EventBreakdownWritten, EventBreakdownSkipped} {
		found, err := r.store.TaskEventsSince(ctx, repo, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		for _, ev := range found {
			ended[*ev.Item] = true
		}
	}
	since := map[int]time.Time{}
	var out []breakdownWrite
	for _, ev := range records {
		var p breakdownRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if _, ok := since[p.Feature]; !ok {
			since[p.Feature] = ev.Time
		}
		if !ended[*ev.Item] {
			out = append(out, breakdownWrite{task: *ev.Item, repo: ev.Item.Repo, feature: p.Feature, since: since[p.Feature]})
		}
	}
	return out, nil
}

func (r *Reactor) recordDueBreakdowns(ctx context.Context, repo string) error {
	changes, err := r.store.TaskEventsSince(ctx, repo, flow.EventStepChanged, r.now().Add(-proposalSpan))
	if err != nil {
		return err
	}
	for _, ev := range changes {
		var change struct {
			To string `json:"to"`
		}
		if err := json.Unmarshal(ev.Payload, &change); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if change.To != flow.StepDone {
			continue
		}
		task, err := r.store.GetItem(ctx, *ev.Item)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if task.FlowName != flow.KindBreakdown {
			continue
		}
		key := keyBreakdownDue + task.Ref.String()
		if done, err := r.store.EventByKey(ctx, store.SourceDispatcher, key); err != nil || done != nil {
			if err != nil {
				return err
			}
			continue
		}
		input, err := flow.BreakdownRequestInput(task.State)
		if err != nil {
			return fmt.Errorf("%s: %w", task.Ref, err)
		}
		feature, ok := breakdownFeature(input)
		if !ok {
			r.log.Warn("the input of a breakdown names no Feature", "task", task.Ref.String())
			continue
		}
		record := breakdownRecord{Repo: task.Ref.Repo, Feature: feature}
		if err := r.recordBreakdown(ctx, EventBreakdownDue, key, task.Ref, record); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reactor) recordBreakdown(ctx context.Context, typ, key string, task store.ItemRef, record breakdownRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Item: &task, Payload: data,
	})
	return err
}

// writeBreakdown writes the issues of one breakdown unless it waits after a
// failure. Only an error of the store is returned.
func (r *Reactor) writeBreakdown(ctx context.Context, w breakdownWrite) error {
	key := w.task.String()
	r.mu.Lock()
	wait := r.breakdownRetries[key]
	r.mu.Unlock()
	if r.now().Before(wait.at) {
		return nil
	}
	err := r.carryOutBreakdown(ctx, w)
	var tracker *refineTrackerError
	if errors.As(err, &tracker) {
		r.log.Warn("writing the issues of a breakdown failed", "task", key, "error", err)
		next := min(max(2*wait.wait, closeRetry), closeRetryMax)
		r.mu.Lock()
		r.breakdownRetries[key] = retry{at: r.now().Add(next), wait: next}
		r.mu.Unlock()
		return ctx.Err()
	}
	if err == nil {
		r.mu.Lock()
		delete(r.breakdownRetries, key)
		r.mu.Unlock()
	}
	return err
}

// carriedIssue is the issue that stands for a proposed one; own says that this
// task links it: it wrote it, or the write of the task that did was skipped.
type carriedIssue struct {
	number int
	own    bool
}

func (r *Reactor) carryOutBreakdown(ctx context.Context, w breakdownWrite) error {
	task, err := r.store.GetItem(ctx, w.task)
	if err != nil {
		return err
	}
	result, _, _, err := flow.BreakdownState(task.State)
	if err != nil {
		return err
	}
	end := func(typ string, record breakdownRecord) error {
		record.Repo, record.Feature = w.repo, w.feature
		return r.recordBreakdown(ctx, typ, keyBreakdownEnded+w.task.String(), w.task, record)
	}
	if result == nil {
		return end(EventBreakdownWritten, breakdownRecord{})
	}
	feature, err := r.refinements.RefinedIssue(ctx, w.repo, w.feature)
	if err != nil {
		return &refineTrackerError{err}
	}
	if feature.Gone || !feature.Open {
		reason := fmt.Sprintf("the Feature #%d is closed", w.feature)
		if feature.Gone {
			reason = fmt.Sprintf("the Feature #%d is gone", w.feature)
		}
		written, err := r.writtenOfBreakdown(ctx, w, result.Issues)
		if err != nil {
			return err
		}
		return end(EventBreakdownSkipped, breakdownRecord{Reason: reason, Issues: written})
	}

	parent := w.repo + "#" + strconv.Itoa(w.feature)
	var issues []carriedIssue
	var notes []string
	// A link GitHub can never take is noted and left out.
	link := func(number int, err error) error {
		switch {
		case err == nil:
		case errors.Is(err, events.ErrRefineRefused):
			notes = append(notes, fmt.Sprintf("#%d: %s", number, events.RefusedReason(err)))
		default:
			return &refineTrackerError{err}
		}
		return nil
	}
	for _, proposed := range result.Issues {
		issue, err := r.ensureBreakdownIssue(ctx, w, proposed)
		if err != nil {
			return err
		}
		if issue.own {
			if err := link(issue.number, r.refinements.LinkSubIssue(ctx, parent, w.repo, issue.number)); err != nil {
				return err
			}
		}
		issues = append(issues, issue)
	}
	numbers := make([]int, len(issues))
	for i, issue := range issues {
		numbers[i] = issue.number
		if !issue.own {
			continue
		}
		for _, b := range result.Issues[i].Blockers {
			name := b
			if n, ok := strings.CutPrefix(b, partName); ok {
				earlier, err := strconv.Atoi(n)
				if err != nil || earlier < 1 || earlier > i || issues[earlier-1].number == issue.number {
					continue
				}
				name = w.repo + "#" + strconv.Itoa(issues[earlier-1].number)
			} else {
				of, n, ok := issueName(b, w.repo)
				if !ok {
					continue
				}
				blocker, err := r.refinements.RefinedIssue(ctx, of, n)
				if err != nil {
					return &refineTrackerError{err}
				}
				if blocker.Gone {
					notes = append(notes, fmt.Sprintf("#%d: its blocker %s is not found", issue.number, oneLine(b)))
					continue
				}
			}
			// One at a time: a refused one leaves the others to be made.
			if err := link(issue.number, r.refinements.AddBlockers(ctx, w.repo, issue.number, []string{name})); err != nil {
				return err
			}
		}
	}
	return end(EventBreakdownWritten, breakdownRecord{Issues: numbers, Notes: notes})
}

// breakdownKeys are what the issue of a proposed one is known by: the start of
// the entries of the task, the fingerprint and the key of its event.
func breakdownKeys(w breakdownWrite, title string) (of, print, key string) {
	print = breakdownFingerprint(w.repo, w.feature, title)
	of = fmt.Sprintf("%s%d/%d/", breakdownEntry, w.task.Number, w.feature)
	key = fmt.Sprintf("%s%s/%s%d/%s", keyProposal, strings.ToLower(w.repo), breakdownEntry, w.feature, print)
	return of, print, key
}

// recordedIssue returns what the log holds of the issue of a key, or nil.
func (r *Reactor) recordedIssue(ctx context.Context, key string) (*proposalRecord, error) {
	done, err := r.store.EventByKey(ctx, store.SourceDispatcher, key)
	if err != nil || done == nil {
		return nil, err
	}
	var record proposalRecord
	if err := json.Unmarshal(done.Payload, &record); err != nil {
		return nil, fmt.Errorf("event %d: %w", done.Position, err)
	}
	return &record, nil
}

// writtenOfBreakdown returns the issues the log holds as written by the task.
func (r *Reactor) writtenOfBreakdown(ctx context.Context, w breakdownWrite, proposed []protocol.BreakdownIssue) ([]int, error) {
	var out []int
	for _, p := range proposed {
		of, _, key := breakdownKeys(w, p.Title)
		record, err := r.recordedIssue(ctx, key)
		if err != nil {
			return nil, err
		}
		if record != nil && strings.HasPrefix(record.Entry, of) && !slices.Contains(out, record.Issue) {
			out = append(out, record.Issue)
		}
	}
	return out, nil
}

// skippedBreakdown says whether the write of the task that an entry names was
// skipped, which may have left its issue without its links.
func (r *Reactor) skippedBreakdown(ctx context.Context, w breakdownWrite, entry string) (bool, error) {
	name, _, _ := strings.Cut(strings.TrimPrefix(entry, breakdownEntry), "/")
	number, err := strconv.Atoi(name)
	if err != nil {
		return false, fmt.Errorf("the entry %q names no task: %w", entry, err)
	}
	task := store.ItemRef{Repo: w.task.Repo, Number: number, Kind: store.KindTask}
	ended, err := r.store.EventByKey(ctx, store.SourceDispatcher, keyBreakdownEnded+task.String())
	return ended != nil && ended.Type == EventBreakdownSkipped, err
}

// ensureBreakdownIssue returns the issue of a proposed one, which it creates
// unless the log or GitHub holds it for the Feature and the title, open or
// closed.
func (r *Reactor) ensureBreakdownIssue(ctx context.Context, w breakdownWrite, p protocol.BreakdownIssue) (carriedIssue, error) {
	of, print, key := breakdownKeys(w, p.Title)
	done, err := r.recordedIssue(ctx, key)
	if err != nil {
		return carriedIssue{}, err
	}
	if done != nil {
		own := strings.HasPrefix(done.Entry, of)
		if !own {
			own, err = r.skippedBreakdown(ctx, w, done.Entry)
		}
		return carriedIssue{number: done.Issue, own: own}, err
	}
	mark := events.BreakdownMark(w.repo, w.feature, print)
	number, err := r.refinements.FindRefinement(ctx, w.repo, mark, w.since.Add(-refineFindMargin))
	if err != nil {
		return carriedIssue{}, &refineTrackerError{err}
	}
	if number == 0 {
		number, err = r.refinements.CreateProposal(ctx, w.repo, breakdownProposal(mark, w.feature, p))
		if err != nil {
			return carriedIssue{}, &refineTrackerError{err}
		}
		r.log.Info("issue of a breakdown created", "task", w.task.String(), "feature", w.feature, "created", number)
	}
	record := proposalRecord{Repo: w.repo, Issue: number, Entry: of + print}
	return carriedIssue{number: number, own: true}, r.recordProposal(ctx, events.ProposalWritten, key, record)
}

// breakdownFingerprint follows from the Feature and the title without its
// case, spacing and invisible characters.
func breakdownFingerprint(repo string, feature int, title string) string {
	normal := strings.ToLower(strings.Join(strings.Fields(clean(title)), " "))
	sum := sha256.Sum256([]byte(strings.ToLower(repo) + "#" + strconv.Itoa(feature) + "\n" + normal))
	return hex.EncodeToString(sum[:])
}

// asciiPunctuation is what a backslash escapes in Markdown.
const asciiPunctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

var (
	anyMention       = regexp.MustCompile(`@([A-Za-z0-9])`)
	numericReference = regexp.MustCompile(`&#`)
	namedReference   = regexp.MustCompile(`&([A-Za-z][A-Za-z0-9]*;)`)
	// closingReference is a keyword of GitHub with the issue it would close,
	// in the forms a body may give it.
	closingReference = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:es|ed)?|resolve[sd]?)\b[\s:*_]*` +
		`(?:https?://github\.com/[\w.-]+/[\w.-]+/(?:issues|pull)/|(?:[\w.-]+/[\w.-]+)?#|GH-)\d+`)
)

// harmless breaks what GitHub acts on in a text of a session with a character
// nobody sees: a mention, a closing keyword with its issue, and a comment,
// which would hide text from the person who reads the proposal. GitHub decodes
// character references and backslash escapes before it looks for the first two,
// so the references are broken too and the escapes are seen through.
func harmless(text string) string {
	// First, so that no reference is left to decode to what is broken below.
	// HTML takes a numeric one without its semicolon.
	text = numericReference.ReplaceAllString(text, "&\u200b#\u200b")
	text = namedReference.ReplaceAllString(text, "&\u200b$1")
	text = anyMention.ReplaceAllString(text, "@\u200b$1")
	text = withoutClosing(text)
	return strings.ReplaceAll(text, "<!--", "<\u200b!--")
}

// withoutClosing puts the character before the number of each issue a closing
// keyword names, as the text reads without its backslash escapes.
func withoutClosing(text string) string {
	// at holds the place in text of each byte of read.
	var read []byte
	var at []int
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) && strings.IndexByte(asciiPunctuation, text[i+1]) >= 0 {
			i++
		}
		read, at = append(read, text[i]), append(at, i)
	}
	var out strings.Builder
	done := 0
	for _, found := range closingReference.FindAllIndex(read, -1) {
		number := at[len(bytes.TrimRight(read[:found[1]], "0123456789"))]
		out.WriteString(text[done:number])
		out.WriteString("\u200b")
		done = number
	}
	out.WriteString(text[done:])
	return out.String()
}

func shortened(text string, n int) string {
	if runes := []rune(text); len(runes) > n {
		return string(runes[:n])
	}
	return text
}

// breakdownProposal is the issue of a proposed one.
func breakdownProposal(mark string, feature int, p protocol.BreakdownIssue) events.NewProposal {
	title := strings.Join(strings.Fields(clean(p.Title)), " ")
	// A title mentions nobody and links nothing.
	title = strings.ReplaceAll(harmless(title), "#", "#\u200b")
	text := clean(strings.ReplaceAll(p.Body, "\r\n", "\n"))
	body := fmt.Sprintf("%s\nParent Feature: #%d\n\nA breakdown of the Feature proposed this and the partition dispatcher "+
		"wrote it. It is not released: a person reads it, changes it and marks it ready, or closes it.\n\n%s",
		mark, feature, harmless(text))
	// Cut what is sent: harmless adds characters.
	return events.NewProposal{Title: shortened(title, breakdownTitle), Body: shortened(body, breakdownBody), Labels: []string{config.ProposalLabel, breakdownLabel}}
}
