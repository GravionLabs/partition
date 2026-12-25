// The watching session (ADR 0009): the limits of its starts, what it is given
// and the check of the report it returns. It writes nothing to GitHub; the
// issues from a report are written by proposal.go.

package dispatcher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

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
	// EventObserveLimits records the cost limits of partition.yaml, of no item,
	// so that a start by a person holds to them.
	EventObserveLimits = "observe.limits"
)

const (
	// observeSpan is the least time between two observations of a repository.
	observeSpan = 24 * time.Hour
	// observeWeek is the span of the limit of the cost of several runs.
	observeWeek = 7 * 24 * time.Hour
)

// ObserveLimits are the limits of the known cost of the watching session in one
// repository.
type ObserveLimits struct {
	RunCostUSD  float64 `json:"run_cost_usd"`
	WeekCostUSD float64 `json:"week_cost_usd"`
}

// DefaultObserveLimits are the limits without a setting.
func DefaultObserveLimits() ObserveLimits {
	return ObserveLimits{RunCostUSD: flow.DefaultObserveRunCostUSD, WeekCostUSD: flow.DefaultObserveWeekCostUSD}
}

// lastObserveLimits returns the last recorded limits and the position of their
// event, the defaults and zero without one.
func lastObserveLimits(ctx context.Context, s *store.Store) (ObserveLimits, int64, error) {
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventObserveLimits, time.Time{})
	if err != nil || len(all) == 0 {
		return DefaultObserveLimits(), 0, err
	}
	last := all[len(all)-1]
	var limits ObserveLimits
	if err := json.Unmarshal(last.Payload, &limits); err != nil {
		return ObserveLimits{}, 0, fmt.Errorf("event %d: %w", last.Position, err)
	}
	return limits, last.Position, nil
}

// RecordObserveLimits writes the limits to the log when they differ from the
// ones that hold.
func RecordObserveLimits(ctx context.Context, s *store.Store, limits ObserveLimits) error {
	held, position, err := lastObserveLimits(ctx, s)
	if err != nil || held == limits {
		return err
	}
	payload, err := json.Marshal(limits)
	if err != nil {
		return err
	}
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "observe-limits/" + strconv.FormatInt(position, 10),
		Type: EventObserveLimits, Payload: payload,
	})
	return err
}

// observeLimits refuses the start of an observation with too many open
// proposals, while one of the repository runs, within a day of the last one, and after a cost limit was passed unless
// a person allows it. A task no worker ever took, a dropped one, is no run.
func observeLimits(s *store.Store, allowCost bool, now time.Time) func(context.Context, store.Tx, string) error {
	return func(ctx context.Context, tx store.Tx, repo string) error {
		open, err := s.OpenProposalsTx(ctx, tx, repo, EventProposalWritten, EventProposalState, reviewEntry)
		if err != nil {
			return err
		}
		if open >= maxOpenProposals {
			return fmt.Errorf("%d proposals of %s are open, and with %d no watching session starts: close or finish some",
				open, repo, maxOpenProposals)
		}
		// Read outside the transaction: the limits change only when the
		// dispatcher starts.
		limits, _, err := lastObserveLimits(ctx, s)
		if err != nil {
			return err
		}
		runs, err := s.TaskRunsTx(ctx, tx, repo, flow.KindObserve, flow.EventTaskRequested, now.Add(-observeWeek))
		if err != nil {
			return err
		}
		var week float64
		for _, run := range runs {
			week += run.RecentUSD
		}
		runs = slices.DeleteFunc(runs, func(r store.TaskRun) bool { return r.Step == flow.StepDropped })
		if len(runs) == 0 {
			return nil
		}
		last := runs[0]
		next := last.Started.Add(observeSpan).UTC()
		if !slices.Contains(flow.TaskSteps(), last.Step) {
			return fmt.Errorf("%s still observes %s: the next is possible once it has ended, and not before %s",
				last.Ref, repo, next.Format(time.RFC3339))
		}
		if now.Before(next) {
			return fmt.Errorf("%s was observed by %s within the last day: the next is possible at %s",
				repo, last.Ref, next.Format(time.RFC3339))
		}
		if allowCost {
			return nil
		}
		var passed []string
		if last.CostUSD > limits.RunCostUSD {
			passed = append(passed, fmt.Sprintf("%s cost $%.2f, more than $%.2f a run", last.Ref, last.CostUSD, limits.RunCostUSD))
		}
		if week > limits.WeekCostUSD {
			passed = append(passed, fmt.Sprintf("the runs of the last 7 days cost $%.2f, more than $%.2f", week, limits.WeekCostUSD))
		}
		if len(passed) > 0 {
			return errors.New(strings.Join(passed, "; ") + ": a person allows the next one with --allow-cost")
		}
		return nil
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
// each with the positions of their events, in marked blocks. The session reads
// nothing from the database itself.
func ObserveInput(ctx context.Context, s *store.Store, repo string, since, now time.Time) (string, error) {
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

	writes, err := s.IssueEvents(ctx, repo, EventTrackerWrite)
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
