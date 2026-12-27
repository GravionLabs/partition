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
	"time"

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
	var rules []AcceptedRule
	var refusedRules []RefusedRule
	var checked *onboardChecked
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
		var rule RefusedRule
		var kept struct {
			Proposals []AcceptedRule `json:"proposals"`
		}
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
		case EventOnboardChecked:
			checked = &onboardChecked{}
			into = checked
		case EventRulesAccepted:
			into = &kept
		case EventRuleRefused:
			into = &rule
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
		case EventRulesAccepted:
			rules = kept.Proposals
		case EventRuleRefused:
			refusedRules = append(refusedRules, rule)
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
	case item.FlowName == flow.KindOnboard:
		showOnboard(&b, item.Step, result, checked)
	case item.FlowName == flow.KindProjectReview, item.FlowName == flow.KindBreakdown:
		if err := showFromState(&b, item, all); err != nil {
			return err
		}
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
	case item.FlowName == flow.KindRefine:
		var r protocol.Refinement
		if item.Step == flow.StepDone && json.Unmarshal(result, &r) == nil {
			showRefinement(&b, r)
		}
	case item.FlowName == flow.KindReleaseCheck:
		var r protocol.ReleaseCheckResult
		if item.Step == flow.StepDone && json.Unmarshal(result, &r) == nil {
			for i, p := range r.Points {
				holds := "no"
				if p.Holds {
					holds = "yes"
				}
				fmt.Fprintf(&b, "\n%d. %s: %s\n   %s\n", i+1, holds, oneLine(p.Point), strings.Join(strings.Fields(clean(p.Saw)), " "))
			}
		}
	case item.FlowName == flow.KindLearn:
		if item.Step == flow.StepDone && len(rules) == 0 {
			b.WriteString("\nNo proposal is kept.\n")
		}
		for i, a := range rules {
			ids := make([]string, len(a.Findings))
			for i, f := range a.Findings {
				ids[i] = f.ID
			}
			fmt.Fprintf(&b, "\n%d. %s: %s\n   findings: %s\n   %s\n", i+1, oneLine(a.Rule.Measure), oneLine(a.Rule.Cause),
				strings.Join(ids, ", "), strings.Join(strings.Fields(clean(a.Rule.Wording)), " "))
		}
		if len(refusedRules) > 0 {
			b.WriteString("\nRefused proposals:\n")
			for _, r := range refusedRules {
				fmt.Fprintf(&b, "- entry %d, %s: %s\n", r.Entry, oneLine(r.Cause), r.Reason)
			}
		}
	case item.FlowName != flow.KindObserve && len(result) > 0:
		showVerdict(&b, result)
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// showVerdict writes a verdict with its findings and, of an acceptance, what it
// says of each point it tried.
func showVerdict(b *strings.Builder, result json.RawMessage) {
	var verdict protocol.VerdictResult
	if json.Unmarshal(result, &verdict) != nil || verdict.Verdict == "" {
		return
	}
	fmt.Fprintf(b, "Verdict: %s\n", oneLine(verdict.Verdict))
	for _, f := range verdict.Findings {
		b.WriteString(findingLine(f))
	}
	tried := func(point, result, done string) {
		fmt.Fprintf(b, "%s: %s: %s\n", point, oneLine(result), strings.Join(strings.Fields(clean(done)), " "))
	}
	// Points of another shape are left out: no result is refused for them.
	var items []protocol.CandidateItem
	if json.Unmarshal(verdict.Items, &items) == nil {
		for _, item := range items {
			for _, c := range item.Criteria {
				tried(fmt.Sprintf("#%d, criterion %d", item.Item, c.Criterion), c.Result, c.Done)
			}
		}
	}
	var path protocol.TriedPath
	if json.Unmarshal(verdict.MainPath, &path) == nil && path.Result != "" {
		tried("Main path", path.Result, path.Done)
	}
}

// showBreakdownIssues says what became of the issues of a breakdown.
func showBreakdownIssues(b *strings.Builder, all []store.Event) error {
	for _, ev := range all {
		if ev.Type != EventBreakdownWritten && ev.Type != EventBreakdownSkipped {
			continue
		}
		var p breakdownRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		numbers := make([]string, len(p.Issues))
		for i, n := range p.Issues {
			numbers[i] = "#" + strconv.Itoa(n)
		}
		named := strings.Join(numbers, ", ")
		if ev.Type == EventBreakdownSkipped {
			fmt.Fprintf(b, "\nNothing more is written to GitHub: %s.\n", oneLine(p.Reason))
			if named != "" {
				fmt.Fprintf(b, "Written before: %s\n", named)
			}
			continue
		}
		if named != "" {
			fmt.Fprintf(b, "\nProposed sub-issues of #%d: %s\n", p.Feature, named)
		}
		for _, note := range p.Notes {
			fmt.Fprintf(b, "Not linked: %s\n", oneLine(note))
		}
	}
	return nil
}

