// The report of an ended task, for partition task show.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// ShowTask writes what an ended task reports. The texts of a session are
// printed without control and invisible characters.
func ShowTask(ctx context.Context, s *store.Store, ref store.ItemRef, w io.Writer) error {
	if ref.Kind != store.KindTask {
		return fmt.Errorf("%s is not a task", ref)
	}
	item, err := s.GetItem(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("there is no task %s", ref)
	}
	if err != nil {
		return err
	}
	if !slices.Contains(flow.TaskSteps(), item.Step) {
		return fmt.Errorf("%s has not ended: it is %s", ref, item.Step)
	}
	all, err := s.EventsAfter(ctx, ref, 0)
	if err != nil {
		return err
	}
	var reason, summary string
	var result json.RawMessage
	var accepted *protocol.ReportResult
	var refused []RefusedEntry
	for _, ev := range all {
		if ev.Source != store.SourceDispatcher {
			continue
		}
		var into any
		var change struct {
			Reason string `json:"reason"`
		}
		var session struct {
			Summary string          `json:"summary"`
			Result  json.RawMessage `json:"result"`
		}
		var entry RefusedEntry
		switch ev.Type {
		case flow.EventStepChanged:
			into = &change
		case store.EventJobResult:
			into = &session
		case EventReportAccepted:
			accepted = &protocol.ReportResult{}
			into = accepted
		case EventReportEntryRefused:
			into = &entry
		default:
			continue
		}
		if err := json.Unmarshal(ev.Payload, into); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		switch ev.Type {
		case flow.EventStepChanged:
			reason = change.Reason
		case store.EventJobResult:
			summary, result = session.Summary, session.Result
		case EventReportEntryRefused:
			refused = append(refused, entry)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s of kind %s: %s\n", ref, item.FlowName, item.Step)
	if reason != "" {
		fmt.Fprintf(&b, "Reason: %s\n", oneLine(reason))
	}
	if summary != "" {
		fmt.Fprintf(&b, "Summary: %s\n", oneLine(summary))
	}
	switch {
	case item.FlowName == flow.KindObserve && accepted != nil:
		if len(accepted.Entries) == 0 {
			b.WriteString("\nThe report has no entry.\n")
		}
		for i, e := range accepted.Entries {
			positions := make([]string, len(e.Events))
			for i, p := range e.Events {
				positions[i] = strconv.FormatInt(p, 10)
			}
			fmt.Fprintf(&b, "\n%d. %s: %s\n   figure: %s, %s, %s\n   events: %s\n   %s\n", i+1, oneLine(e.Kind), oneLine(e.Subject),
				oneLine(e.Figure), oneLine(e.Direction), oneLine(e.Size), strings.Join(positions, ", "),
				strings.Join(strings.Fields(clean(e.Text)), " "))
		}
		if len(refused) > 0 {
			b.WriteString("\nRefused entries:\n")
			for _, r := range refused {
				fmt.Fprintf(&b, "- entry %d, %s: %s\n", r.Entry, oneLine(r.Report.Subject), r.Reason)
			}
		}
	case item.FlowName != flow.KindObserve && len(result) > 0:
		var verdict protocol.VerdictResult
		if json.Unmarshal(result, &verdict) == nil && verdict.Verdict != "" {
			fmt.Fprintf(&b, "Verdict: %s\n", oneLine(verdict.Verdict))
			for _, f := range verdict.Findings {
				fmt.Fprintf(&b, "- %s\n", oneLine(f.Text))
			}
		}
	}
	_, err = io.WriteString(w, b.String())
	return err
}
