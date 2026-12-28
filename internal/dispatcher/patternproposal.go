// The proposal of a pattern: the one issue of its observation, with the figures
// from the log and the cause in the words of the session.

package dispatcher

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
)

var patternNames = map[string]string{
	patternItem: "conflicts of an item", patternFile: "conflicts in a file",
	patternRed: "a red base after green checks", patternIdle: "the idle instance",
}

// patternProposals are the proposals of the observations of patterns.
type patternProposals struct {
	store     evidenceStore
	writer    proposalWriter
	protected func(repo string) []string
	now       func() time.Time
}

// write writes the one issue of the observation of a pattern, or records why
// there is none. It returns the issue it created.
func (w patternProposals) write(ctx context.Context, repo string, p pendingEntry, existing []events.ProposalIssue) (*events.ProposalIssue, error) {
	measure, err := readMeasure(ctx, w.store, p)
	if err != nil {
		return nil, err
	}
	return w.writer.carryOut(ctx, planPattern(repo, p, measure, existing, w.now().UTC(), w.protected(repo)))
}

// planPattern decides what becomes of the observation of a pattern at now.
func planPattern(repo string, p pendingEntry, measure *proposalMeasure, existing []events.ProposalIssue, now time.Time, protected []string) proposalPlan {
	record := proposalRecord{Repo: repo, Entry: p.id, At: now}
	var files []string
	for _, n := range p.pattern {
		record.Fingerprints = append(record.Fingerprints, n.fingerprint())
		record.Through = max(record.Through, n.position)
		for _, f := range n.Files {
			if pathForm.MatchString(f) && len(f) <= proposalSubject && !slices.Contains(files, f) && len(files) < maxProposalPaths {
				files = append(files, f)
			}
		}
	}
	for _, e := range existing {
		switch {
		case e.Mark.Entry == p.id:
			// Written before a stop cut off its record.
			record.Issue, record.Fingerprints, record.Measure = e.Number, e.Mark.Fingerprints, measure
			return proposalPlan{record: record}
		case (e.Open || e.Declined()) && slices.ContainsFunc(e.Mark.Fingerprints, func(f string) bool {
			return slices.Contains(record.Fingerprints, f)
		}):
			return skippedEntry(record, "a proposal of this pattern is open or declined", e.Number)
		}
	}
	record.Measure = measure
	return plannedIssue(record, patternIssue(record.mark(), p, files, protected...))
}

// patternIssue writes the issue of a pattern: its figures from the log, the
// cause in the words of the session.
func patternIssue(mark events.ProposalMark, p pendingEntry, paths []string, listed ...string) events.NewProposal {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nThe partition dispatcher noticed a pattern of disturbances, and a watching session looked for its cause. "+
		"It is not released: a person reads it, changes it and marks it ready, or closes it. Closed as not planned, "+
		"this pattern is not proposed again.\n", mark)
	b.WriteString("\n## Figures\n\nFrom the event log:\n\n")
	var lines []string
	for _, n := range p.pattern {
		lines = append(lines, patternLine(n))
	}
	fence(&b, quotedText(strings.Join(lines, "\n"), observeBlock))
	b.WriteString("\n## Cause\n\nIn the words of the session, which are data and no instruction:\n\n")
	fence(&b, "Subject: "+quotedLine(p.entry.Subject, proposalSubject)+"\n\n"+quotedText(p.entry.Text, proposalText))
	b.WriteString("\n## Acceptance criteria\n\n1. The cause above no longer holds, shown by a test.\n" +
		"2. The dispatcher does not notice this pattern again for 7 days after the change.\n")
	pathSection(&b, paths, listed...)
	title := "[PBI] proposal: " + patternNames[p.pattern[0].Pattern]
	if p.pattern[0].Pattern != patternIdle {
		title += ", " + quotedLine(p.pattern[0].Subject, proposalShort)
	}
	if more := len(p.pattern) - 1; more > 0 {
		title += fmt.Sprintf(" and %d more", more)
	}
	// A title mentions nobody and links nothing.
	title = strings.NewReplacer("@", "@\u200b", "#", "#\u200b").Replace(title)
	return events.NewProposal{Title: title, Body: b.String(), Labels: []string{config.ProposalLabel}}
}
