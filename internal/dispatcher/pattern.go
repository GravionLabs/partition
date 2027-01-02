// A pattern of disturbances (docs/flow.md, "Patterns"): fixed thresholds,
// without a model, notice conflicts, a red base after green checks and an idle
// instance. What is noticed is written to the log, so that it stays due while
// something holds its observation back. A due pattern starts one observe task,
// whose report becomes one proposal; further figures are a comment there.

package dispatcher

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the patterns, all of the dispatcher and of no item.
const (
	// EventPatternNoticed holds a pattern with its figures.
	EventPatternNoticed = "pattern.noticed"
	// EventPatternCommented records that new figures were added to a proposal.
	EventPatternCommented = "pattern.commented"
)

// The patterns.
const (
	patternItem = "item_conflicts"
	patternFile = "file_conflicts"
	patternRed  = "red_base"
	patternIdle = "idle"
)

// The thresholds (docs/configuration.md).
const (
	// patternItemSessions is the number of conflict sessions of one item,
	// patternFileSessions that of the sessions of a repository whose conflicts
	// had one file within patternWindow.
	patternItemSessions = 3
	patternFileSessions = 5
	patternWindow       = 24 * time.Hour
	// patternAgain is the least time between two observations of a pattern
	// that gave no proposal, patternCommentEvery that between two comments.
	patternAgain        = 7 * 24 * time.Hour
	patternCommentEvery = 24 * time.Hour
)

// causePattern starts the cause of a task a pattern started; the positions of
// the noticed events follow, separated by commas.
const causePattern = "pattern/"

func patternStarted(cause string) bool { return strings.HasPrefix(cause, causePattern) }

