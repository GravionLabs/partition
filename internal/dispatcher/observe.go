// The watching session (ADR 0009): the limits of its starts (see costlimits.go
// for those of cost), what it is given
// and the check of the report it returns. It writes nothing to GitHub; the
// issues from a report are written by proposal.go.

package dispatcher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the watching session, all of the dispatcher.
const (
	// EventReportAccepted holds the entries of a report that are kept.
	EventReportAccepted = "report.accepted"
	// EventReportEntryRefused records an entry that is not kept, and why.
	EventReportEntryRefused = "report.entry_refused"
)

const (
	// observeSpan is the least time between two observations of a repository.
	observeSpan = 24 * time.Hour
	// observeAtMost is the longest period ObserveSince gives, unless the
	// rhythm is longer.
	observeAtMost = 7 * 24 * time.Hour
)

// ObserveSince is the start of the period of an observation without --since:
// the start of the last one of the repository that succeeded, but at most 7
// days ago, or the length of its rhythm when that is longer. Without an
// earlier one it is the length of the rhythm, 7 days without a rhythm.
func ObserveSince(ctx context.Context, s *store.Store, repo string, rhythm config.Rhythm, now time.Time) (time.Time, error) {
	runs, err := limitReadsOf(s).taskRuns(ctx, flow.KindObserve, repo, now)
	return observeSince(runs, rhythm, now), err
}

// observeSince decides ObserveSince from the observations of the repository,
// the newest first.
func observeSince(runs []store.TaskRun, rhythm config.Rhythm, now time.Time) time.Time {
	length := time.Duration(rhythm.Days()) * 24 * time.Hour
	if length == 0 {
		length = observeAtMost
	}
	i := slices.IndexFunc(runs, func(r store.TaskRun) bool { return r.Step == flow.StepDone && !patternStarted(r.Cause) })
	if i < 0 {
		return now.Add(-length)
	}
	if earliest := now.Add(-max(observeAtMost, length)); runs[i].Started.Before(earliest) {
		return earliest
	}
	return runs[i].Started
}

// countOpenProposals counts the open proposals of a repository, without those of
// reviews and breakdowns.
func countOpenProposals(ctx context.Context, s *store.Store, tx store.Tx, repo string) (int, error) {
	return s.OpenProposalsTx(ctx, tx, repo, events.ProposalWritten, events.ProposalState, reviewEntry, breakdownEntry)
}

// observeLimits refuses the start of an observation with too many open
// proposals, while one of the repository runs, within a day of the last one
// unless a rhythm starts it, and after a cost limit was passed unless a person
// allows it. A task no worker ever took, a dropped one, is no run.
func observeLimits(s *store.Store, allowCost, byRhythm bool, now time.Time) func(context.Context, store.Tx, string) error {
	return func(ctx context.Context, tx store.Tx, repo string) error {
		open, err := countOpenProposals(ctx, s, tx, repo)
		if err != nil {
			return err
		}
		if open >= maxOpenProposals {
			return fmt.Errorf("%d proposals of %s are open, and with %d no watching session starts: close or finish some",
				open, repo, maxOpenProposals)
		}
		runs, week, err := taskRuns(ctx, s, tx, repo, flow.KindObserve, now)
		if err != nil {
			return err
		}
		if len(runs) == 0 {
			return nil
		}
		last := runs[0]
		next := last.Started.Add(observeSpan).UTC()
		if !slices.Contains(flow.TaskSteps(), last.Step) {
			return fmt.Errorf("%s still observes %s: the next is possible once it has ended, and not before %s",
				last.Ref, repo, next.Format(time.RFC3339))
		}
		if !byRhythm && now.Before(next) {
			return fmt.Errorf("%s was observed by %s within the last day: the next is possible at %s",
				repo, last.Ref, next.Format(time.RFC3339))
		}
		if allowCost {
			return nil
		}
		return costPassed(ctx, s, flow.KindObserve, runs, week)
	}
}

// Bounds of what an observation is given.
const (
	observeLines    = 100
	observeLineSize = 500
	observeBlock    = 60_000
)

// ObserveInput is what the prompt of an observation says at {input}: the report
// of the period from since to now, the comparison with the period of the same
// length before it, the handovers with their reasons and the failed sessions,
// each with the positions of their events, and the files with the most
// conflicts, in marked blocks. The session reads
// nothing from the database itself.
func ObserveInput(ctx context.Context, s *store.Store, repo string, since, now time.Time) (string, error) {
	return observeInput(ctx, s, repo, since, now, nil)
}

