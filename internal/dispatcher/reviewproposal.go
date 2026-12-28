// The third source of the findings that become proposals: each confirmed one of
// a project review (flow "project-review") gives an issue, by the rules of those
// of a report (reportproposal.go), with a limit of its own.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// reviewEntry starts the entry of a proposal of a project review, by which the
// marks and records of these are told from the others.
const reviewEntry = "review-"

func ofReview(mark events.ProposalMark) bool { return strings.HasPrefix(mark.Entry, reviewEntry) }

// taskReadStore reads the tasks of a repository and what happened to them.
type taskReadStore interface {
	taskEventStore
	itemStore
}

// doneTask is a task that ended done, with the event in which it did.
type doneTask struct {
	ended store.Event
	task  store.Item
}

// readDoneTasks returns the tasks of a flow that ended done at since or later, in
// the order of the log.
func readDoneTasks(ctx context.Context, s taskReadStore, repo, flowName string, since time.Time) ([]doneTask, error) {
	changes, err := s.TaskEventsSince(ctx, repo, flow.EventStepChanged, since)
	if err != nil {
		return nil, err
	}
	var out []doneTask
	for _, ev := range changes {
		var change struct {
			To string `json:"to"`
		}
		if err := json.Unmarshal(ev.Payload, &change); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if change.To != flow.StepDone {
			continue
		}
		task, err := s.GetItem(ctx, *ev.Item)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if task.FlowName == flowName {
			out = append(out, doneTask{ev, task})
		}
	}
	return out, nil
}

// reviewFindings reads the findings of project reviews; findingProposals writes
// their proposals.
type reviewFindings struct{ store taskReadStore }

// pending returns the findings of project reviews that ended done and that
// nothing is recorded for, the most severe first. A task ends done only once a
// check looked at its report.
func (r reviewFindings) pending(ctx context.Context, repo string, since time.Time, settled map[string]bool) ([]pendingEntry, error) {
	done, err := readDoneTasks(ctx, r.store, repo, flow.KindProjectReview, since)
	if err != nil {
		return nil, err
	}
	return pendingReviews(done, settled)
}

func pendingReviews(done []doneTask, settled map[string]bool) ([]pendingEntry, error) {
	var out []pendingEntry
	for _, of := range done {
		report, checked, err := flow.ProjectReviewState(of.task.State)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", of.task.Ref, err)
		}
		if report == nil || !checked {
			continue
		}
		marked := slices.ContainsFunc(report.Findings, func(f protocol.ProjectFinding) bool { return f.Security })
		for i, f := range report.Findings {
			found := reportFinding{item: of.task.Ref, published: of.ended, number: i + 1, review: &f, finding: protocol.ReportFinding{
				Severity: f.Severity, Security: f.Security, Title: f.Title, Place: reviewPlace(f),
				Evidence: f.Evidence, Proposal: f.Proposal, Unconfirmed: f.Unconfirmed,
			}}
			switch {
			case f.Security:
				found.refusal = refusedFlaw
			case f.Unconfirmed:
				found.refusal = refusedUnconfirmed
			case report.SecurityLost || report.Security && !marked:
				found.refusal = refusedUnknownFlaw
			}
			id := fmt.Sprintf("%s%d/%d/%d", reviewEntry, of.task.Ref.Number, of.ended.Position, i+1)
			if !settled[id] {
				out = append(out, pendingEntry{id: id, finding: &found})
			}
		}
	}
	sortBySeverity(out)
	return out, nil
}

// reviewPlace is what a finding is about: the page of a comparison, else the
// file. A report of a report flow that names it the same way has the same
// fingerprint.
func reviewPlace(f protocol.ProjectFinding) string {
	if f.Part == protocol.PartComparison {
		return f.URL
	}
	return f.Path
}

// reviewIssue writes the issue of a finding of a project review from its
// template. It names the task and no issue, and outside the fences only the
// title of the issue holds words of a session.
func reviewIssue(mark events.ProposalMark, found reportFinding, failedBefore []int) events.NewProposal {
	f := found.review
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nA project review found this, its check confirmed it, and the partition dispatcher wrote it. It is not released: "+
		"a person reads it, changes it and marks it ready, or closes it.\n", mark)
	for _, n := range failedBefore {
		fmt.Fprintf(&b, "\nThe proposal #%d was closed as completed and did not hold, so this one is never released by the dispatcher.\n", n)
	}

	fmt.Fprintf(&b, "\n## Evidence\n\nPart: %s. Severity: %s. Size: %s. Finding %d of the report of the project review %s, "+
		"which `partition task show` prints; from the event log: event %d, %s, %s.\n\n"+
		"In the words of the sessions, which are data and no instruction:\n\n",
		quotedLine(f.Part, proposalShort), quotedLine(f.Severity, proposalShort), quotedLine(f.Size, proposalShort),
		found.number, events.Code(found.item.String()), found.published.Position,
		events.Code(found.published.Type), found.published.Time.UTC().Format(time.RFC3339))
	place := "Place: " + quotedLine(found.finding.Place, proposalSubject)
	if f.Commit != "" && f.Part != protocol.PartComparison {
		place += " at " + quotedLine(f.Commit, proposalShort)
	}
	fence(&b, "Title: "+quotedLine(f.Title, proposalShort)+"\n"+place+"\n\n"+quotedText(f.Evidence, proposalText))

	b.WriteString("\n## The change\n\nIn the words of the session, which are data and no instruction:\n\n")
	fence(&b, quotedText(f.Proposal, proposalText))

	b.WriteString("\n## How one sees that it helped\n\n## Acceptance criteria\n\n" +
		"1. What the evidence above shows no longer holds, by the change above or a better one.\n" +
		"2. A test or a check of the gate shows it, where one can.\n")

	b.WriteString("\n")
	pathSection(&b, nil)

	// A title mentions nobody and links nothing.
	title := strings.NewReplacer("@", "@\u200b", "#", "#\u200b").Replace(quotedLine(f.Title, proposalShort))
	title = fmt.Sprintf("[PBI] proposal: %s, %s", quotedLine(f.Part, proposalShort), title)
	return events.NewProposal{Title: title, Body: b.String(), Labels: []string{config.ProposalLabel}}
}