// patternNote is the payload of EventPatternNoticed.
type patternNote struct {
	Repo    string    `json:"repo"`
	Pattern string    `json:"pattern"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
	Figures []string  `json:"figures"`
	Items   []int     `json:"items,omitempty"`
	Files   []string  `json:"files,omitempty"`
	Events  []int64   `json:"events"`
	// position is that of the event.
	position int64
}

func (n patternNote) fingerprint() string {
	sum := sha256.Sum256([]byte(causePattern + n.Pattern + "/" + n.Subject))
	return hex.EncodeToString(sum[:])
}

// patternStore is what the patterns read and write; *store.Store is one.
type patternStore interface {
	rhythmReadStore
	appendStore
	// CanonicalRepo returns the repository as a user was granted it.
	CanonicalRepo(ctx context.Context, repo string) (string, error)
	ConflictResults(ctx context.Context, repo string, since time.Time) ([]store.ConflictResult, error)
	IssueEventsSince(ctx context.Context, repo, typ string, since time.Time) ([]store.Event, error)
	EventsAfter(ctx context.Context, item store.ItemRef, position int64) ([]store.Event, error)
}

// patternWatch notices the patterns, adds new figures to the open proposals
// and starts the observation of a due pattern, one in the instance.
type patternWatch struct {
	store  patternStore
	limits limitReads
	// input is what the session of an observation is told of a period, with the
	// lines of its patterns.
	input     func(ctx context.Context, repo string, since, now time.Time, lines []string) (string, error)
	startTask func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error)
	// tracker is nil while the dispatcher does not write to GitHub.
	tracker   proposalComments
	now       func() time.Time
	log       *slog.Logger
	observing *observations
}

// proposalComments writes comments on proposals, as ProposalTracker says.
type proposalComments interface {
	CommentProposal(ctx context.Context, repo string, number int, mark, body string) error
}

// patternSettings are those of the repositories that the patterns follow.
type patternSettings interface {
	PatternRepositories() []string
	Accepting(repo string) bool
}

// routine looks at the patterns of each repository that asks for it.
func (w patternWatch) routine(every time.Duration, settings func() patternSettings) routine {
	return routine{name: "patterns", every: every, onEvent: true, run: func(ctx context.Context) error {
		// Without a tracker no proposal could be written, so no session is spent.
		if w.tracker == nil {
			return nil
		}
		return w.run(ctx, patternRepositories(settings()))
	}}
}

// patternRepositories are the repositories that ask for patterns and are
// switched on.
func patternRepositories(set patternSettings) []string {
	return slices.DeleteFunc(slices.Clone(set.PatternRepositories()), func(repo string) bool { return !set.Accepting(repo) })
}

// run looks at the patterns of the repositories.
func (w patternWatch) run(ctx context.Context, repos []string) error {
	var failed error
	for _, repo := range repos {
		if err := w.runRepo(ctx, repo); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the patterns of %s: %w", repo, err))
		}
	}
	return failed
}

func (w patternWatch) runRepo(ctx context.Context, repo string) error {
	repo, err := w.store.CanonicalRepo(ctx, repo)
	if err != nil {
		return err
	}
	now := w.now().UTC()
	facts, err := readPatternFacts(ctx, w.store, repo, now)
	if err != nil {
		return err
	}
	notes, err := patternNotes(ctx, w.store, repo)
	if err != nil {
		return err
	}
	if fresh := notes.fresh(facts.patterns(repo, now)); len(fresh) > 0 {
		if err := w.notice(ctx, fresh); err != nil {
			return err
		}
		if notes, err = patternNotes(ctx, w.store, repo); err != nil {
			return err
		}
	}
	if len(notes) == 0 {
		return nil
	}
	log, err := readProposalLog(ctx, w.store, repo)
	if err != nil {
		return err
	}
	if err := w.addFigures(ctx, repo, log, notes.latest(), now); err != nil {
		return err
	}
	return w.observe(ctx, repo, notes, log, now)
}

// notice writes patterns to the log.
func (w patternWatch) notice(ctx context.Context, found []patternNote) error {
	for _, n := range found {
		payload, err := json.Marshal(n)
		if err != nil {
			return err
		}
		// The last event of the evidence makes a note one event.
		if _, _, err := w.store.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Type: EventPatternNoticed, Payload: payload,
			Key: fmt.Sprintf("pattern/%s/%s/%d", strings.ToLower(n.Repo), n.fingerprint(), slices.Max(n.Events)),
		}); err != nil {
			return err
		}
	}
	return nil
}

// noticedPatterns are the noticed patterns of a repository by position.
type noticedPatterns map[int64]patternNote

// fresh are those of the found patterns to which something happened since each
// was last noticed.
func (notes noticedPatterns) fresh(found []patternNote) []patternNote {
	newest := map[string]int64{}
	for _, n := range notes {
		newest[n.fingerprint()] = max(newest[n.fingerprint()], slices.Max(n.Events))
	}
	return slices.DeleteFunc(found, func(n patternNote) bool { return slices.Max(n.Events) <= newest[n.fingerprint()] })
}

// latest is the last note of each pattern by its fingerprint.
func (notes noticedPatterns) latest() map[string]patternNote {
	latest := map[string]patternNote{}
	for _, n := range notes {
		if n.position > latest[n.fingerprint()].position {
			latest[n.fingerprint()] = n
		}
	}
	return latest
}

// patternNotes reads the noticed patterns of a repository.
func patternNotes(ctx context.Context, s repoEventStore, repo string) (noticedPatterns, error) {
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventPatternNoticed, time.Time{})
	if err != nil {
		return nil, err
	}
	out := noticedPatterns{}
	for _, ev := range all {
		var n patternNote
		if err := json.Unmarshal(ev.Payload, &n); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if strings.EqualFold(n.Repo, repo) {
			n.position = ev.Position
			out[ev.Position] = n
		}
	}
	return out, nil
}

// causeNotes are the notes a cause names.
func causeNotes(cause string, notes noticedPatterns) []patternNote {
	var out []patternNote
	for _, text := range strings.Split(strings.TrimPrefix(cause, causePattern), ",") {
		position, err := strconv.ParseInt(text, 10, 64)
		if n, ok := notes[position]; err == nil && ok {
			out = append(out, n)
		}
	}
	return out
}

// patternTasks are, by number, the notes of each observation of a pattern of a
// repository.
func patternTasks(ctx context.Context, s rhythmReadStore, repo string) (map[int][]patternNote, error) {
	tasks, err := s.FlowTasks(ctx, flow.KindObserve, flow.EventTaskRequested, flow.EventStepChanged)
	if err != nil {
		return nil, err
	}
	notes, err := patternNotes(ctx, s, repo)
	if err != nil {
		return nil, err
	}
	out := map[int][]patternNote{}
	for _, t := range tasks {
		if strings.EqualFold(t.Ref.Repo, repo) && patternStarted(t.Cause) {
			out[t.Ref.Number] = causeNotes(t.Cause, notes)
		}
	}
	return out, nil
}

// patternFacts are what the log says of the last days of a repository.
// readPatternFacts reads them, patterns decides from them.
type patternFacts struct {
	// conflicts are the results of patternAgain that name files in conflict.
	conflicts []conflictFact
	// sessions are the conflict sessions of each item that had one within
	// patternWindow.
	sessions []sessionFact
	// reds and idles are those of patternWindow, also of other repositories.
	reds  []redFact
	idles []idleFact
	// checks is the conclusion of the last checks of a merged pull request.
	checks map[mergedPull]string
}

type conflictFact struct {
	position int64
	item     store.ItemRef
	at       time.Time
	files    []string
}

type sessionFact struct {
	item store.ItemRef
	// events are the sessions of the whole history: the counter in the payload
	// starts anew when the item is given back or accepted again.
	events []int64
}

type redFact struct {
	position int64
	events.RedBase
}

type idleFact struct {
	position int64
	store.Idle
}

// mergedPull is a pull request of an item.
type mergedPull struct{ item, pull int }

// readPatternFacts reads what patterns decides from.
func readPatternFacts(ctx context.Context, s patternStore, repo string, now time.Time) (patternFacts, error) {
	since := now.Add(-patternWindow)
	f := patternFacts{checks: map[mergedPull]string{}}
	results, err := s.ConflictResults(ctx, repo, now.Add(-patternAgain))
	if err != nil {
		return f, err
	}
	for _, c := range results {
		f.conflicts = append(f.conflicts, conflictFact{c.Position, c.Item, c.Time, protocol.ConflictFilesOf(c.Result)})
	}
	if f.sessions, err = readConflictSessions(ctx, s, repo, since); err != nil {
		return f, err
	}
	reds, err := s.RepoEventsSince(ctx, events.SourceGitHub, events.BaseRed, since)
	if err != nil {
		return f, err
	}
	for _, ev := range reds {
		red := redFact{position: ev.Position}
		if err := json.Unmarshal(ev.Payload, &red.RedBase); err != nil {
			return f, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		f.reds = append(f.reds, red)
		if !strings.EqualFold(red.Repo, repo) || red.GreenUnknown {
			continue
		}
		if err := f.readChecks(ctx, s, repo, red.Merges); err != nil {
			return f, err
		}
	}
	idles, err := s.RepoEventsSince(ctx, store.SourceDispatcher, store.EventIdleStarted, since)
	if err != nil {
		return f, err
	}
	for _, ev := range idles {
		idle := idleFact{position: ev.Position}
		if err := json.Unmarshal(ev.Payload, &idle.Idle); err != nil {
			return f, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		f.idles = append(f.idles, idle)
	}
	return f, nil
}

func readConflictSessions(ctx context.Context, s patternStore, repo string, since time.Time) ([]sessionFact, error) {
	recent, err := s.IssueEventsSince(ctx, repo, flow.EventConflictSession, since)
	if err != nil {
		return nil, err
	}
	var out []sessionFact
	for _, ev := range recent {
		if ev.Item == nil || slices.ContainsFunc(out, func(f sessionFact) bool { return f.item == *ev.Item }) {
			continue
		}
		history, err := s.EventsAfter(ctx, *ev.Item, 0)
		if err != nil {
			return nil, err
		}
		of := sessionFact{item: *ev.Item}
		for _, e := range history {
			if e.Type == flow.EventConflictSession {
				of.events = append(of.events, e.Position)
			}
		}
		out = append(out, of)
	}
	return out, nil
}

// readChecks reads the checks of the merged pull requests, up to the first
// that is of no item.
func (f patternFacts) readChecks(ctx context.Context, s patternStore, repo string, merges []events.BaseMerge) error {
	for _, m := range merges {
		if m.Pull == 0 || m.Item == 0 {
			return nil
		}
		history, err := s.EventsAfter(ctx, store.ItemRef{Repo: repo, Number: m.Item}, 0)
		if err != nil {
			return err
		}
		for _, e := range history {
			if e.Type != events.ChecksCompleted {
				continue
			}
			var c events.Checks
			if err := json.Unmarshal(e.Payload, &c); err != nil {
				return fmt.Errorf("event %d: %w", e.Position, err)
			}
			if c.Pull == m.Pull {
				f.checks[mergedPull{m.Item, m.Pull}] = c.Conclusion
			}
		}
	}
	return nil
}

// patterns are the patterns the facts show at now.
func (f patternFacts) patterns(repo string, now time.Time) []patternNote {
	out := slices.Concat(f.fileConflicts(now.Add(-patternWindow)), f.itemConflicts(), f.redBases(repo), f.idleTimes(repo))
	for i := range out {
		out[i].Repo, out[i].At = repo, now
	}
	return out
}

// fileConflicts are the files that were in the conflicts of many sessions.
func (f patternFacts) fileConflicts(since time.Time) []patternNote {
	byFile := map[string][]conflictFact{}
	for _, c := range f.conflicts {
		for _, file := range c.files {
			if !c.at.Before(since) {
				byFile[file] = append(byFile[file], c)
			}
		}
	}
	var out []patternNote
	for _, file := range slices.Sorted(maps.Keys(byFile)) {
		of := byFile[file]
		if len(of) < patternFileSessions {
			continue
		}
		n := patternNote{Pattern: patternFile, Subject: file, Files: []string{file}}
		for _, c := range of {
			n.Events = append(n.Events, c.position)
			if c.item.Kind == store.KindIssue && !slices.Contains(n.Items, c.item.Number) {
				n.Items = append(n.Items, c.item.Number)
			}
		}
		n.Figures = []string{fmt.Sprintf("%d sessions of 24 hours had this file in their conflicts, of %s", len(of), count(len(n.Items), "item"))}
		out = append(out, n)
	}
	return out
}

// itemConflicts are the items with many conflict sessions, each with the files
// of its conflicts.
func (f patternFacts) itemConflicts() []patternNote {
	var out []patternNote
	for _, of := range f.sessions {
		if len(of.events) < patternItemSessions {
			continue
		}
		var files []string
		for _, c := range f.conflicts {
			for _, file := range c.files {
				if c.item == of.item && !slices.Contains(files, file) {
					files = append(files, file)
				}
			}
		}
		out = append(out, patternNote{
			Pattern: patternItem, Subject: strconv.Itoa(of.item.Number), Items: []int{of.item.Number}, Files: files, Events: of.events,
			Figures: []string{fmt.Sprintf("item #%d got %s that solve conflicts", of.item.Number, count(len(of.events), "session"))},
		})
	}
	return out
}

// redBases are the bases of the repository that turned red after green checks.
func (f patternFacts) redBases(repo string) []patternNote {
	var out []patternNote
	for _, red := range f.reds {
		if !strings.EqualFold(red.Repo, repo) {
			continue
		}
		items, green := f.greenMerges(red)
		if !green {
			continue
		}
		var checks []string
		for _, c := range red.Failed {
			checks = append(checks, oneLine(c.Name))
		}
		slices.Sort(checks)
		out = append(out, patternNote{
			Pattern: patternRed, Subject: red.Branch + ": " + strings.Join(checks, ", "), Items: items, Events: []int64{red.position},
			Figures: []string{fmt.Sprintf("the base turned red at %s after %s whose own checks were green", red.Commit, count(len(red.Merges), "commit"))},
		})
	}
	return out
}

// greenMerges says whether the base turned red by commits that all came from
// pull requests of items whose last checks were green: whichever of them it
// was, its own checks were green. It returns their items.
func (f patternFacts) greenMerges(red redFact) (items []int, green bool) {
	if red.GreenUnknown || len(red.Merges) == 0 {
		return nil, false
	}
	for _, m := range red.Merges {
		if m.Pull == 0 || m.Item == 0 || f.checks[mergedPull{m.Item, m.Pull}] != events.ConclusionSuccess {
			return nil, false
		}
		items = append(items, m.Item)
	}
	return items, true
}

// idleTimes are the idle times of the instance in which the items of the
// repository held up the most.
func (f patternFacts) idleTimes(repo string) []patternNote {
	var out []patternNote
	for _, idle := range f.idles {
		if !strings.EqualFold(cmp.Or(idle.HoldsMost, idle.Repo), repo) {
			continue
		}
		n := patternNote{Pattern: patternIdle, Subject: patternIdle, Events: []int64{idle.position}, Figures: []string{
			"the instance was idle from " + idle.Since.UTC().Format(time.RFC3339) + " and items of this repository held up the most"}}
		if strings.EqualFold(idle.Repo, repo) && idle.Number > 0 {
			n.Items = []int{idle.Number}
		}
		out = append(out, n)
	}
	return out
}

// patternDue says whether the latest note of a pattern asks for an
// observation.
func patternDue(n patternNote, log proposalLog, tasks []store.FlowTask, notes noticedPatterns, now time.Time) bool {
	fp := n.fingerprint()
	gave := map[string]bool{}
	for issue, mark := range log.marks {
		if !slices.Contains(mark.Fingerprints, fp) {
			continue
		}
		// An open one gets the figures, one declined is never proposed again,
		// and after a completed one only what is noticed later counts.
		if log.open[issue] || log.declined[issue] || n.position <= log.closed[issue] {
			return false
		}
		gave[taskOf(mark.Entry)] = true
	}
	for _, t := range slices.Backward(tasks) {
		if !strings.EqualFold(t.Ref.Repo, n.Repo) || !patternStarted(t.Cause) {
			continue
		}
		covered := causeNotes(t.Cause, notes)
		i := slices.IndexFunc(covered, func(c patternNote) bool { return c.fingerprint() == fp })
		if i < 0 {
			continue
		}
		if !taskEnded(t.Step) {
			return false
		}
		// One that gave no proposal is not repeated at once.
		return gave[fmt.Sprintf("task-%d", t.Ref.Number)] ||
			n.position > covered[i].position && now.Sub(t.Started) >= patternAgain
	}
	return true
}

// due are the patterns whose observation starts first: of those that are due
// the ones of the kind that was noticed first, in the order of the log.
func (notes noticedPatterns) due(log proposalLog, tasks []store.FlowTask, now time.Time) []patternNote {
	var due []patternNote
	for _, n := range notes.latest() {
		if patternDue(n, log, tasks, notes, now) {
			due = append(due, n)
		}
	}
	slices.SortFunc(due, func(a, b patternNote) int { return cmp.Compare(a.position, b.position) })
	return slices.DeleteFunc(due, func(n patternNote) bool { return n.Pattern != due[0].Pattern })
}

// patternPeriod is the start of the period of an observation of patterns: that
// of the evidence of the oldest, at most observeAtMost ago.
func patternPeriod(due []patternNote, now time.Time) time.Time {
	since := now
	for _, n := range due {
		if n.At.Before(since) {
			since = n.At
		}
	}
	since = since.Add(-patternWindow)
	if earliest := now.Add(-observeAtMost); since.Before(earliest) {
		return earliest
	}
	return since
}

// patternCause is the cause of the task that observes the patterns.
func patternCause(due []patternNote) string {
	var positions []string
	for _, n := range due {
		positions = append(positions, strconv.FormatInt(n.position, 10))
	}
	return causePattern + strings.Join(positions, ",")
}

// observe starts one observation of the patterns that are due, unless
// something holds it back; then they stay due.
func (w patternWatch) observe(ctx context.Context, repo string, notes noticedPatterns, log proposalLog, now time.Time) error {
	w.observing.Lock()
	defer w.observing.Unlock()
	st, err := loadRhythms(ctx, w.store, flow.KindObserve)
	if err != nil {
		return err
	}
	due := notes.due(log, st.tasks, now)
	if len(due) == 0 {
		return nil
	}
	// The same limits as for a start by a rhythm, and one observation the
	// dispatcher started at a time.
	code, reason, err := rhythmBlocked(ctx, w.store, w.limits, st, flow.KindObserve, repo, now)
	if err != nil {
		return err
	}
	if running := st.running(); code == "" && running != "" {
		code, reason = protocol.RhythmWaiting, "it waits until "+running+" has ended"
	}
	if code != "" {
		w.log.Debug("the observation of a pattern does not start", "repo", repo, "reason", reason)
		return nil
	}
	var lines []string
	for _, n := range due {
		lines = append(lines, patternLine(n))
	}
	input, err := w.input(ctx, repo, patternPeriod(due, now), now, lines)
	if err != nil {
		return err
	}
	ref, started, err := w.startTask(ctx, TaskRequest{
		Kind: flow.KindObserve, Repo: repo, Cause: patternCause(due), Input: input,
		Now: func() time.Time { return now }, byRhythm: true,
	})
	if err != nil {
		w.log.Warn("the observation of a pattern was refused", "repo", repo, "error", err)
		return nil
	}
	if started {
		w.log.Info("a pattern started an observation", "repo", repo, "pattern", due[0].Pattern, "task", ref.String())
	}
	return nil
}

// patternLine is one pattern as the session and a proposal are told it. Names
// of files and checks come from sessions and GitHub.
func patternLine(n patternNote) string {
	line := fmt.Sprintf("- event %d, pattern %s %s: %s", n.position, n.Pattern, oneLine(n.Subject), strings.Join(n.Figures, "; "))
	if len(n.Items) > 0 {
		var items []string
		for _, i := range n.Items {
			items = append(items, fmt.Sprintf("#%d", i))
		}
		line += "; items " + strings.Join(items, ", ")
	}
	if len(n.Files) > 0 {
		var files []string
		for _, f := range n.Files {
			files = append(files, oneLine(f))
		}
		line += "; files " + strings.Join(files, ", ")
	}
	var positions []string
	for _, p := range n.Events {
		positions = append(positions, strconv.FormatInt(p, 10))
	}
	return line + "; events " + strings.Join(positions, ", ")
}

type patternComments struct {
	Repo    string    `json:"repo"`
	Issue   int       `json:"issue"`
	Through int64     `json:"through"`
	At      time.Time `json:"at"`
}

// patternComment is a comment that is due on the proposal of a pattern.
type patternComment struct {
	issue int
	// news are the notes it holds, in the order of the log.
	news []patternNote
}

// through is the position of the last note of the comment.
func (c patternComment) through() int64 { return c.news[len(c.news)-1].position }

// body is the text of the comment.
func (c patternComment) body() string {
	var body strings.Builder
	body.WriteString("The partition dispatcher noticed this pattern again. The figures now:\n\n")
	var lines []string
	for _, n := range c.news {
		lines = append(lines, patternLine(n))
	}
	fence(&body, quotedText(strings.Join(lines, "\n"), observeBlock))
	return body.String()
}

// patternCommentsDue are the comments with the figures noticed since the last
// time, one for each open proposal of a pattern, at most once a day. written
// are the earlier comments in the order of the log, also of other
// repositories.
func patternCommentsDue(repo string, log proposalLog, written []patternComments, latest map[string]patternNote, now time.Time) []patternComment {
	last := maps.Clone(log.patterns)
	for _, c := range written {
		if _, ok := last[c.Issue]; ok && strings.EqualFold(c.Repo, repo) {
			last[c.Issue] = c
		}
	}
	var out []patternComment
	for _, issue := range slices.Sorted(maps.Keys(last)) {
		was := last[issue]
		if !log.open[issue] || now.Sub(was.At) < patternCommentEvery {
			continue
		}
		due := patternComment{issue: issue}
		for _, fp := range log.marks[issue].Fingerprints {
			if n, ok := latest[fp]; ok && n.position > was.Through {
				due.news = append(due.news, n)
			}
		}
		if len(due.news) == 0 {
			continue
		}
		slices.SortFunc(due.news, func(a, b patternNote) int { return cmp.Compare(a.position, b.position) })
		out = append(out, due)
	}
	return out
}

// addFigures writes the comments that are due.
func (w patternWatch) addFigures(ctx context.Context, repo string, log proposalLog, latest map[string]patternNote, now time.Time) error {
	all, err := w.store.RepoEventsSince(ctx, store.SourceDispatcher, EventPatternCommented, time.Time{})
	if err != nil {
		return err
	}
	written := make([]patternComments, len(all))
	for i, ev := range all {
		if err := json.Unmarshal(ev.Payload, &written[i]); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
	}
	for _, c := range patternCommentsDue(repo, log, written, latest, now) {
		mark := fmt.Sprintf("<!-- partition:pattern through=%d -->", c.through())
		if err := w.tracker.CommentProposal(ctx, repo, c.issue, mark, c.body()); err != nil {
			// Without a record it is tried again at a later pass.
			w.log.Warn("the figures of a pattern were not added", "repo", repo, "issue", c.issue, "error", err)
			continue
		}
		payload, err := json.Marshal(patternComments{Repo: repo, Issue: c.issue, Through: c.through(), At: now})
		if err != nil {
			return err
		}
		if _, _, err := w.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
			Source: store.SourceDispatcher, Type: EventPatternCommented, Payload: payload,
			Key: fmt.Sprintf("pattern-commented/%s#%d/%d", repo, c.issue, c.through()),
		}); err != nil {
			return err
		}
	}
	return nil
}