// showFromState writes what a project review or a breakdown holds in the state
// of the task, with the marks of its check.
func showFromState(b *strings.Builder, item store.Item, all []store.Event) error {
	if item.FlowName == flow.KindBreakdown {
		proposed, checked, faults, err := flow.BreakdownState(item.State)
		if err == nil && proposed != nil {
			showBreakdown(b, *proposed, checked, faults)
		}
		return errors.Join(err, showBreakdownIssues(b, all))
	}
	report, checked, err := flow.ProjectReviewState(item.State)
	if err == nil && report != nil {
		showProjectReport(b, *report, checked)
	}
	return err
}

// ShowItem writes the step of an item and the findings of its reviews, the
// oldest first.
func ShowItem(ctx context.Context, s *store.Store, ref store.ItemRef, w io.Writer) error {
	item, err := s.GetItem(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("there is no item %s", ref)
	}
	if err != nil {
		return err
	}
	reviews, err := s.ReadReviews(ctx, store.Reader{All: true}, nil, ref, flow.RoleReview)
	if err != nil {
		return err
	}
	all, err := s.EventsAfter(ctx, ref, 0)
	if err != nil {
		return err
	}
	p, err := permissionOf(all)
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s of kind %s: %s\n", ref, item.FlowName, item.Step)
	if p.allowed != nil {
		fmt.Fprintf(&b, "Protected paths: allowed by %s since %s\n", oneLine(p.allowed.By), p.allowed.At.UTC().Format(time.RFC3339))
	}
	if len(p.merged) > 0 {
		fmt.Fprintf(&b, "Protected paths merged by the permission of %s, not named in `Touches:`:\n", oneLine(p.mergedBy))
		for _, name := range p.merged {
			fmt.Fprintf(&b, "- %s\n", oneLine(name))
		}
	}
	if len(reviews) == 0 {
		b.WriteString("\nThe item has no review.\n")
	}
	for _, r := range reviews {
		fmt.Fprintf(&b, "\nReview job-%d of commit %s: %s\n", r.JobID, oneLine(r.Result.Commit), oneLine(r.Result.Verdict))
		for _, f := range r.Result.Findings {
			b.WriteString(findingLine(f))
		}
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// showRefinement writes a refinement in full: the body keeps its lines, so
// that it can be copied.
func showRefinement(b *strings.Builder, r protocol.Refinement) {
	line := func(s string) string { return strings.Join(strings.Fields(clean(s)), " ") }
	list := func(refs []string) string {
		if len(refs) == 0 {
			return "none"
		}
		return line(strings.Join(refs, ", "))
	}
	body := func(s string) string {
		return strings.TrimRight(clean(strings.ReplaceAll(s, "\r\n", "\n")), "\n")
	}
	fmt.Fprintf(b, "Verdict: %s\nText read: %s\nSize: %s\nBlockers: %s\nOpen issues in the same files: %s\n",
		line(r.Verdict), line(r.TextSHA256), line(r.Size), list(r.Blockers), list(r.SameFiles))
	fmt.Fprintf(b, "\nTitle: %s\n\n%s\n", line(r.Title), body(r.Body))
	for i, p := range r.Parts {
		fmt.Fprintf(b, "\nPart %d: %s\nBlockers: %s\n\n%s\n", i+1, line(p.Title), list(p.Blockers), body(p.Body))
	}
	for i, q := range r.Questions {
		fmt.Fprintf(b, "\nQuestion %d: %s\n", i+1, line(q.Question))
		for j, o := range q.Options {
			mark := ""
			if j+1 == q.Recommendation {
				mark = " (recommended)"
			}
			fmt.Fprintf(b, "   %d. %s%s\n", j+1, line(o), mark)
		}
		fmt.Fprintf(b, "   reason: %s\n", line(q.Reason))
	}
}

// findingLine is one finding with its kind and place, when it names them.
func findingLine(f protocol.Finding) string {
	line := "- "
	if f.Kind != "" {
		line += "[" + string(f.Kind) + "] "
	}
	if f.Path != "" {
		line += oneLine(f.Path)
		if f.Line > 0 {
			line += ":" + strconv.Itoa(f.Line)
		}
		line += ": "
	}
	return line + oneLine(f.Text) + "\n"
}
