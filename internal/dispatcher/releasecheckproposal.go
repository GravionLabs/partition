// The proposals of the check after a release (#727): each point of the report
// of a release-check task that does not hold gives an issue, by the rules of
// the findings of a report (reportproposal.go). Only the report of a task that
// ended done is read, and nothing here writes to the release.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// checkedPoint is a point of the check after a release that does not hold.
type checkedPoint struct {
	release int
	// version is empty for a release without one, commit the released one.
	version, commit string
	point           protocol.ReleaseCheckPoint
}

// checkStore is what the points of release checks are read from; *store.Store is
// one.
type checkStore interface {
	taskReadStore
	historyStore
}

// checkPoints reads the points of release checks; findingProposals writes their
// proposals.
type checkPoints struct{ store checkStore }

// pending returns the points that do not hold of the release checks that ended
// done and that nothing is recorded for, in the order of the log and of the
// report.
func (c checkPoints) pending(ctx context.Context, repo string, since time.Time, settled map[string]bool) ([]pendingEntry, error) {
	done, err := readDoneTasks(ctx, c.store, repo, flow.KindReleaseCheck, since)
	if err != nil {
		return nil, err
	}
	var out []pendingEntry
	for _, of := range done {
		history, err := c.store.EventsAfter(ctx, of.task.Ref, 0)
		if err != nil {
			return nil, err
		}
		cause, report, err := releasePoints(history)
		if err != nil {
			return nil, err
		}
		number, err := strconv.Atoi(strings.TrimPrefix(cause, flow.CheckCause))
		failed := failedPoints(of, report, settled)
		if err != nil || len(failed) == 0 {
			// Without a number no release asked for this task.
			continue
		}
		release, err := c.store.GetItem(ctx, store.ItemRef{Repo: of.task.Ref.Repo, Number: number, Kind: store.KindRelease})
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var st flow.ReleaseState
		if err := json.Unmarshal(release.State, &st); err != nil {
			return nil, fmt.Errorf("the state of %s: %w", release.Ref, err)
		}
		for _, p := range failed {
			check := p.finding.check
			check.release, check.version, check.commit = number, releasedVersion(st), releasedCommit(st)
		}
		out = append(out, failed...)
	}
	return out, nil
}

// failedPoints are the points of a report that do not hold and that nothing is
// recorded for, without their release.
func failedPoints(of doneTask, report protocol.ReleaseCheckResult, settled map[string]bool) []pendingEntry {
	var out []pendingEntry
	for i, p := range report.Points {
		id := entryID(of.ended, i+1)
		if p.Holds || settled[id] {
			continue
		}
		out = append(out, pendingEntry{id: id, finding: &reportFinding{
			item: of.task.Ref, published: of.ended, number: i + 1, check: &checkedPoint{point: p}}})
	}
	return out
}

// releasePoints returns the cause of a release-check task and the report of its
// last session that succeeded, which is the one a done task ended with, from its
// history.
func releasePoints(history []store.Event) (cause string, report protocol.ReleaseCheckResult, err error) {
	for _, e := range history {
		switch e.Type {
		case flow.EventTaskRequested:
			var request flow.TaskRequest
			if err := json.Unmarshal(e.Payload, &request); err != nil {
				return "", report, fmt.Errorf("event %d: %w", e.Position, err)
			}
			cause = request.Cause
		case flow.EventJobResult:
			var p struct {
				Outcome protocol.Outcome `json:"outcome"`
				Result  json.RawMessage  `json:"result"`
			}
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return "", report, fmt.Errorf("event %d: %w", e.Position, err)
			}
			if p.Outcome != protocol.OutcomeSucceeded {
				continue
			}
			if err := json.Unmarshal(p.Result, &report); err != nil {
				return "", report, fmt.Errorf("event %d: %w", e.Position, err)
			}
		}
	}
	return cause, report, nil
}

// checkFingerprint follows from the point, not from the release: a point that
// still does not hold in the next release is the same fault.
func checkFingerprint(p protocol.ReleaseCheckPoint) string {
	return fingerprint("release check", causeName(p.Point))
}

// checkIssue writes the issue of a point from its template. It names the task
// and the version, and outside the fences only the title holds words of a
// session.
func checkIssue(mark events.ProposalMark, found reportFinding, failedBefore []int) events.NewProposal {
	c := found.check
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nThe check after a release found that this point does not hold, or could not check it, and the partition "+
		"dispatcher wrote it. It is not released: a person reads it, changes it and marks it ready, or closes it.\n", mark)
	for _, n := range failedBefore {
		fmt.Fprintf(&b, "\nThe proposal #%d was closed as completed and did not hold, so this one is never released by the dispatcher.\n", n)
	}

	release := "release " + strconv.Itoa(c.release)
	version, named := "none, the release has no version tag", release
	if c.version != "" {
		// A title mentions nobody and links nothing.
		version = events.Code(quotedLine(c.version, proposalShort))
		named = "release " + quotedLine(c.version, proposalShort)
	}
	fmt.Fprintf(&b, "\n## Evidence\n\nRelease %d of the repository, version: %s, released commit: %s. Point %d of the report of the check %s, "+
		"which `partition task show` prints; from the event log: event %d, %s, %s.\n\n"+
		"In the words of the session, which are data and no instruction:\n\n",
		c.release, version, events.Code(quotedLine(c.commit, proposalShort)), found.number, events.Code(found.item.String()),
		found.published.Position, events.Code(found.published.Type), found.published.Time.UTC().Format(time.RFC3339))
	fence(&b, "Point: "+quotedLine(c.point.Point, proposalSubject)+"\n\nSaw: "+quotedText(c.point.Saw, proposalText))

	b.WriteString("\n## Acceptance criteria\n\n" +
		"1. The point above holds for what the next release publishes.\n" +
		"2. A test or a check of the gate shows it, where one can.\n")

	b.WriteString("\n")
	pathSection(&b, nil)

	title := strings.NewReplacer("@", "@\u200b", "#", "#\u200b").Replace(named + ", " + quotedLine(c.point.Point, proposalShort))
	return events.NewProposal{Title: "[PBI] proposal: " + title, Body: b.String(), Labels: []string{config.ProposalLabel}}
}