// observeInput is ObserveInput with the lines of the pattern the observation is
// about, none for one without.
func observeInput(ctx context.Context, s *store.Store, repo string, since, now time.Time, pattern []string) (string, error) {
	repo, err := s.CanonicalRepo(ctx, repo)
	if err != nil {
		return "", err
	}
	current, err := report.Read(ctx, s, since, now, repo)
	if err != nil {
		return "", err
	}
	comparison, err := report.Compare(ctx, s, since.Add(-now.Sub(since)), since, since, now, repo)
	if err != nil {
		return "", err
	}
	var reportText, comparisonText strings.Builder
	if err := current.Markdown(&reportText); err != nil {
		return "", err
	}
	if err := comparison.Markdown(&comparisonText); err != nil {
		return "", err
	}

	writes, err := s.IssueEvents(ctx, repo, events.TrackerWrite)
	if err != nil {
		return "", err
	}
	var handovers []string
	for _, ev := range writes {
		var w write
		if ev.Time.Before(since) || ev.Item == nil {
			continue
		}
		if err := json.Unmarshal(ev.Payload, &w); err != nil {
			return "", fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if w.Action.Kind != flow.ActionHandover {
			continue
		}
		handovers = append(handovers, fmt.Sprintf("- event %d, %s, %s: %s",
			ev.Position, ev.Item, ev.Time.UTC().Format(time.RFC3339), oneLine(w.Action.Reason)))
	}
	sessions, err := s.FailedSessions(ctx, repo, since)
	if err != nil {
		return "", err
	}
	var failed []string
	for _, f := range sessions {
		what := oneLine(f.Summary)
		if f.Type == store.EventJobLeaseLost {
			what = "the lease was lost"
		}
		failed = append(failed, fmt.Sprintf("- event %d, %s, %s, role %s: %s",
			f.Position, f.Item, f.Time.UTC().Format(time.RFC3339), f.Role, what))
	}

	var conflicting []string
	for _, f := range current.ConflictFiles {
		conflicting = append(conflicting, fmt.Sprintf("- %s, %s: sessions %d, items %d",
			f.Repo, oneLine(f.Path), f.Sessions, f.Items))
	}

	idle, err := idleLines(ctx, s, repo, since, now)
	if err != nil {
		return "", err
	}
	waiting, err := waitingLines(ctx, s, repo, since, now)
	if err != nil {
		return "", err
	}

	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	mark := hex.EncodeToString(random)
	var out strings.Builder
	fmt.Fprintf(&out, "The period is from %s to %s.\n", since.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
	block := func(name, text string) {
		fmt.Fprintf(&out, "\n<<<data %s %s\n%s\ndata %s %s>>>\n", name, mark, clean(text), name, mark)
	}
	block("report", cut(reportText.String(), observeBlock))
	block("comparison", cut(comparisonText.String(), observeBlock))
	block("handovers", list(handovers))
	block("failed-sessions", list(failed))
	block("conflict-files", list(conflicting))
	block("idle-times", list(idle))
	block("waited-for-blockers", list(waiting))
	if len(pattern) > 0 {
		block("pattern", strings.Join(pattern, "\n"))
	}
	return out.String(), nil
}

// list writes the latest lines and says how many are left out.
func list(lines []string) string {
	switch {
	case len(lines) == 0:
		return "None."
	case len(lines) > observeLines:
		return fmt.Sprintf("%d earlier ones are left out.\n", len(lines)-observeLines) +
			strings.Join(lines[len(lines)-observeLines:], "\n")
	}
	return strings.Join(lines, "\n")
}

// oneLine is a text of a session or a check on one line of a bounded length.
func oneLine(text string) string {
	return cut(strings.Join(strings.Fields(clean(text)), " "), observeLineSize)
}

// cut keeps at most n characters.
func cut(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n]) + " [cut]"
}

// clean drops control and invisible characters, but no line break or tab.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, text)
}

// RefusedEntry is the payload of EventReportEntryRefused.
type RefusedEntry struct {
	// Entry counts from 1 in the report as the session wrote it.
	Entry  int                  `json:"entry"`
	Reason string               `json:"reason"`
	Report protocol.ReportEntry `json:"report"`
}

// checkReport records the report of a successful observation: the entries whose
// events are in the log and of the repository are kept, each other one is
// refused with its reason. It runs in the transaction of the decision that ends
// the task.
func (r *Reactor) checkReport(ctx context.Context, tx store.Tx, ref store.ItemRef, ev *store.Event) error {
	var p struct {
		Outcome protocol.Outcome      `json:"outcome"`
		Result  protocol.ReportResult `json:"result"`
	}
	// The flow fails the task for a result that cannot be read.
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.Outcome != protocol.OutcomeSucceeded {
		return nil
	}
	var positions []int64
	for _, e := range p.Result.Entries {
		positions = append(positions, e.Events...)
	}
	repos, err := r.store.ReposOfPositionsTx(ctx, tx, positions)
	if err != nil {
		return err
	}
	kept := protocol.ReportResult{Entries: []protocol.ReportEntry{}}
	for i, entry := range p.Result.Entries {
		var reasons []string
		for _, position := range entry.Events {
			repo, found := repos[position]
			switch {
			case !found:
				reasons = append(reasons, fmt.Sprintf("event %d is not in the log", position))
			case repo != "" && !strings.EqualFold(repo, ref.Repo):
				reasons = append(reasons, fmt.Sprintf("event %d belongs to another repository", position))
			}
		}
		if len(reasons) == 0 {
			kept.Entries = append(kept.Entries, entry)
			continue
		}
		payload, err := json.Marshal(RefusedEntry{Entry: i + 1, Reason: strings.Join(reasons, "; "), Report: entry})
		if err != nil {
			return err
		}
		if err := r.appendTx(ctx, tx, ref, EventReportEntryRefused,
			fmt.Sprintf("report-refused/%s/%d/%d", ref, ev.Position, i+1), payload); err != nil {
			return err
		}
		r.log.Warn("entry of a report refused", "item", ref.String(), "entry", i+1, "reason", strings.Join(reasons, "; "))
	}
	payload, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, EventReportAccepted, fmt.Sprintf("report/%s/%d", ref, ev.Position), payload)
}
